package registry

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/distribution/distribution/v3"
	"github.com/distribution/distribution/v3/configuration"
	"github.com/distribution/distribution/v3/registry/auth"
	"github.com/distribution/distribution/v3/registry/handlers"
	diststorage "github.com/distribution/distribution/v3/registry/storage"
	"github.com/distribution/distribution/v3/registry/storage/driver/factory"
	_ "github.com/distribution/distribution/v3/registry/storage/driver/filesystem"
	_ "github.com/distribution/distribution/v3/registry/storage/driver/s3-aws"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/model"

	"app/models"
)

func init() {
	if err := auth.Register("opaque", func(options map[string]any) (auth.AccessController, error) {
		controller, ok := options["controller"].(*opaqueController)
		if !ok {
			return nil, fmt.Errorf("opaque auth requires an application controller")
		}
		return controller, nil
	}); err != nil {
		panic(err)
	}
}

type Config struct {
	Storage       string
	StoragePath   string
	S3Bucket      string
	S3Region      string
	S3Endpoint    string
	S3AccessKey   string
	S3SecretKey   string
	HTTPSecret    string
	ExternalURL   string
	DatabaseURL   string
	TokenLifetime time.Duration
}

func (c Config) Validate() error {
	if len(c.HTTPSecret) < 32 {
		return fmt.Errorf("registry HTTP secret must contain at least 32 bytes")
	}
	if c.TokenLifetime <= 0 {
		return fmt.Errorf("registry access-token lifetime must be positive")
	}
	if err := ValidatePublicOrigin(c.ExternalURL); err != nil {
		return err
	}
	if !strings.HasPrefix(c.DatabaseURL, "sqlite:") || !filepath.IsAbs(strings.TrimPrefix(c.DatabaseURL, "sqlite:")) {
		return fmt.Errorf("registry requires an absolute SQLite application database URL")
	}
	switch c.Storage {
	case "filesystem":
		if !filepath.IsAbs(c.StoragePath) || filepath.Clean(c.StoragePath) == "/" {
			return fmt.Errorf("registry storage path must be absolute and not root")
		}
		dbPath := filepath.Clean(strings.TrimPrefix(c.DatabaseURL, "sqlite:"))
		root := filepath.Clean(c.StoragePath)
		if dbPath == root || strings.HasPrefix(dbPath, root+string(filepath.Separator)) {
			return fmt.Errorf("application database must be separate from registry content")
		}
	case "s3":
		if c.S3Bucket == "" || c.S3Region == "" {
			return fmt.Errorf("registry S3 bucket and region are required")
		}
		if (c.S3AccessKey == "") != (c.S3SecretKey == "") {
			return fmt.Errorf("registry S3 access and secret keys must be provided together")
		}
		if c.S3Endpoint != "" {
			u, err := url.ParseRequestURI(c.S3Endpoint)
			if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
				return fmt.Errorf("registry S3 endpoint must be an HTTPS URL without credentials, query or fragment")
			}
		}
	default:
		return fmt.Errorf("registry storage must be filesystem or s3")
	}
	return nil
}

func ValidatePublicOrigin(origin string) error {
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || strings.Contains(origin, "#") || u.Fragment != "" || u.User != nil || (u.Path != "" && u.Path != "/") {
		return fmt.Errorf("registry external URL must be an HTTPS origin without credentials, path, query, or fragment")
	}
	if u.Scheme == "https" {
		return nil
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	ip := net.ParseIP(host)
	if u.Scheme == "http" && (host == "localhost" || ip != nil && ip.IsLoopback()) {
		return nil
	}
	return fmt.Errorf("registry external URL must use HTTPS except for loopback development origins")
}

type Handler struct {
	app             *handlers.App
	tokenDB         *db.DB
	tokenLifetime   time.Duration
	requests        sync.RWMutex
	closed          bool
	cancel          context.CancelFunc
	eventServer     *http.Server
	eventListener   net.Listener
	namespace       distribution.Namespace
	storageCloser   io.Closer
	reconcileMu     sync.Mutex
	statusMu        sync.RWMutex
	reconcileStatus string
	reconcileDone   chan struct{}
}

var owner struct {
	sync.Mutex
	handler *Handler
	config  Config
	leases  int
}

var projectionHandlers sync.Map

// Acquire shares one owner across overlapping Caddy generations. Configuration
// changes require a restart, not competing owners for the same namespace.
func Acquire(ctx context.Context, config Config) (*Lease, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	owner.Lock()
	defer owner.Unlock()
	if owner.handler != nil {
		if owner.config != config {
			return nil, fmt.Errorf("registry configuration changed while an owner is active; restart required")
		}
	} else {
		handler, err := newHandler(ctx, config)
		if err != nil {
			return nil, err
		}
		owner.handler, owner.config = handler, config
		slog.InfoContext(ctx, "registry owner started", "storage", config.Storage)
	}
	owner.leases++
	return &Lease{Handler: owner.handler}, nil
}

type Lease struct {
	*Handler
	once sync.Once
	err  error
}

func (l *Lease) Close() error {
	l.once.Do(func() {
		owner.Lock()
		defer owner.Unlock()
		owner.leases--
		if owner.leases == 0 {
			l.err = owner.handler.close()
			owner.handler = nil
			owner.config = Config{}
			slog.Info("registry owner stopped")
		}
	})
	return l.err
}

func newHandler(ctx context.Context, c Config) (handler *Handler, err error) {
	if c.Storage == "filesystem" {
		if err := os.MkdirAll(c.StoragePath, 0o700); err != nil {
			return nil, fmt.Errorf("create registry storage directory: %w", err)
		}
	}
	pool, err := db.Open(db.Config{URL: c.DatabaseURL, MaxConnections: 10}, sqlite.Driver)
	if err != nil {
		return nil, fmt.Errorf("open registry database: %w", err)
	}
	// Distribution's exported constructor panics on invalid driver settings.
	// Cancel constructor work and close our pool even when it does.
	appCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer func() {
		if failure := recover(); failure != nil {
			err = fmt.Errorf("initialize Distribution: %v", failure)
		}
		if err != nil {
			cancel()
			if handler != nil {
				_ = handler.app.Shutdown()
				if handler.storageCloser != nil {
					_ = handler.storageCloser.Close()
				}
			}
			_ = pool.Close()
		}
	}()
	if err := pool.Pool().PingContext(ctx); err != nil {
		return nil, fmt.Errorf("connect registry database: %w", err)
	}
	registryContext := pool.Context(ctx)
	if _, err := model.Query[models.RegistryAccessToken]().Count(registryContext); err != nil {
		return nil, fmt.Errorf("registry schema unavailable; run migrations before serving: %w", err)
	}
	if _, err := model.Query[models.RegistryPersonalAccessToken]().Count(registryContext); err != nil {
		return nil, fmt.Errorf("registry PAT schema unavailable; run migrations before serving: %w", err)
	}
	eventListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("start registry projection receiver: %w", err)
	}
	eventToken := make([]byte, 32)
	if _, err := rand.Read(eventToken); err != nil {
		_ = eventListener.Close()
		return nil, fmt.Errorf("secure registry projection receiver: %w", err)
	}
	eventServer := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/"+hex.EncodeToString(eventToken) || r.Method != http.MethodPost {
				http.NotFound(w, r)
				return
			}
			receiveEvents(pool).ServeHTTP(w, r)
		}),
		ReadHeaderTimeout: 2 * time.Second,
	}
	go func() {
		if err := eventServer.Serve(eventListener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("registry projection receiver stopped", "error", err)
		}
	}()
	defer func() {
		if err != nil {
			_ = eventServer.Close()
		}
	}()
	realm := c.ExternalURL + "/api/token"
	config := &configuration.Configuration{}
	config.Version = "0.1"
	config.Storage = configuration.Storage{}
	config.Storage["maintenance"] = configuration.Parameters{"uploadpurging": map[any]any{"enabled": false}}
	if c.Storage == "filesystem" {
		config.Storage["filesystem"] = configuration.Parameters{"rootdirectory": c.StoragePath}
	} else {
		params := configuration.Parameters{"bucket": c.S3Bucket, "region": c.S3Region, "secure": true, "v4auth": true}
		if c.S3Endpoint != "" {
			params["regionendpoint"] = c.S3Endpoint
			params["forcepathstyle"] = true
		}
		if c.S3AccessKey != "" {
			params["accesskey"] = c.S3AccessKey
			params["secretkey"] = c.S3SecretKey
		}
		config.Storage["s3"] = params
	}
	config.HTTP.Secret = c.HTTPSecret
	config.HTTP.Host = c.ExternalURL
	config.Notifications.EventConfig.IncludeReferences = true
	config.Notifications.Endpoints = []configuration.Endpoint{{
		Name:      "application-projection",
		URL:       "http://" + eventListener.Addr().String() + "/" + hex.EncodeToString(eventToken),
		Timeout:   2 * time.Second,
		Threshold: 3,
		Backoff:   time.Second,
	}}
	config.Auth = configuration.Auth{"opaque": configuration.Parameters{
		"controller": &opaqueController{db: pool, realm: realm, service: TokenService},
	}}
	config.Middleware = make(map[string][]configuration.Middleware)
	config.Middleware["repository"] = []configuration.Middleware{{
		Name:    "application_projection",
		Options: configuration.Parameters{"database": pool},
	}}
	app := handlers.NewApp(appCtx, config)
	driverParams := make(map[string]any)
	for key, value := range config.Storage.Parameters() {
		driverParams[fmt.Sprint(key)] = value
	}
	storageDriver, err := factory.Create(appCtx, config.Storage.Type(), driverParams)
	if err != nil {
		return nil, fmt.Errorf("initialize registry reconciliation storage: %w", err)
	}
	namespace, err := diststorage.NewRegistry(appCtx, storageDriver)
	if err != nil {
		if closer, ok := storageDriver.(io.Closer); ok {
			_ = closer.Close()
		}
		return nil, fmt.Errorf("initialize registry reconciliation namespace: %w", err)
	}
	handler = &Handler{
		app: app, tokenDB: pool, tokenLifetime: c.TokenLifetime, cancel: cancel,
		eventServer: eventServer, eventListener: eventListener, namespace: namespace,
		reconcileDone: make(chan struct{}),
	}
	if closer, ok := storageDriver.(io.Closer); ok {
		handler.storageCloser = closer
	}
	_ = handler.reconcile(ctx)
	go func() {
		defer close(handler.reconcileDone)
		handler.reconcilePeriodically(appCtx)
	}()
	projectionHandlers.Store(pool, handler)
	return handler, nil
}

func (h *Handler) reconcile(ctx context.Context) error {
	h.reconcileMu.Lock()
	defer h.reconcileMu.Unlock()
	if err := reconcileProjection(h.tokenDB.Context(ctx), h.namespace, h.tokenDB); err != nil {
		h.setReconciliationStatus("failed")
		slog.ErrorContext(ctx, "registry browsing reconciliation failed", "status", "failed")
		return err
	}
	h.setReconciliationStatus("ok")
	slog.InfoContext(ctx, "registry browsing reconciliation completed", "status", "ok")
	return nil
}

func (h *Handler) ReconciliationStatus() string {
	h.statusMu.RLock()
	defer h.statusMu.RUnlock()
	if h.reconcileStatus == "" {
		return "pending"
	}
	return h.reconcileStatus
}

func (h *Handler) setReconciliationStatus(status string) {
	h.statusMu.Lock()
	defer h.statusMu.Unlock()
	h.reconcileStatus = status
}

func recordProjectionFailure(database *db.DB) {
	if value, ok := projectionHandlers.Load(database); ok {
		handler := value.(*Handler)
		handler.setReconciliationStatus("failed")
	}
}

func (h *Handler) reconcilePeriodically(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = h.reconcile(ctx)
		}
	}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.requests.RLock()
	defer h.requests.RUnlock()
	if h.closed {
		http.Error(w, "registry shutting down", http.StatusServiceUnavailable)
		return
	}
	if r.URL.Path == "/v2" || strings.HasSuffix(r.URL.Path, "/blobs/uploads") {
		// Laravel trims trailing slashes; Distribution otherwise redirects back
		// to the same upload URL forever.
		request := r.Clone(r.Context())
		urlCopy := *r.URL
		urlCopy.Path += "/"
		urlCopy.RawPath = ""
		request.URL = &urlCopy
		h.app.ServeHTTP(w, request)
		return
	}
	h.app.ServeHTTP(w, r)
}

func (h *Handler) close() error {
	h.requests.Lock()
	defer h.requests.Unlock()
	if h.closed {
		return nil
	}
	h.closed = true
	h.cancel()
	<-h.reconcileDone
	projectionHandlers.Delete(h.tokenDB)
	serverErr := h.eventServer.Shutdown(context.Background())
	var storageErr error
	if h.storageCloser != nil {
		storageErr = h.storageCloser.Close()
	}
	return errors.Join(h.app.Shutdown(), serverErr, storageErr, h.tokenDB.Close())
}
