package feature_test

import (
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"github.com/eslym/registry-auth/app/actions"
	"github.com/eslym/registry-auth/app/models"
	"github.com/eslym/registry-auth/app/registry"
	"github.com/eslym/registry-auth/tests"
)

func TestLoginRequestValidatesEmailAndProtocolMessage(t *testing.T) {
	client := tests.New(t)

	client.PostJSON("/login/begin", map[string]string{
		"email": "not-an-email",
	}).AssertUnprocessable().AssertInvalid("email", "value")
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
	admin, err := model.Query[models.User]().WhereEq("email", "admin@example.test").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor": "local-operator", "target_type": "user", "target_id": admin.ID, "event": "bootstrap", "outcome": "success",
	})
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
