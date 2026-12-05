package registry

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/distribution/distribution/v3/configuration"
	"github.com/distribution/distribution/v3/registry/auth"
	"github.com/distribution/distribution/v3/registry/handlers"
	_ "github.com/distribution/distribution/v3/registry/storage/driver/filesystem"
	_ "github.com/distribution/distribution/v3/registry/storage/driver/s3-aws"
)

func init() {
	if err := auth.Register("opaque", func(options map[string]any) (auth.AccessController, error) {
		path, _ := options["database"].(string)
		realm, _ := options["realm"].(string)
		if path == "" || realm == "" {
			return nil, fmt.Errorf("opaque auth requires database and realm")
		}
		return openOpaqueController(path, realm)
	}); err != nil {
		panic(err)
	}
}

type Handler struct {
	app          *handlers.App
	tokenDB      *sql.DB
	realm        string
	shutdownOnce sync.Once
	shutdownErr  error
}

var (
	instanceMu  sync.Mutex
	instance    *Handler
	instanceErr error
)

func New(storagePath, httpSecret, externalURL string) (*Handler, error) {
	if !filepath.IsAbs(storagePath) || filepath.Clean(storagePath) == string(filepath.Separator) {
		return nil, fmt.Errorf("registry storage path must be absolute")
	}
	if len(httpSecret) < 32 {
		return nil, fmt.Errorf("registry HTTP secret must contain at least 32 bytes")
	}
	if externalURL != "" {
		u, err := url.ParseRequestURI(externalURL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
			return nil, fmt.Errorf("registry external URL must be an HTTPS origin without credentials, path, query, or fragment")
		}
	} else {
		return nil, fmt.Errorf("registry external URL is required")
	}
	if err := os.MkdirAll(storagePath, 0o700); err != nil {
		return nil, fmt.Errorf("create registry storage directory: %w", err)
	}

	config, err := configuration.Parse(strings.NewReader(fmt.Sprintf(`version: 0.1
log:
  level: info
storage:
  filesystem:
    rootdirectory: %q
http:
  addr: 127.0.0.1:0
  secret: %q
`, storagePath, httpSecret)))
	if err != nil {
		return nil, fmt.Errorf("parse embedded registry configuration: %w", err)
	}
	if externalURL != "" {
		config.HTTP.Host = externalURL
	}
	dbURL := os.Getenv("DATABASE_URL")
	dbPath := strings.TrimPrefix(dbURL, "sqlite:")
	if dbPath == "" {
		return nil, fmt.Errorf("DATABASE_URL must identify the SQLite application database")
	}
	tokenDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open registry token database: %w", err)
	}
	if err := ensureTokenSchema(tokenDB); err != nil {
		tokenDB.Close()
		return nil, fmt.Errorf("initialize registry token tables: %w", err)
	}
	realm, err := url.JoinPath(externalURL, "/api/token")
	if err != nil {
		return nil, fmt.Errorf("configure registry token realm: %w", err)
	}
	config.Auth = configuration.Auth{"opaque": configuration.Parameters{"database": dbPath, "realm": realm}}

	return &Handler{app: handlers.NewApp(context.Background(), config), tokenDB: tokenDB, realm: realm}, nil
}

func MustFromEnvironment() *Handler {
	handler, err := New(
		os.Getenv("APP_REGISTRY_STORAGE_PATH"),
		os.Getenv("APP_REGISTRY_HTTP_SECRET"),
		os.Getenv("APP_PUBLIC_ORIGIN"),
	)
	if err != nil {
		panic(fmt.Errorf("configure embedded registry: %w", err))
	}

	instanceMu.Lock()
	instance, instanceErr = handler, nil
	instanceMu.Unlock()
	return handler
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/token" {
		h.serveToken(w, r)
		return
	}
	if r.URL.Path != "/v2" {
		h.app.ServeHTTP(w, r)
		return
	}

	request := r.Clone(r.Context())
	urlCopy := *r.URL
	urlCopy.Path = "/v2/"
	request.URL = &urlCopy
	h.app.ServeHTTP(w, request)
}

func (h *Handler) Close() error {
	if h.app == nil {
		return nil
	}

	h.shutdownOnce.Do(func() {
		h.shutdownErr = h.app.Shutdown()
		if err := h.tokenDB.Close(); h.shutdownErr == nil {
			h.shutdownErr = err
		}
	})
	return h.shutdownErr
}

func Shutdown() error {
	instanceMu.Lock()
	defer instanceMu.Unlock()
	if instance == nil {
		return nil
	}

	return instance.Close()
}
