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
	"github.com/distribution/distribution/v3/registry/storage/driver"
	"github.com/distribution/distribution/v3/registry/storage/driver/factory"
	_ "github.com/distribution/distribution/v3/registry/storage/driver/filesystem"
	_ "github.com/distribution/distribution/v3/registry/storage/driver/s3-aws"
	"github.com/distribution/reference"
	godigest "github.com/opencontainers/go-digest"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/model"

	"github.com/eslym/registry-auth/app/models"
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

func (c Config) ResolvePaths(base string) Config {
	if c.Storage == "filesystem" && c.StoragePath != "" && !filepath.IsAbs(c.StoragePath) {
		c.StoragePath = filepath.Join(base, c.StoragePath)
	}
	path, suffix := c.sqlitePath()
	if path != "" && path != ":memory:" && !filepath.IsAbs(path) {
		c.DatabaseURL = "sqlite:" + filepath.Join(base, path) + suffix
	}
	return c
}

func (c Config) sqlitePath() (path, suffix string) {
	raw, ok := strings.CutPrefix(c.DatabaseURL, "sqlite:")
	if !ok {
		return "", ""
	}
	raw = strings.TrimPrefix(raw, "//")
	path, _, _ = strings.Cut(raw, "?")
	return path, raw[len(path):]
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
	dbPath, _ := c.sqlitePath()
	if !filepath.IsAbs(dbPath) {
		return fmt.Errorf("registry requires a SQLite application database file")
	}
	switch c.Storage {
	case "filesystem":
		if !filepath.IsAbs(c.StoragePath) || filepath.Clean(c.StoragePath) == "/" {
			return fmt.Errorf("registry storage path must resolve to a non-root directory")
		}
		dbPath = filepath.Clean(dbPath)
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
	app            *handlers.App
	tokenDB        *db.DB
	tokenLifetime  time.Duration
	requests       sync.RWMutex
	admissionMu    sync.Mutex
	activeWriters  int
	writesBlocked  bool
	writersDrained *sync.Cond
	closed         bool
	cancel         context.CancelFunc
	eventServer    *http.Server
	eventListener  net.Listener
	namespace      distribution.Namespace
	storageDriver  driver.StorageDriver
	storageCloser  io.Closer
	reconcileMu    sync.Mutex
	status         *projectionStatus
	reconcileDone  chan struct{}
	maintenanceMu  sync.Mutex
}

var (
	ErrManagementDenied       = errors.New("repository content deletion is not authorized")
	ErrMaintenanceUnavailable = errors.New("registry maintenance state is unavailable")
	ErrMaintenanceBlocked     = errors.New("registry mutations are blocked")
	ErrRegistryContentMissing = errors.New("registry content was not found")
)

type projectionStatus struct {
	mu     sync.RWMutex
	status string
}

func (s *projectionStatus) get() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.status
}

func (s *projectionStatus) set(status string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = status
}

var owner struct {
	sync.Mutex
	handler *Handler
	config  Config
	leases  int
}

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
	maintenance, err := model.Find[models.RegistryMaintenance](registryContext, 1)
	if err != nil {
		return nil, fmt.Errorf("registry maintenance state unavailable; run migrations before serving: %w", err)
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
	status := &projectionStatus{}
	eventServer := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/"+hex.EncodeToString(eventToken) || r.Method != http.MethodPost {
				http.NotFound(w, r)
				return
			}
			receiveEvents(pool, status).ServeHTTP(w, r)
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
	config.Storage["delete"] = configuration.Parameters{"enabled": true}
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
		Options: configuration.Parameters{"database": pool, "status": status},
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
	namespace, err := diststorage.NewRegistry(appCtx, storageDriver, diststorage.EnableDelete)
	if err != nil {
		if closer, ok := storageDriver.(io.Closer); ok {
			_ = closer.Close()
		}
		return nil, fmt.Errorf("initialize registry reconciliation namespace: %w", err)
	}
	handler = &Handler{
		app: app, tokenDB: pool, tokenLifetime: c.TokenLifetime, cancel: cancel,
		eventServer: eventServer, eventListener: eventListener, namespace: namespace,
		storageDriver: storageDriver,
		status:        status, reconcileDone: make(chan struct{}),
		writesBlocked: maintenance.Blocked || !maintenance.Ready,
	}
	handler.writersDrained = sync.NewCond(&handler.admissionMu)
	if closer, ok := storageDriver.(io.Closer); ok {
		handler.storageCloser = closer
	}
	_ = handler.reconcile(ctx)
	go func() {
		defer close(handler.reconcileDone)
		handler.reconcilePeriodically(appCtx)
	}()
	return handler, nil
}

func (h *Handler) reconcile(ctx context.Context) error {
	h.reconcileMu.Lock()
	defer h.reconcileMu.Unlock()
	if err := reconcileProjection(h.tokenDB.Context(ctx), h.namespace, h.tokenDB); err != nil {
		h.status.set("failed")
		slog.ErrorContext(ctx, "registry browsing reconciliation failed", "status", "failed")
		return err
	}
	h.status.set("ok")
	slog.InfoContext(ctx, "registry browsing reconciliation completed", "status", "ok")
	return nil
}

func (h *Handler) ReconciliationStatus() string {
	status := h.status.get()
	if status == "" {
		return "pending"
	}
	return status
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
	mutating := r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions
	if mutating {
		release, err := h.admitMutation(r.Context())
		if err != nil {
			http.Error(w, "registry is in maintenance", http.StatusServiceUnavailable)
			return
		}
		defer release()
	}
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

func (h *Handler) admitMutation(ctx context.Context) (func(), error) {
	state, err := model.Find[models.RegistryMaintenance](h.tokenDB.Context(ctx), 1)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrMaintenanceUnavailable, err)
	}
	h.admissionMu.Lock()
	defer h.admissionMu.Unlock()
	if h.writesBlocked || state.Blocked || !state.Ready {
		return nil, ErrMaintenanceBlocked
	}
	h.activeWriters++
	return h.releaseWriter, nil
}

func (h *Handler) DeleteTag(ctx context.Context, userID int64, repositoryName, tag string) error {
	return h.deleteRepositoryContent(ctx, userID, repositoryName, tag, "", "repository.tag.deleted")
}

func (h *Handler) DeleteManifest(ctx context.Context, userID int64, repositoryName, digestValue string) error {
	return h.deleteRepositoryContent(ctx, userID, repositoryName, "", digestValue, "repository.manifest.deleted")
}

func (h *Handler) deleteRepositoryContent(ctx context.Context, userID int64, repositoryName, tag, digestValue, auditEvent string) (result error) {
	actor := models.AuditUser(userID)
	auditAttempted := false
	defer func() {
		if result == nil || auditAttempted {
			return
		}
		auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		result = errors.Join(result, h.auditContentChange(auditCtx, actor, repositoryName, tag, digestValue, auditEvent, "failure"))
	}()

	h.requests.RLock()
	defer h.requests.RUnlock()
	if h.closed {
		return ErrMaintenanceUnavailable
	}
	release, err := h.admitMutation(ctx)
	if err != nil {
		return err
	}
	defer release()

	databaseContext := h.tokenDB.Context(ctx)
	user, err := model.Query[models.User]().WhereEq("id", userID).WhereEq("disabled", false).First(databaseContext)
	if err != nil {
		if db.IsNotFound(err) {
			return ErrManagementDenied
		}
		return fmt.Errorf("load current content manager: %w", err)
	}
	allowed, err := AccountAllows(databaseContext, &user, Resource{Type: "repository", Name: repositoryName}, "delete")
	if err != nil {
		return fmt.Errorf("check current content authority: %w", err)
	}
	if !allowed {
		return ErrManagementDenied
	}
	name, err := reference.WithName(repositoryName)
	if err != nil {
		return fmt.Errorf("invalid registry repository name: %w", err)
	}
	if tag != "" {
		if _, err := reference.WithTag(name, tag); err != nil {
			return fmt.Errorf("invalid registry tag: %w", err)
		}
	} else if _, err := godigest.Parse(digestValue); err != nil {
		return fmt.Errorf("invalid registry manifest digest: %w", err)
	}
	repository, err := h.namespace.Repository(ctx, name)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrRegistryContentMissing, err)
	}

	var operationErr error
	contentChanged := false
	if tag != "" {
		operationErr = h.untagManagedContent(ctx, repository, repositoryName, tag)
		contentChanged = operationErr == nil
	} else {
		digest, _ := godigest.Parse(digestValue)
		manifests, serviceErr := repository.Manifests(ctx)
		if serviceErr != nil {
			operationErr = serviceErr
		} else {
			manifest, getErr := manifests.Get(ctx, digest)
			if getErr != nil {
				operationErr = getErr
			} else {
				descriptor := v1.Descriptor{Digest: digest}
				if describable, ok := manifest.(distribution.Describable); ok {
					descriptor = describable.Descriptor()
				}
				tags, lookupErr := repository.Tags(ctx).Lookup(ctx, descriptor)
				if lookupErr != nil {
					operationErr = lookupErr
				} else if operationErr = manifests.Delete(ctx, digest); operationErr == nil {
					contentChanged = true
					for _, tag := range tags {
						if operationErr = h.untagManagedContent(ctx, repository, repositoryName, tag); operationErr != nil {
							break
						}
						contentChanged = true
					}
					if operationErr == nil {
						operationErr = markManifestDeleted(h.tokenDB.Context(ctx), repositoryName, digestValue, date.Now(ctx))
					}
				}
			}
		}
	}
	if operationErr != nil {
		if contentChanged {
			h.status.set("failed")
		}
		var unknownTag distribution.ErrTagUnknown
		var unknownManifest distribution.ErrManifestUnknown
		var unknownRevision distribution.ErrManifestUnknownRevision
		if errors.As(operationErr, &unknownTag) || errors.As(operationErr, &unknownManifest) ||
			errors.As(operationErr, &unknownRevision) {
			return ErrRegistryContentMissing
		}
		return operationErr
	}
	auditAttempted = true
	if err := h.auditContentChange(ctx, actor, repositoryName, tag, digestValue, auditEvent, "success"); err != nil {
		return fmt.Errorf("record content deletion audit event: %w", err)
	}
	return nil
}

func (h *Handler) untagManagedContent(ctx context.Context, repository distribution.Repository, repositoryName, tag string) error {
	if err := repository.Tags(ctx).Untag(ctx, tag); err != nil {
		return err
	}
	if err := projectTagDeletion(h.tokenDB.Context(ctx), repositoryName, tag); err != nil {
		h.status.set("failed")
		return fmt.Errorf("update browsing projection after tag deletion: %w", err)
	}
	return nil
}

func (h *Handler) auditContentChange(ctx context.Context, actor, repositoryName, tag, digest, event, outcome string) error {
	target := repositoryName + "@" + digest
	if tag != "" {
		target = repositoryName + ":" + tag
	}
	record := models.SecurityAuditEvent{
		Actor: actor, Target: target, Event: event, Outcome: outcome, OccurredAt: date.Now(ctx).Unix(),
	}
	return model.Create(h.tokenDB.Context(ctx), &record)
}

// SetMaintenance persists the barrier before waiting for admitted mutations.
func (h *Handler) SetMaintenance(ctx context.Context, blocked bool, actor string) error {
	h.maintenanceMu.Lock()
	defer h.maintenanceMu.Unlock()
	return h.setMaintenanceLocked(ctx, blocked, actor)
}

func (h *Handler) setMaintenanceLocked(ctx context.Context, blocked bool, actor string) error {
	h.admissionMu.Lock()
	h.writesBlocked = true
	h.admissionMu.Unlock()

	updatedAt := date.Now(ctx).Unix()

	update := func(tx context.Context, blocked, ready bool, stateOutcome string) error {
		updated, err := model.Query[models.RegistryMaintenance]().WhereEq("id", 1).Update(tx, db.Values{
			"blocked": blocked, "ready": ready, "actor": actor,
			"outcome": stateOutcome, "updated_at_unix": updatedAt,
		})
		if err != nil {
			return err
		}
		if updated != 1 {
			return fmt.Errorf("registry maintenance state is missing")
		}
		return nil
	}
	finalOutcome := "recovered"
	if blocked {
		finalOutcome = "blocked"
	}
	audit := func(tx context.Context) error {
		event := models.SecurityAuditEvent{
			Actor: actor, Target: "registry", Event: "maintenance." + finalOutcome,
			Outcome: "success", OccurredAt: updatedAt,
		}
		return model.Create(tx, &event)
	}
	persistState := func(persistCtx context.Context, blocked, ready bool, stateOutcome string) error {
		return db.Transaction(h.tokenDB.Context(persistCtx), func(tx context.Context) error {
			return update(tx, blocked, ready, stateOutcome)
		})
	}
	persistFailure := func(cause error) error {
		stateCtx, cancelState := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		err := persistState(stateCtx, true, false, "failed")
		cancelState()
		if err != nil {
			return errors.Join(cause, fmt.Errorf("persist fail-closed maintenance state: %w", err))
		}

		auditCtx, cancelAudit := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancelAudit()
		err = db.Transaction(h.tokenDB.Context(auditCtx), func(tx context.Context) error {
			event := models.SecurityAuditEvent{
				Actor: actor, Target: "registry", Event: "maintenance.failed",
				Outcome: "failure", OccurredAt: updatedAt,
			}
			return model.Create(tx, &event)
		})
		if err != nil {
			return errors.Join(cause, fmt.Errorf("audit failed maintenance transition: %w", err))
		}
		return cause
	}
	if blocked {
		if err := persistState(ctx, true, false, "draining"); err != nil {
			return persistFailure(err)
		}
	}
	h.waitForWriters()

	err := db.Transaction(h.tokenDB.Context(ctx), func(tx context.Context) error {
		if err := update(tx, blocked, true, finalOutcome); err != nil {
			return err
		}
		return audit(tx)
	})
	if err != nil {
		return persistFailure(err)
	}
	if !blocked {
		h.admissionMu.Lock()
		h.writesBlocked = false
		h.admissionMu.Unlock()
	}
	return nil
}

func (h *Handler) GarbageCollect(ctx context.Context, actor string) error {
	h.maintenanceMu.Lock()
	defer h.maintenanceMu.Unlock()

	if err := h.setMaintenanceLocked(ctx, true, actor); err != nil {
		return err
	}
	err := h.collectGarbage(ctx)
	err = errors.Join(err, h.reconcile(ctx))

	outcome, auditOutcome := "collected", "success"
	if err != nil {
		outcome, auditOutcome = "failed", "failure"
	}
	updatedAt := date.Now(ctx).Unix()
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	persistErr := db.Transaction(h.tokenDB.Context(persistCtx), func(tx context.Context) error {
		updated, updateErr := model.Query[models.RegistryMaintenance]().WhereEq("id", 1).Update(tx, db.Values{
			"blocked": true, "ready": err == nil, "actor": actor,
			"outcome": outcome, "updated_at_unix": updatedAt,
		})
		if updateErr != nil {
			return updateErr
		}
		if updated != 1 {
			return fmt.Errorf("registry maintenance state is missing")
		}
		return model.Create(tx, &models.SecurityAuditEvent{
			Actor: actor, Target: "registry", Event: "maintenance.garbage_collected",
			Outcome: auditOutcome, OccurredAt: updatedAt,
		})
	})
	if persistErr != nil {
		auditErr := model.Create(h.tokenDB.Context(persistCtx), &models.SecurityAuditEvent{
			Actor: actor, Target: "registry", Event: "maintenance.garbage_collected",
			Outcome: "failure", OccurredAt: updatedAt,
		})
		return errors.Join(err, fmt.Errorf("persist garbage collection result: %w", persistErr), auditErr)
	}
	return err
}

func (h *Handler) collectGarbage(ctx context.Context) error {
	if _, err := h.storageDriver.List(ctx, "/"); err != nil {
		return fmt.Errorf("inspect registry storage before garbage collection: %w", err)
	}
	_, err := h.storageDriver.List(ctx, "/docker/registry/v2/repositories")
	repositoriesMissing := errors.As(err, new(driver.PathNotFoundError))
	if err != nil {
		if !repositoriesMissing {
			return fmt.Errorf("inspect registry repositories before garbage collection: %w", err)
		}
	}
	_, blobErr := h.storageDriver.List(ctx, "/docker/registry/v2/blobs")
	blobsMissing := errors.As(blobErr, new(driver.PathNotFoundError))
	if blobErr != nil && !blobsMissing {
		return fmt.Errorf("inspect registry blobs before garbage collection: %w", blobErr)
	}
	if repositoriesMissing && blobsMissing {
		return nil
	}
	if blobsMissing {
		repositories := make([]string, 1)
		count, err := h.namespace.Repositories(ctx, repositories, "")
		if count > 0 {
			return fmt.Errorf("registry manifests exist but the blob store is missing")
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("inspect registry manifests before garbage collection: %w", err)
		}
		return nil
	}
	return diststorage.MarkAndSweep(ctx, h.storageDriver, h.namespace, diststorage.GCOpts{
		RemoveUntagged: false,
		Quiet:          true,
	})
}

func (h *Handler) releaseWriter() {
	h.admissionMu.Lock()
	defer h.admissionMu.Unlock()
	h.activeWriters--
	if h.activeWriters == 0 {
		h.writersDrained.Broadcast()
	}
}

func (h *Handler) waitForWriters() {
	h.admissionMu.Lock()
	defer h.admissionMu.Unlock()
	for h.activeWriters > 0 {
		h.writersDrained.Wait()
	}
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
	serverErr := h.eventServer.Shutdown(context.Background())
	var storageErr error
	if h.storageCloser != nil {
		storageErr = h.storageCloser.Close()
	}
	return errors.Join(h.app.Shutdown(), serverErr, storageErr, h.tokenDB.Close())
}
