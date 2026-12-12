package feature_test

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/eslym/registry-auth/bootstrap"
	caddylaravel "github.com/eslym/registry-auth/caddy"
	"github.com/eslym/registry-auth/routes"
	"github.com/eslym/registry-auth/tests"
)

func TestTokenControllerValidatesRequestsWithoutRegistryDispatch(t *testing.T) {
	client := tests.New(t)

	client.Get("/api/token?service=wrong").AssertStatus(http.StatusBadRequest)
	client.Get("/api/token?service=registry").
		AssertStatus(http.StatusUnauthorized).
		AssertHeader("WWW-Authenticate", `Basic realm="registry token service"`)
	client.Post("/api/token", nil).AssertStatus(http.StatusBadRequest)
}

func TestBrowserCSRFProtectionDoesNotApplyToRegistryOrTokenRoutes(t *testing.T) {
	client := tests.New(t)
	client.Get("/login").AssertOK().AssertCookiePresent("laravel_session").AssertCookiePresent("XSRF-TOKEN")

	crossSite := client.WithHeader("Sec-Fetch-Site", "cross-site").
		WithHeader("X-XSRF-TOKEN", "invalid")
	crossSite.Post("/login/begin", nil).
		AssertForbidden().
		AssertHeader("X-CSRF-Error", "token-mismatch")

	crossSite.Post("/v2/route-csrf-check/blobs/uploads/", nil).
		AssertServiceUnavailable().
		AssertHeaderMissing("X-CSRF-Error")
	crossSite.Post("/api/token?service=wrong", nil).
		AssertStatus(http.StatusBadRequest).
		AssertHeaderMissing("X-CSRF-Error")
}

func proxyFixture(t *testing.T) (string, func(string)) {
	t.Helper()
	origin := fmt.Sprintf("http://127.0.0.1:%d", freePort(t))
	root, _ := configureCaddyFixture(t, origin)
	caddylaravel.SetOptionsFactory(func() laravel.Options {
		options := bootstrap.Options()
		options.Routes.Web = func(route *routing.Router, cfg *config.Config) {
			routes.Web(route, cfg)
			route.Get("/details", func(r *web.Request) *web.Response {
				return web.Text(fmt.Sprintf("%s %t %s", r.IP(), r.IsSecure(), r.Host))
			})
		}
		return options
	})
	t.Cleanup(bootstrap.ConfigureCaddy)
	t.Cleanup(func() { _ = caddy.Stop() })
	return origin, func(servers string) {
		t.Helper()
		file := fmt.Sprintf(`{
	admin off
	persist_config off
	storage file_system {
		root %q
	}
	servers {
		%s
	}
}
%s {
	bind 127.0.0.1
	laravel
}`, root, servers, origin)
		cfg, _, err := caddyconfig.GetAdapter("caddyfile").Adapt([]byte(file), nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := caddy.Load(cfg, true); err != nil {
			t.Fatal(err)
		}
	}
}

func TestConfiguredTrustedProxyForwardsExternalRequestDetails(t *testing.T) {
	origin, load := proxyFixture(t)
	client := &http.Client{Timeout: 5 * time.Second}
	check := func(network, want string) {
		t.Helper()
		load("trusted_proxies static " + network + "\n\t\tclient_ip_headers X-Real-IP")
		req, err := http.NewRequest("GET", origin+"/details", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Real-IP", "203.0.113.44")
		req.Header.Set("X-Forwarded-For", "198.51.100.7")
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("X-Forwarded-Host", "registry.example.test:8443")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != 200 || string(body) != want {
			t.Fatalf("details: %s %q, %v; want %q", resp.Status, body, err, want)
		}
	}
	check("127.0.0.1", "203.0.113.44 true registry.example.test:8443")
	check("192.0.2.0/24", "127.0.0.1 false "+strings.TrimPrefix(origin, "http://"))
}

func TestStandaloneIgnoresForwardedHeaders(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"APP_TRUSTED_PROXIES": "192.0.2.0/24",
		"APP_PUBLIC_ORIGIN":   "https://registry.example.test",
	}))

	untrusted := client.WithIP("192.0.2.18").
		WithHeader("X-Forwarded-Proto", "https").
		WithHeader("X-Forwarded-Host", "attacker.example").
		Get("/login").
		AssertOK()
	if got := config.From(untrusted.Request).App.URL; got != "https://registry.example.test" {
		t.Errorf("configured public origin = %q, want https://registry.example.test", got)
	}
	if untrusted.Request.IsSecure() {
		t.Error("untrusted X-Forwarded-Proto=https changed the external request scheme")
	}
	if got := untrusted.Request.Hostname(); got == "attacker.example" {
		t.Error("untrusted X-Forwarded-Host changed the external request host")
	}
}

func TestConfiguredTrustedProxyScopesLoginThrottleByClientIP(t *testing.T) {
	origin, load := proxyFixture(t)
	load("trusted_proxies static 127.0.0.1 192.0.2.0/24\n\t\ttrusted_proxies_strict")
	client := &http.Client{Timeout: 5 * time.Second}
	attempt := func(forwarded string, status int) {
		t.Helper()
		req, err := http.NewRequest("POST", origin+"/login/begin", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("X-Forwarded-For", forwarded)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != status {
			t.Fatalf("login: %s %q, %v; want %d", resp.Status, body, err, status)
		}
	}
	for range 60 {
		attempt("203.0.113.44, 192.0.2.18", http.StatusUnprocessableEntity)
	}
	attempt("203.0.113.45, 203.0.113.44, 192.0.2.18", http.StatusTooManyRequests)
	attempt("203.0.113.45, 192.0.2.18", http.StatusUnprocessableEntity)
}
