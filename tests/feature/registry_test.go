package feature_test

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig"
	_ "github.com/caddyserver/caddy/v2/modules/standard"
	"github.com/devhammed/caddy-laravel"
	laravel "go.laravel.com"

	"app/bootstrap"
	"app/registry"
)

func TestEmbeddedRegistryIsServedByCaddyOverHTTPS(t *testing.T) {
	t.Setenv("APP_ENV", "testing")
	t.Setenv("APP_KEY", "base64:MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE=")
	databasePath := t.TempDir() + "/app.sqlite"
	t.Setenv("DATABASE_URL", "sqlite:"+databasePath)
	t.Setenv("SESSION_DRIVER", "memory")
	t.Setenv("CACHE_STORE", "memory")
	t.Setenv("QUEUE_CONNECTION", "sync")

	caddylaravel.SetOptionsFactory(func() laravel.Options {
		return bootstrap.Options()
	})

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}

	t.Setenv("APP_REGISTRY_STORAGE_PATH", t.TempDir())
	t.Setenv("APP_REGISTRY_HTTP_SECRET", "test-secret-at-least-32-bytes-long")
	t.Setenv("APP_PUBLIC_ORIGIN", fmt.Sprintf("https://localhost:%d", port))
	opaqueToken, err := registry.IssueOpaqueFixture(databasePath, "fixture-user", "repository:fixture:pull", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	caddyfile := fmt.Sprintf(`{
	auto_https disable_redirects
}

localhost:%d {
	tls internal
	laravel
}`, port)
	adapter := caddyconfig.GetAdapter("caddyfile")
	if adapter == nil {
		t.Fatal("Caddyfile adapter is not registered")
	}
	config, _, err := adapter.Adapt([]byte(caddyfile), nil)
	if err != nil {
		t.Fatal(err)
	}

	if err := caddy.Load(config, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = caddy.Stop()
		_ = registry.Shutdown()
	})

	client := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true, ServerName: "localhost"},
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, fmt.Sprintf("127.0.0.1:%d", port))
			},
		},
	}
	var response *http.Response
	var requestErr error
	if !eventually(t, 10*time.Second, 100*time.Millisecond, func() bool {
		response, requestErr = client.Get(fmt.Sprintf("https://localhost:%d/v2/", port))
		return requestErr == nil
	}) {
		t.Fatalf("Caddy did not serve the embedded registry over HTTPS: %v", requestErr)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusUnauthorized {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("unexpected status: got %d, want %d, location %q, headers %v, body %q", response.StatusCode, http.StatusUnauthorized, response.Header.Get("Location"), response.Header, body)
	}
	if got := response.Header.Get("Docker-Distribution-Api-Version"); got != "registry/2.0" {
		t.Fatalf("unexpected registry API header: got %q", got)
	}
	if got := response.Header.Get("Set-Cookie"); got != "" {
		t.Fatalf("registry response unexpectedly set a browser cookie: %q", got)
	}
	if got := response.Header.Get("WWW-Authenticate"); !strings.HasPrefix(got, `Bearer realm="https://`) || !strings.HasSuffix(got, `/api/token",service="registry"`) {
		t.Fatalf("unexpected registry challenge: %q", got)
	}
	response.Body.Close()

	request, err := http.NewRequest(http.MethodGet, fmt.Sprintf("https://localhost:%d/v2/", port), nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+opaqueToken)
	response, err = client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		t.Fatalf("opaque fixture bearer was not authorized through HTTPS: status=%d body=%q", response.StatusCode, body)
	}
	response.Body.Close()

	request, err = http.NewRequest(http.MethodPost, fmt.Sprintf("https://localhost:%d/v2/", port), nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err = client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("registry POST did not require registry authorization: got %d", response.StatusCode)
	}
	if got := response.Header.Get("Set-Cookie"); got != "" {
		t.Fatalf("registry request unexpectedly set a browser cookie: %q", got)
	}
}

func eventually(t *testing.T, timeout, interval time.Duration, condition func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return true
		}
		time.Sleep(interval)
	}

	return false
}
