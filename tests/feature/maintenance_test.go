package feature_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"app/database/factories"
	"app/models"
	"app/tests"
	"go.laravel.com/db"
)

func TestMaintenanceControlsAreAdministratorOnly(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	ordinary := client.Create(factories.User)

	client.Get("/admin/maintenance").AssertRedirect("/login")
	client.ActingAs(&ordinary).Get("/admin/maintenance").AssertForbidden()
	client.ActingAs(&ordinary).PostJSON("/admin/maintenance", map[string]string{"action": "block"}).
		AssertForbidden()
	client.ActingAs(&admin).Get("/admin/maintenance/status").
		AssertOK().
		AssertJSON(map[string]any{"blocked": false, "ready": true})
	client.ActingAs(&admin).Get("/admin/maintenance").AssertOK().
		AssertInertia("Admin/Maintenance/Index").AssertProp("blocked", false)

	client.ActingAs(&admin).PostJSON("/admin/maintenance", map[string]string{"action": "block"}).
		AssertServiceUnavailable()
}

func TestMaintenanceWaitsForAnAdmittedStreamingUpload(t *testing.T) {
	app := newHTTPSApplication(t)
	admin := app.clock.Create(factories.User, func(user *models.User) { user.Administrator = true })
	seedPATFixture(t, app.databasePath, "drain-pat", "drain-secret", "drain-user",
		"repository:drain-fixture:pull,push", time.Now().Add(time.Hour))

	tokenRequest, err := http.NewRequest(http.MethodGet,
		app.origin+"/api/token?service=registry&scope=repository:drain-fixture:pull,push", nil)
	if err != nil {
		t.Fatal(err)
	}
	tokenRequest.SetBasicAuth("drain-pat", "drain-secret")
	tokenResponse, err := app.http.Do(tokenRequest)
	if err != nil {
		t.Fatal(err)
	}
	var token struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(tokenResponse.Body).Decode(&token); err != nil {
		t.Fatal(err)
	}
	tokenResponse.Body.Close()

	start, err := http.NewRequest(http.MethodPost, app.origin+"/v2/drain-fixture/blobs/uploads/", nil)
	if err != nil {
		t.Fatal(err)
	}
	start.Header.Set("Authorization", "Bearer "+token.Token)
	startResponse, err := app.http.Do(start)
	if err != nil {
		t.Fatal(err)
	}
	uploadURL := startResponse.Header.Get("Location")
	startResponse.Body.Close()
	if uploadURL == "" {
		t.Fatal("upload initiation did not return a resumable upload location")
	}
	if uploadURL[0] == '/' {
		uploadURL = app.origin + uploadURL
	}

	reader, writer := io.Pipe()
	chunk, err := http.NewRequest(http.MethodPatch, uploadURL, reader)
	if err != nil {
		t.Fatal(err)
	}
	chunk.Header.Set("Authorization", "Bearer "+token.Token)
	chunk.Header.Set("Content-Type", "application/octet-stream")
	uploadDone := make(chan error, 1)
	go func() {
		response, err := app.http.Do(chunk)
		if err == nil {
			response.Body.Close()
			if response.StatusCode != http.StatusAccepted {
				err = fmt.Errorf("upload chunk returned %d", response.StatusCode)
			}
		}
		uploadDone <- err
	}()
	if _, err := writer.Write([]byte("a partial upload chunk")); err != nil {
		t.Fatal(err)
	}

	maintenanceDone := make(chan struct{})
	go func() {
		app.clock.ActingAs(&admin).PostJSON("/admin/maintenance", map[string]string{"action": "block"}).
			AssertOK().AssertProp("blocked", true).AssertProp("ready", true)
		close(maintenanceDone)
	}()
	select {
	case <-maintenanceDone:
		t.Fatal("maintenance reported ready before the admitted upload drained")
	case <-time.After(100 * time.Millisecond):
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-uploadDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("streaming upload did not finish")
	}
	select {
	case <-maintenanceDone:
	case <-time.After(5 * time.Second):
		t.Fatal("maintenance did not finish after the upload drained")
	}
}

func TestBlockedRegistryRejectsUploadsAcrossRestartAndPreservesReadChallenges(t *testing.T) {
	app := newHTTPSApplication(t)
	admin := app.clock.Create(factories.User, func(user *models.User) { user.Administrator = true })

	app.clock.ActingAs(&admin).PostJSON("/admin/maintenance", map[string]string{"action": "block"}).
		AssertOK().AssertInertia("Admin/Maintenance/Index").AssertProp("blocked", true).AssertProp("ready", true)
	app.clock.AssertDatabaseHas("security_audit_events", db.Values{
		"actor": admin.Email, "target": "registry", "event": "maintenance.blocked", "outcome": "success",
	})

	for _, request := range []struct{ method, path string }{
		{http.MethodPost, "/v2/team/app/blobs/uploads/"},
		{http.MethodPatch, "/v2/team/app/blobs/uploads/upload-id?digest=sha256%3Aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		{http.MethodPut, "/v2/team/app/blobs/uploads/upload-id?digest=sha256%3Aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		{http.MethodPut, "/v2/team/app/manifests/latest"},
		{http.MethodDelete, "/v2/team/app/manifests/sha256%3Aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		{http.MethodPost, "/v2/team/app/blobs/uploads/?mount=sha256%3Aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa&from=other"},
	} {
		writeRegistryRequest(t, app, request.method, request.path, http.StatusServiceUnavailable)
	}
	writeRegistryRequest(t, app, http.MethodGet, "/v2/", http.StatusUnauthorized)

	app.restartRegistry(t)
	writeRegistryRequest(t, app, http.MethodPost, "/v2/team/app/blobs/uploads/", http.StatusServiceUnavailable)
	app.clock.ActingAs(&admin).PostJSON("/admin/maintenance", map[string]string{"action": "recover"}).
		AssertOK().AssertInertia("Admin/Maintenance/Index").AssertProp("blocked", false)
	app.clock.AssertDatabaseCount("security_audit_events", 2)
	writeRegistryRequest(t, app, http.MethodPost, "/v2/team/app/blobs/uploads/", http.StatusUnauthorized)
}

func writeRegistryRequest(t *testing.T, app *httpsApplication, method, path string, want int) {
	t.Helper()
	request, err := http.NewRequest(method, app.origin+path, bytes.NewReader(nil))
	if err != nil {
		t.Fatal(err)
	}
	response, err := app.http.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != want {
		t.Fatalf("%s %s: got %d, want %d", method, path, response.StatusCode, want)
	}
}
