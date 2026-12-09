package feature_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/services"
)

func TestAuthorizedBrowserCanRemoveTagWithoutDeletingStoredManifest(t *testing.T) {
	app := newHTTPSApplication(t)
	seedPATFixture(t, app.databasePath, "content-manager", "content-secret", "content-manager@example.test",
		"repository:public/app:pull,push,delete", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	token := issueManagementBearer(t, app, "content-manager", "content-secret")
	digest := pushOCIManifest(t, app, token)
	database := openRegistryFixture(t, app.databasePath)
	user, err := model.Query[models.User]().WhereEq("email", "content-manager@example.test").First(database.Context(t.Context()))
	if err != nil {
		t.Fatal(err)
	}
	browser := app.clock.ActingAs(&user)
	page := browser.Get("/repositories/public/app")
	page.AssertOK().AssertInertia("Repositories/Show").AssertProp("can.deleteTag", true)

	browser.Post("/repository-tags/delete", url.Values{
		"repository": {"public/app"},
		"tag":        {"latest"},
	}).AssertRedirect("/repositories/public/app")

	assertRegistryManifestStatus(t, app, token, "/v2/public/app/manifests/"+digest, http.StatusOK)
	assertRegistryManifestStatus(t, app, token, "/v2/public/app/manifests/latest", http.StatusNotFound)
	if !eventually(t, 5*time.Second, 20*time.Millisecond, func() bool {
		tag, err := model.Query[models.RegistryTag]().
			WhereEq("repository", "public/app").WhereEq("tag", "latest").First(database.Context(t.Context()))
		return err == nil && tag.DeletedAt != nil
	}) {
		t.Fatal("tag deletion was not reflected in the browsing projection")
	}
	event, err := model.Query[models.SecurityAuditEvent]().WhereEq("event", "repository.tag.deleted").First(database.Context(t.Context()))
	if err != nil || event.Outcome != "success" || event.Actor != user.Email || event.Target != "public/app:latest" {
		t.Fatalf("tag deletion audit was not recorded without credentials: event=%+v err=%v", event, err)
	}
	if strings.Contains(fmt.Sprint(event), "content-secret") {
		t.Fatal("tag deletion audit leaked a credential")
	}
}

func TestBrowserManifestDeletionUsesRegistryServiceAndRemovesItsTag(t *testing.T) {
	app := newHTTPSApplication(t)
	seedPATFixture(t, app.databasePath, "manifest-manager", "manifest-secret", "manifest-manager@example.test",
		"repository:public/app:pull,push,delete", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	token := issueManagementBearer(t, app, "manifest-manager", "manifest-secret")
	digest := pushOCIManifest(t, app, token)
	database := openRegistryFixture(t, app.databasePath)
	user, err := model.Query[models.User]().WhereEq("email", "manifest-manager@example.test").First(database.Context(t.Context()))
	if err != nil {
		t.Fatal(err)
	}

	app.clock.ActingAs(&user).Post("/repository-manifests/delete", url.Values{
		"repository": {"public/app"},
		"digest":     {digest},
	}).AssertRedirect("/repositories/public/app")

	assertRegistryManifestStatus(t, app, token, "/v2/public/app/manifests/latest", http.StatusNotFound)
	assertRegistryManifestStatus(t, app, token, "/v2/public/app/manifests/"+digest, http.StatusNotFound)
	app.clock.ActingAs(&user).Post("/repository-manifests/delete", url.Values{
		"repository": {"public/app"},
		"digest":     {digest},
	}).AssertNotFound()
	if !eventually(t, 5*time.Second, 20*time.Millisecond, func() bool {
		manifest, err := model.Query[models.RegistryManifest]().
			WhereEq("repository", "public/app").WhereEq("digest", digest).First(database.Context(t.Context()))
		return err == nil && manifest.DeletedAt != nil
	}) {
		t.Fatal("manifest deletion was not reflected in the browsing projection")
	}
	if !eventually(t, 5*time.Second, 20*time.Millisecond, func() bool {
		tag, err := model.Query[models.RegistryTag]().
			WhereEq("repository", "public/app").WhereEq("tag", "latest").First(database.Context(t.Context()))
		return err == nil && tag.DeletedAt != nil
	}) {
		t.Fatal("manifest deletion left its tag in the browsing projection")
	}
}

func TestAdministratorWithoutDeleteGrantCannotManageRepositoryContent(t *testing.T) {
	app := newHTTPSApplication(t)
	seedPATFixture(t, app.databasePath, "browser-admin", "admin-secret", "browser-admin@example.test",
		"repository:public/app:pull,push", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	token := issueManagementBearer(t, app, "browser-admin", "admin-secret")
	pushOCIManifest(t, app, token)
	database := openRegistryFixture(t, app.databasePath)
	user, err := model.Query[models.User]().WhereEq("email", "browser-admin@example.test").First(database.Context(t.Context()))
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(database.Context(t.Context()), &user, db.Values{"administrator": true}); err != nil {
		t.Fatal(err)
	}

	browser := app.clock.ActingAs(&user)
	browser.Get("/repositories/public/app").AssertOK().AssertProp("can.deleteTag", false)
	browser.Post("/repository-tags/delete", url.Values{"repository": {"public/app"}, "tag": {"latest"}}).
		AssertNotFound()
}

func TestBrowserManagementUsesCurrentAuthorityAndMaintenanceAdmission(t *testing.T) {
	app := newHTTPSApplication(t)
	seedPATFixture(t, app.databasePath, "authority-manager", "authority-secret", "authority-manager@example.test",
		"repository:public/app:pull,push,delete", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	token := issueManagementBearer(t, app, "authority-manager", "authority-secret")
	digest := pushOCIManifest(t, app, token)
	database := openRegistryFixture(t, app.databasePath)
	user, err := model.Query[models.User]().WhereEq("email", "authority-manager@example.test").First(database.Context(t.Context()))
	if err != nil {
		t.Fatal(err)
	}
	browser := app.clock.ActingAs(&user)
	if _, err := db.Table("user_authorization_rules").WhereEq("user_id", user.ID).
		Update(database.Context(t.Context()), db.Values{"actions": `["pull","push"]`}); err != nil {
		t.Fatal(err)
	}
	browser.Post("/repository-tags/delete", url.Values{"repository": {"public/app"}, "tag": {"latest"}}).
		AssertNotFound()

	if _, err := db.Table("user_authorization_rules").WhereEq("user_id", user.ID).
		Update(database.Context(t.Context()), db.Values{"actions": `["pull","push","delete"]`}); err != nil {
		t.Fatal(err)
	}
	if err := services.From(app.clock.Context()).Registry.SetMaintenance(app.clock.Context(), true, user.Email); err != nil {
		t.Fatal(err)
	}
	browser.Post("/repository-manifests/delete", url.Values{"repository": {"public/app"}, "digest": {digest}}).
		AssertServiceUnavailable()
	assertRegistryManifestStatus(t, app, token, "/v2/public/app/manifests/"+digest, http.StatusOK)
}

func TestBrowserManagementFailsClosedWhenMaintenanceStateCannotBeRead(t *testing.T) {
	app := newHTTPSApplication(t)
	seedPATFixture(t, app.databasePath, "db-failure-manager", "db-failure-secret", "db-failure@example.test",
		"repository:public/app:pull,push,delete", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	token := issueManagementBearer(t, app, "db-failure-manager", "db-failure-secret")
	digest := pushOCIManifest(t, app, token)
	database := openRegistryFixture(t, app.databasePath)
	user, err := model.Query[models.User]().WhereEq("email", "db-failure@example.test").First(database.Context(t.Context()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Pool().ExecContext(t.Context(), "DROP TABLE registry_maintenance"); err != nil {
		t.Fatal(err)
	}

	app.clock.ActingAs(&user).Post("/repository-manifests/delete", url.Values{
		"repository": {"public/app"},
		"digest":     {digest},
	}).AssertServiceUnavailable()
	assertRegistryManifestStatus(t, app, token, "/v2/public/app/manifests/"+digest, http.StatusOK)
}

func issueManagementBearer(t *testing.T, app *httpsApplication, id, secret string) string {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet,
		app.origin+"/api/token?service=registry&scope=repository:public/app:pull,push", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.SetBasicAuth(id, secret)
	response, err := app.http.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("issue registry bearer: status=%d body=%s", response.StatusCode, body)
	}
	var issued struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(response.Body).Decode(&issued); err != nil {
		t.Fatal(err)
	}
	return issued.Token
}

func assertRegistryManifestStatus(t *testing.T, app *httpsApplication, token, path string, want int) {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, app.origin+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Accept", "application/vnd.oci.image.manifest.v1+json")
	response, err := app.http.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != want {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("GET %s: status=%d want=%d body=%q", path, response.StatusCode, want, body)
	}
}
