package feature_test

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/laraveltest"

	"app/tests"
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

func TestConfiguredTrustedProxyForwardsExternalRequestDetails(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"APP_TRUSTED_PROXIES": "192.0.2.0/24",
		"APP_PUBLIC_ORIGIN":   "https://registry.example.test",
	}))

	trusted := client.WithIP("192.0.2.18").
		WithHeader("X-Forwarded-For", "203.0.113.44").
		WithHeader("X-Forwarded-Proto", "https").
		WithHeader("X-Forwarded-Host", "registry.example.test").
		Get("/api/version").
		AssertOK()
	if got := trusted.Request.IP(); got != "203.0.113.44" {
		t.Errorf("trusted forwarded client IP = %q, want 203.0.113.44", got)
	}
	if !trusted.Request.IsSecure() {
		t.Error("trusted X-Forwarded-Proto=https was not treated as the external HTTPS request")
	}
	if got := trusted.Request.Hostname(); got != "registry.example.test" {
		t.Errorf("trusted forwarded host = %q, want registry.example.test", got)
	}
	if got := config.From(trusted.Request).App.URL; got != "https://registry.example.test" {
		t.Errorf("configured public origin = %q, want https://registry.example.test", got)
	}

	untrusted := client.WithIP("198.51.100.18").
		WithHeader("X-Forwarded-For", "203.0.113.44").
		WithHeader("X-Forwarded-Proto", "https").
		WithHeader("X-Forwarded-Host", "attacker.example").
		Get("/api/version").
		AssertOK()
	if got := untrusted.Request.IP(); got != "198.51.100.18" {
		t.Errorf("untrusted forwarded client IP = %q, want direct peer 198.51.100.18", got)
	}
	if untrusted.Request.IsSecure() {
		t.Error("untrusted X-Forwarded-Proto=https changed the external request scheme")
	}
	if got := untrusted.Request.Hostname(); got == "attacker.example" {
		t.Error("untrusted X-Forwarded-Host changed the external request host")
	}
}

func TestRegistryTokenServiceDoesNotAcceptAccountPasswordsOrBrowserCookies(t *testing.T) {
	app := newHTTPSApplication(t)
	seedPATFixture(t, app.databasePath, "only-pat-id", "only-pat-secret", "subject", "repository:fixture:pull", time.Now().Add(time.Hour))

	for _, attempt := range []struct {
		name   string
		auth   func(*http.Request)
		cookie string
	}{
		{name: "account password", auth: func(request *http.Request) { request.SetBasicAuth("subject", "account-password") }},
		{name: "browser cookie", cookie: "laravel_session=browser-session"},
	} {
		t.Run(attempt.name, func(t *testing.T) {
			target := app.origin + "/api/token?" + url.Values{"service": {"registry"}, "scope": {"repository:fixture:pull"}}.Encode()
			request, err := http.NewRequest(http.MethodGet, target, nil)
			if err != nil {
				t.Fatal(err)
			}
			if attempt.auth != nil {
				attempt.auth(request)
			}
			if attempt.cookie != "" {
				request.Header.Set("Cookie", attempt.cookie)
			}
			response, err := app.http.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			response.Body.Close()
			if response.StatusCode != http.StatusUnauthorized {
				t.Fatalf("non-PAT credential was accepted: status=%d", response.StatusCode)
			}
		})
	}
}
