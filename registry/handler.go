package registry

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/distribution/distribution/v3/configuration"
	"github.com/distribution/distribution/v3/registry/handlers"
	_ "github.com/distribution/distribution/v3/registry/storage/driver/filesystem"
	_ "github.com/distribution/distribution/v3/registry/storage/driver/s3-aws"
)

type Handler struct {
	app          *handlers.App
	shutdownOnce sync.Once
	shutdownErr  error
}

var (
	once        sync.Once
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

	return &Handler{app: handlers.NewApp(context.Background(), config)}, nil
}

func MustFromEnvironment() *Handler {
	once.Do(func() {
		instance, instanceErr = New(
			os.Getenv("APP_REGISTRY_STORAGE_PATH"),
			os.Getenv("APP_REGISTRY_HTTP_SECRET"),
			os.Getenv("APP_PUBLIC_ORIGIN"),
		)
	})
	if instanceErr != nil {
		panic(fmt.Errorf("configure embedded registry: %w", instanceErr))
	}

	return instance
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
	})
	return h.shutdownErr
}

func Shutdown() error {
	if instance == nil {
		return nil
	}

	return instance.Close()
}
