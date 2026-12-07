package feature_test

import (
	"net/http"
	"net/url"
	"testing"
	"time"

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
