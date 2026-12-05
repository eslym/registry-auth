package feature_test

import (
	"strings"
	"testing"
	"time"

	"go.laravel.com/laraveltest"

	"app/actions"
	"app/registry"
	"app/tests"
)

func TestLoginRequestValidatesEmailAndProtocolMessage(t *testing.T) {
	client := tests.New(t)

	client.PostJSON("/login-requests", map[string]string{
		"email": "not-an-email",
	}).AssertStatus(422).
		AssertJSONPath("errors.email", []string{"The email field must be a valid email address."}).
		AssertJSONPath("errors.value", []string{"The value field is required."})
}

func TestBootstrapAcceptsLoopbackHTTPAndRejectsRemoteHTTP(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"APP_PUBLIC_ORIGIN": "http://localhost:8080",
	}))

	link, err := actions.BootstrapAdministrator(client.Context(), "http://localhost:8080", "Admin", "admin@example.test", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(link, "http://localhost:8080/enroll#") {
		t.Fatalf("bootstrap link = %q", link)
	}
}

func TestBootstrapRejectsRemoteHTTPOrigin(t *testing.T) {
	client := tests.New(t)

	if _, err := actions.BootstrapAdministrator(client.Context(), "http://registry.example.test", "Admin", "admin@example.test", time.Hour); err == nil {
		t.Fatal("expected remote HTTP origin to be rejected")
	}
}

func TestPublicOriginAllowsOnlyHTTPSOrLoopbackHTTP(t *testing.T) {
	for _, origin := range []string{
		"http://registry.example.test",
		"http://user@localhost",
		"http://localhost/path",
		"http://localhost?query=1",
		"http://localhost#fragment",
		"http://localhost#",
		"http://localhost:invalid",
		"https://:443",
	} {
		t.Run(origin, func(t *testing.T) {
			if err := registry.ValidatePublicOrigin(origin); err == nil {
				t.Fatalf("expected origin %q to be rejected", origin)
			}
		})
	}
	for _, origin := range []string{
		"https://registry.example.test",
		"http://localhost:8080",
		"http://127.0.0.1:8080",
		"http://[::1]:8080",
	} {
		t.Run(origin, func(t *testing.T) {
			if err := registry.ValidatePublicOrigin(origin); err != nil {
				t.Fatalf("origin %q rejected: %v", origin, err)
			}
		})
	}
}
