package feature_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/schema"

	"github.com/eslym/registry-auth/app/models"
	"github.com/eslym/registry-auth/app/services"
	"github.com/eslym/registry-auth/database/factories"
)

func TestTagProjectionRollsBackAndRecordsFailureWhenSuccessAuditFails(t *testing.T) {
	app := newHTTPSApplication(t)
	seedPATFixture(t, app.databasePath, "manager", "secret", "manager@example.test",
		"repository:public/app:pull,push,delete", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	token := issueManagementBearer(t, app, "manager", "secret")
	pushOCIManifest(t, app, token)
	database := openRegistryFixture(t, app.databasePath)
	ctx := database.Context(t.Context())
	user, err := model.Query[models.User]().WhereEq("email", "manager@example.test").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Force just the success insert to fail, leaving the failure path writable.
	if err := schema.Alter(ctx, "security_audit_events", func(table *schema.Blueprint) {
		table.Unique("event", "outcome")
	}); err != nil {
		t.Fatal(err)
	}
	if err := model.Create(ctx, &models.SecurityAuditEvent{Event: "repository.tag.deleted", Outcome: "success"}); err != nil {
		t.Fatal(err)
	}
	app.clock.ActingAs(&user).Post("/repository-tags/delete", url.Values{
		"repository": {"public/app"}, "tag": {"latest"},
	}).AssertStatus(500)
	tag, err := model.Query[models.RegistryTag]().WhereEq("repository", "public/app").WhereEq("tag", "latest").First(ctx)
	if err != nil || tag.DeletedAt != nil {
		t.Fatalf("projection changed without a success audit: %+v, %v", tag, err)
	}
	assertDeletionAuditOutcome(t, database, user.ID, "repository.tag.deleted", "public/app:latest", "failure")
}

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
	browser.Post("/repository-tags/delete", url.Values{"repository": {"public/app"}, "tag": {"invalid/tag"}}).
		AssertInvalid("tag")
	browser.Post("/repository-manifests/delete", url.Values{"repository": {"public/app"}, "digest": {"not-a-digest"}}).
		AssertInvalid("digest")

	browser.Post("/repository-tags/delete", url.Values{
		"repository": {"public/app"},
		"tag":        {"latest"},
	}).AssertRedirect("/repositories/public/app")

	assertRegistryManifestStatus(t, app, token, "/v2/public/app/manifests/"+digest, http.StatusOK)
	assertRegistryManifestStatus(t, app, token, "/v2/public/app/manifests/latest", http.StatusNotFound)
	assertRegistryBlobStatus(t, app, token, "sha256:9d99a75171aea000c711b34c0e5e3f28d3d537dd99d110eafbfbc2bd8e52c2bf", http.StatusOK)
	if !eventually(t, 5*time.Second, 20*time.Millisecond, func() bool {
		tag, err := model.Query[models.RegistryTag]().
			WhereEq("repository", "public/app").WhereEq("tag", "latest").First(database.Context(t.Context()))
		return err == nil && tag.DeletedAt != nil
	}) {
		t.Fatal("tag deletion was not reflected in the browsing projection")
	}
	event := assertDeletionAuditOutcome(t, database, user.ID, "repository.tag.deleted", "public/app:latest", "success")
	if strings.Contains(fmt.Sprint(event), "content-secret") {
		t.Fatal("tag deletion audit leaked a credential")
	}

	browser.Post("/repository-manifests/delete", url.Values{"repository": {"public/app"}, "digest": {digest}}).
		AssertRedirect("/repositories/public/app")
	assertRegistryManifestStatus(t, app, token, "/v2/public/app/manifests/"+digest, http.StatusNotFound)
	assertRegistryBlobStatus(t, app, token, "sha256:9d99a75171aea000c711b34c0e5e3f28d3d537dd99d110eafbfbc2bd8e52c2bf", http.StatusOK)
}

func TestBrowserManifestDeletionUsesRegistryServiceAndRemovesItsTag(t *testing.T) {
	app := newHTTPSApplication(t)
	deletedAt := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	app.clock.TravelTo(deletedAt.Add(-time.Minute))
	seedPATFixture(t, app.databasePath, "manifest-manager", "manifest-secret", "manifest-manager@example.test",
		"repository:public/app:pull,push,delete", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	token := issueManagementBearer(t, app, "manifest-manager", "manifest-secret")
	digest := pushOCIManifest(t, app, token)
	database := openRegistryFixture(t, app.databasePath)
	user, err := model.Query[models.User]().WhereEq("email", "manifest-manager@example.test").First(database.Context(t.Context()))
	if err != nil {
		t.Fatal(err)
	}

	app.clock.TravelTo(deletedAt)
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
		return err == nil && manifest.DeletedAt != nil && manifest.ObservedAt.Equal(deletedAt)
	}) {
		t.Fatal("manifest deletion was not reflected in the browsing projection")
	}
	if !eventually(t, 5*time.Second, 20*time.Millisecond, func() bool {
		tag, err := model.Query[models.RegistryTag]().
			WhereEq("repository", "public/app").WhereEq("tag", "latest").First(database.Context(t.Context()))
		return err == nil && tag.DeletedAt != nil && tag.ObservedAt.Equal(deletedAt)
	}) {
		t.Fatal("manifest deletion left its tag in the browsing projection")
	}
	event := assertDeletionAuditOutcome(t, database, user.ID, "repository.manifest.deleted", "public/app@"+digest, "success")
	assertDeletionAuditOutcome(t, database, user.ID, "repository.manifest.deleted", "public/app@"+digest, "failure")
	if strings.Contains(fmt.Sprint(event), "manifest-secret") {
		t.Fatal("manifest deletion audit leaked a credential")
	}
}

func TestBrowserManifestDeletionRemovesEveryTagForTheDigest(t *testing.T) {
	app := newHTTPSApplication(t)
	seedPATFixture(t, app.databasePath, "multi-tag-manager", "multi-tag-secret", "multi-tag@example.test",
		"repository:public/app:pull,push,delete", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	token := issueManagementBearer(t, app, "multi-tag-manager", "multi-tag-secret")
	digest := pushOCIManifest(t, app, token)

	get, err := http.NewRequest(http.MethodGet, app.origin+"/v2/public/app/manifests/"+digest, nil)
	if err != nil {
		t.Fatal(err)
	}
	get.Header.Set("Authorization", "Bearer "+token)
	get.Header.Set("Accept", "application/vnd.oci.image.manifest.v1+json")
	response, err := app.http.Do(get)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("read manifest to assign second tag: status=%d err=%v", response.StatusCode, err)
	}
	put, err := http.NewRequest(http.MethodPut, app.origin+"/v2/public/app/manifests/stable", strings.NewReader(string(manifest)))
	if err != nil {
		t.Fatal(err)
	}
	put.Header.Set("Authorization", "Bearer "+token)
	put.Header.Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
	response, err = app.http.Do(put)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("assign second tag: status=%d", response.StatusCode)
	}

	database := openRegistryFixture(t, app.databasePath)
	user, err := model.Query[models.User]().WhereEq("email", "multi-tag@example.test").First(database.Context(t.Context()))
	if err != nil {
		t.Fatal(err)
	}
	app.clock.ActingAs(&user).Post("/repository-manifests/delete", url.Values{
		"repository": {"public/app"}, "digest": {digest},
	}).AssertRedirect("/repositories/public/app")

	for _, reference := range []string{"latest", "stable", digest} {
		assertRegistryManifestStatus(t, app, token, "/v2/public/app/manifests/"+reference, http.StatusNotFound)
	}
	if !eventually(t, 5*time.Second, 20*time.Millisecond, func() bool {
		for _, tagName := range []string{"latest", "stable"} {
			tag, err := model.Query[models.RegistryTag]().
				WhereEq("repository", "public/app").WhereEq("tag", tagName).First(database.Context(t.Context()))
			if err != nil || tag.DeletedAt == nil {
				return false
			}
		}
		return true
	}) {
		t.Fatal("manifest deletion did not reconcile all tag references")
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
	assertDeletionAuditOutcome(t, openRegistryFixture(t, app.databasePath), user.ID, "repository.tag.deleted", "public/app:latest", "failure")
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
	if err := services.From(app.clock.Context()).Registry.SetMaintenance(app.clock.Context(), true, user.ID); err != nil {
		t.Fatal(err)
	}
	browser.Post("/repository-manifests/delete", url.Values{"repository": {"public/app"}, "digest": {digest}}).
		AssertServiceUnavailable()
	assertRegistryManifestStatus(t, app, token, "/v2/public/app/manifests/"+digest, http.StatusOK)
	assertDeletionAuditOutcome(t, database, user.ID, "repository.manifest.deleted", "public/app@"+digest, "failure")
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
	if err := schema.Drop(db.Outside(database.Context(t.Context())), "registry_maintenance"); err != nil {
		t.Fatal(err)
	}

	app.clock.ActingAs(&user).Post("/repository-manifests/delete", url.Values{
		"repository": {"public/app"},
		"digest":     {digest},
	}).AssertServiceUnavailable()
	assertRegistryManifestStatus(t, app, token, "/v2/public/app/manifests/"+digest, http.StatusOK)
	assertDeletionAuditOutcome(t, database, user.ID, "repository.manifest.deleted", "public/app@"+digest, "failure")
}

func TestBrowserManagementFailsClosedWhenCurrentAuthorityCannotBeRead(t *testing.T) {
	app := newHTTPSApplication(t)
	seedPATFixture(t, app.databasePath, "authority-db-manager", "authority-db-secret", "authority-db@example.test",
		"repository:public/app:pull,push,delete", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	token := issueManagementBearer(t, app, "authority-db-manager", "authority-db-secret")
	digest := pushOCIManifest(t, app, token)
	database := openRegistryFixture(t, app.databasePath)
	user, err := model.Query[models.User]().WhereEq("email", "authority-db@example.test").First(database.Context(t.Context()))
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.Drop(db.Outside(database.Context(t.Context())), "user_authorization_rules"); err != nil {
		t.Fatal(err)
	}

	app.clock.ActingAs(&user).Post("/repository-tags/delete", url.Values{
		"repository": {"public/app"},
		"tag":        {"latest"},
	}).AssertStatus(http.StatusInternalServerError)
	tag, err := model.Query[models.RegistryTag]().
		WhereEq("repository", "public/app").WhereEq("tag", "latest").First(database.Context(t.Context()))
	if err != nil || tag.DeletedAt != nil {
		t.Fatalf("content changed despite authority database failure: tag=%+v err=%v (digest %s)", tag, err, digest)
	}
	assertDeletionAuditOutcome(t, database, user.ID, "repository.tag.deleted", "public/app:latest", "failure")
}

func assertDeletionAuditOutcome(t *testing.T, database *db.DB, userID int64, eventName, target, outcome string) models.SecurityAuditEvent {
	t.Helper()
	event, err := model.Query[models.SecurityAuditEvent]().
		WhereEq("event", eventName).WhereEq("target", target).WhereEq("outcome", outcome).First(database.Context(t.Context()))
	if err != nil || event.ActorLiteral != "" || event.ActorType == nil || *event.ActorType != "user" ||
		event.ActorID == nil || *event.ActorID != userID || event.TargetType != nil || event.TargetID != nil ||
		event.TargetLiteral != target || event.OccurredAt == 0 {
		t.Fatalf("deletion audit outcome=%q event=%+v err=%v, want %q", event.Outcome, event, err, outcome)
	}
	return event
}

func TestBrowserDeletionAndMaintenanceBlockShareAdmissionBarrier(t *testing.T) {
	app := newHTTPSApplication(t)
	admin := app.clock.Create(factories.User, func(user *models.User) { user.Administrator = true })
	seedPATFixture(t, app.databasePath, "racing-manager", "racing-secret", "racing@example.test",
		"repository:public/app:pull,push,delete", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	token := issueManagementBearer(t, app, "racing-manager", "racing-secret")
	pushOCIManifest(t, app, token)
	database := openRegistryFixture(t, app.databasePath)
	user, err := model.Query[models.User]().WhereEq("email", "racing@example.test").First(database.Context(t.Context()))
	if err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	deleteResult := make(chan int, 1)
	maintenanceResult := make(chan int, 1)
	var pending sync.WaitGroup
	pending.Add(2)
	go func() {
		defer pending.Done()
		<-start
		deleteResult <- app.clock.ActingAs(&user).Post("/repository-tags/delete", url.Values{
			"repository": {"public/app"},
			"tag":        {"latest"},
		}).Status
	}()
	go func() {
		defer pending.Done()
		<-start
		maintenanceResult <- app.clock.ActingAs(&admin).
			PostJSON("/admin/maintenance", map[string]string{"action": "block"}).Status
	}()
	close(start)
	pending.Wait()
	deleteStatus, maintenanceStatus := <-deleteResult, <-maintenanceResult
	if maintenanceStatus != http.StatusOK {
		t.Fatalf("maintenance block returned %d, want %d", maintenanceStatus, http.StatusOK)
	}
	if deleteStatus != http.StatusFound && deleteStatus != http.StatusServiceUnavailable {
		t.Fatalf("concurrent browser deletion returned unexpected status %d", deleteStatus)
	}
	if deleteStatus == http.StatusFound {
		assertRegistryManifestStatus(t, app, token, "/v2/public/app/manifests/latest", http.StatusNotFound)
		return
	}
	assertRegistryManifestStatus(t, app, token, "/v2/public/app/manifests/latest", http.StatusOK)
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

func assertRegistryBlobStatus(t *testing.T, app *httpsApplication, token, digest string, want int) {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, app.origin+"/v2/public/app/blobs/"+digest, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := app.http.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != want {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("GET blob %s: status=%d want=%d body=%q", digest, response.StatusCode, want, body)
	}
}
