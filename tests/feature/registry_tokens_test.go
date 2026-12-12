package feature_test

import (
	"net/http"
	"testing"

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
