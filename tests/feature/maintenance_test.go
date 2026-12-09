package feature_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/tests"
	"go.laravel.com/date"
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

func TestAdministratorsCanCollectGarbageWithoutReopeningWrites(t *testing.T) {
	app := newHTTPSApplication(t)
	admin := app.clock.Create(factories.User, func(user *models.User) { user.Administrator = true })

	app.clock.ActingAs(&admin).PostJSON("/admin/maintenance", map[string]string{"action": "gc"}).
		AssertOK().AssertInertia("Admin/Maintenance/Index").
		AssertProp("blocked", true).AssertProp("ready", true).AssertProp("outcome", "collected")
	app.clock.AssertDatabaseHas("security_audit_events", db.Values{
		"actor": admin.Email, "target": "registry", "event": "maintenance.garbage_collected", "outcome": "success",
	})
	writeRegistryRequest(t, app, http.MethodPost, "/v2/team/app/blobs/uploads/", http.StatusServiceUnavailable)
	app.clock.ActingAs(&admin).Get("/admin/maintenance").AssertOK().
		AssertInertia("Admin/Maintenance/Index").AssertProp("outcome", "collected")
	app.clock.ActingAs(&admin).PostJSON("/admin/maintenance", map[string]string{"action": "recover"}).
		AssertOK().AssertProp("blocked", false)
}

func TestGarbageCollectionPreservesReachableAndConservativelyRetainedContent(t *testing.T) {
	app := newHTTPSApplication(t)
	verifyGarbageCollectionContent(t, app)
}

func TestGarbageCollectionAgainstS3CompatibleStorage(t *testing.T) {
	bucket, region, endpoint := os.Getenv("REGISTRY_GC_S3_BUCKET"), os.Getenv("REGISTRY_GC_S3_REGION"), os.Getenv("REGISTRY_GC_S3_ENDPOINT")
	if bucket == "" || region == "" || endpoint == "" {
		t.Skip("S3 GC integration skipped: set REGISTRY_GC_S3_BUCKET, REGISTRY_GC_S3_REGION, and REGISTRY_GC_S3_ENDPOINT for an accessible HTTPS S3-compatible service")
	}
	env := map[string]string{
		"REGISTRY_STORAGE": "s3", "REGISTRY_S3_BUCKET": bucket, "REGISTRY_S3_REGION": region,
		"REGISTRY_S3_ENDPOINT": endpoint, "REGISTRY_S3_ACCESS_KEY": os.Getenv("REGISTRY_GC_S3_ACCESS_KEY"),
		"REGISTRY_S3_SECRET_KEY": os.Getenv("REGISTRY_GC_S3_SECRET_KEY"),
	}
	verifyGarbageCollectionContent(t, newHTTPSApplicationWithEnv(t, env))
}

func TestGarbageCollectionStorageFailureIsNotTreatedAsEmptyStore(t *testing.T) {
	storagePath := t.TempDir() + "/registry-content"
	app := newHTTPSApplicationWithEnv(t, map[string]string{"REGISTRY_STORAGE_PATH": storagePath})
	admin := app.clock.Create(factories.User, func(user *models.User) { user.Administrator = true })
	movedPath := storagePath + "-unavailable"
	if err := os.Rename(storagePath, movedPath); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Rename(movedPath, storagePath); err != nil {
			t.Errorf("restore registry storage fixture: %v", err)
		}
	})

	app.clock.ActingAs(&admin).PostJSON("/admin/maintenance", map[string]string{"action": "gc"}).
		AssertStatus(http.StatusInternalServerError)
	app.clock.ActingAs(&admin).Get("/admin/maintenance/status").AssertOK().
		AssertJSON(map[string]any{"blocked": true, "ready": false, "outcome": "failed"})
}

func TestGarbageCollectionFailsClosedWhenNestedManifestLosesBlobRoot(t *testing.T) {
	storagePath := filepath.Join(t.TempDir(), "registry-content")
	app := newHTTPSApplicationWithEnv(t, map[string]string{"REGISTRY_STORAGE_PATH": storagePath})
	admin := app.clock.Create(factories.User, func(user *models.User) { user.Administrator = true })
	seedPATFixture(t, app.databasePath, "nested-gc-pat", "nested-gc-secret", "nested-gc-user",
		"repository:team/app:pull,push", time.Now().Add(time.Hour))
	bearer := registryBearer(t, app, "nested-gc-pat", "nested-gc-secret", "repository:team/app:pull,push")
	configDigest := putRegistryBlob(t, app, bearer, "team/app", nil)
	manifest, err := json.Marshal(map[string]any{
		"schemaVersion": 2, "mediaType": "application/vnd.oci.image.manifest.v1+json",
		"config": map[string]any{"mediaType": "application/vnd.oci.empty.v1+json", "digest": configDigest, "size": 0},
		"layers": []any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	pushRegistryManifest(t, app, bearer, "team/app", manifest, "latest")

	blobRoot := filepath.Join(storagePath, "docker", "registry", "v2", "blobs")
	missingBlobRoot := blobRoot + "-unavailable"
	if err := os.Rename(blobRoot, missingBlobRoot); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Rename(missingBlobRoot, blobRoot); err != nil {
			t.Errorf("restore nested repository blob fixture: %v", err)
		}
	})

	app.clock.ActingAs(&admin).PostJSON("/admin/maintenance", map[string]string{"action": "gc"}).
		AssertStatus(http.StatusInternalServerError)
	app.clock.ActingAs(&admin).Get("/admin/maintenance/status").AssertOK().
		AssertJSON(map[string]any{"blocked": true, "ready": false, "outcome": "failed"})
}

func TestConcurrentGarbageCollectionRequestsAreSerialized(t *testing.T) {
	app := newHTTPSApplication(t)
	admin := app.clock.Create(factories.User, func(user *models.User) { user.Administrator = true })
	start := make(chan struct{})
	results := make(chan int, 2)
	for range 2 {
		go func() {
			<-start
			results <- app.clock.ActingAs(&admin).PostJSON("/admin/maintenance", map[string]string{"action": "gc"}).Status
		}()
	}
	close(start)
	for range 2 {
		if status := <-results; status != http.StatusOK {
			t.Errorf("garbage collection returned %d, want %d", status, http.StatusOK)
		}
	}
	app.clock.AssertDatabaseCount("security_audit_events", 4)
	app.clock.ActingAs(&admin).Get("/admin/maintenance/status").AssertOK().
		AssertJSON(map[string]any{"blocked": true, "ready": true, "outcome": "collected"})
}

func verifyGarbageCollectionContent(t *testing.T, app *httpsApplication) {
	t.Helper()
	admin := app.clock.Create(factories.User, func(user *models.User) { user.Administrator = true })
	seedPATFixture(t, app.databasePath, "gc-pat", "gc-secret", "gc-user",
		"repository:gc-one:pull,push repository:gc-two:pull,push", time.Now().Add(time.Hour))
	bearer := registryBearer(t, app, "gc-pat", "gc-secret", "repository:gc-one:pull,push")
	secondBearer := registryBearer(t, app, "gc-pat", "gc-secret", "repository:gc-two:pull,push repository:gc-one:pull")

	layer := []byte("shared layer content that must survive collection")
	layerDigest := putRegistryBlob(t, app, bearer, "gc-one", layer)
	emptyDigest := putRegistryBlob(t, app, bearer, "gc-one", nil)
	putRegistryBlob(t, app, secondBearer, "gc-two", nil)
	mountRegistryBlob(t, app, secondBearer, "gc-two", "gc-one", layerDigest)
	manifest := func(name, digest string) []byte {
		data, err := json.Marshal(map[string]any{
			"schemaVersion": 2, "mediaType": "application/vnd.oci.image.manifest.v1+json",
			"config":      map[string]any{"mediaType": "application/vnd.oci.empty.v1+json", "digest": digest, "size": 0},
			"layers":      []any{map[string]any{"mediaType": "application/vnd.oci.image.layer.v1.tar", "digest": layerDigest, "size": len(layer)}},
			"annotations": map[string]string{"fixture": name},
		})
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	child := manifest("referenced-child", emptyDigest)
	childDigest := pushRegistryManifest(t, app, bearer, "gc-one", child)
	index, err := json.Marshal(map[string]any{
		"schemaVersion": 2, "mediaType": "application/vnd.oci.image.index.v1+json",
		"manifests": []any{map[string]any{"mediaType": "application/vnd.oci.image.manifest.v1+json",
			"digest": childDigest, "size": len(child), "platform": map[string]string{"os": "linux", "architecture": "amd64"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	pushRegistryManifest(t, app, bearer, "gc-one", index, "latest")
	pushRegistryManifest(t, app, secondBearer, "gc-two", manifest("shared-layer", emptyDigest), "latest")
	untagged := manifest("untagged-manifest", emptyDigest)
	untaggedDigest := pushRegistryManifest(t, app, bearer, "gc-one", untagged)

	app.clock.ActingAs(&admin).PostJSON("/admin/maintenance", map[string]string{"action": "gc"}).
		AssertOK().AssertProp("outcome", "collected")

	for _, content := range []struct {
		repository, reference string
		want                  []byte
	}{
		{"gc-one", "latest", index}, {"gc-one", childDigest, child},
		{"gc-one", untaggedDigest, untagged}, {"gc-two", "latest", manifest("shared-layer", emptyDigest)},
	} {
		requestBearer := bearer
		if content.repository == "gc-two" {
			requestBearer = secondBearer
		}
		response := registryRequest(t, app, http.MethodGet,
			"/v2/"+content.repository+"/manifests/"+content.reference, requestBearer, nil)
		got, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil || response.StatusCode != http.StatusOK || !bytes.Equal(got, content.want) {
			t.Fatalf("manifest %s@%s after GC: status=%d bytes=%d err=%v", content.repository, content.reference, response.StatusCode, len(got), err)
		}
	}
	response := registryRequest(t, app, http.MethodGet, "/v2/gc-two/blobs/"+layerDigest, secondBearer, nil)
	got, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || response.StatusCode != http.StatusOK || !bytes.Equal(got, layer) {
		t.Fatalf("shared layer after GC: status=%d bytes=%d err=%v", response.StatusCode, len(got), err)
	}
}

func registryBearer(t *testing.T, app *httpsApplication, patID, secret, scope string) string {
	t.Helper()
	query := url.Values{"service": {"registry"}}
	for _, requested := range strings.Fields(scope) {
		query.Add("scope", requested)
	}
	request, err := http.NewRequest(http.MethodGet, app.origin+"/api/token?"+query.Encode(), nil)
	if err != nil {
		t.Fatal(err)
	}
	request.SetBasicAuth(patID, secret)
	response, err := app.http.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var token struct {
		Token string `json:"token"`
	}
	if response.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(response.Body)
		t.Fatalf("issue registry bearer: status=%d body=%q", response.StatusCode, data)
	}
	if err := json.NewDecoder(response.Body).Decode(&token); err != nil {
		t.Fatal(err)
	}
	if token.Token == "" {
		t.Fatalf("issue registry bearer: status=%d", response.StatusCode)
	}
	return token.Token
}

func putRegistryBlob(t *testing.T, app *httpsApplication, bearer, repository string, content []byte) string {
	t.Helper()
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256(content))
	start := registryRequest(t, app, http.MethodPost, "/v2/"+repository+"/blobs/uploads/", bearer, nil)
	location := start.Header.Get("Location")
	start.Body.Close()
	if start.StatusCode != http.StatusAccepted || location == "" {
		t.Fatalf("start blob upload: status=%d location=%q", start.StatusCode, location)
	}
	target := location
	if !strings.HasPrefix(target, "https://") {
		target = app.origin + target
	}
	parsed, err := url.Parse(target)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	query.Set("digest", digest)
	parsed.RawQuery = query.Encode()
	response := registryRequest(t, app, http.MethodPut, parsed.String(), bearer, bytes.NewReader(content))
	response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("upload blob %s: status=%d", digest, response.StatusCode)
	}
	return digest
}

func mountRegistryBlob(t *testing.T, app *httpsApplication, bearer, repository, source, digest string) {
	t.Helper()
	response := registryRequest(t, app, http.MethodPost,
		"/v2/"+repository+"/blobs/uploads/?mount="+url.QueryEscape(digest)+"&from="+url.QueryEscape(source), bearer, nil)
	response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("mount shared blob %s: status=%d", digest, response.StatusCode)
	}
}

func pushRegistryManifest(t *testing.T, app *httpsApplication, bearer, repository string, content []byte, tag ...string) string {
	t.Helper()
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256(content))
	reference := digest
	if len(tag) > 0 {
		reference = tag[0]
	}
	response := registryRequest(t, app, http.MethodPut, "/v2/"+repository+"/manifests/"+reference, bearer, bytes.NewReader(content))
	response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("push manifest %s: status=%d", reference, response.StatusCode)
	}
	return digest
}

func registryRequest(t *testing.T, app *httpsApplication, method, path, bearer string, body io.Reader) *http.Response {
	t.Helper()
	target := path
	if !strings.HasPrefix(path, "https://") {
		target = app.origin + path
	}
	var content []byte
	if body != nil {
		var err error
		content, err = io.ReadAll(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	request, err := http.NewRequest(method, target, bytes.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+bearer)
	if strings.Contains(path, "/manifests/") {
		request.Header.Set("Accept", "application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json")
	}
	if method == http.MethodPut && strings.Contains(path, "/manifests/") {
		mediaType := "application/vnd.oci.image.manifest.v1+json"
		if bytes.Contains(content, []byte("application/vnd.oci.image.index.v1+json")) {
			mediaType = "application/vnd.oci.image.index.v1+json"
		}
		request.Header.Set("Content-Type", mediaType)
	}
	response, err := app.http.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	return response
}

func TestGarbageCollectionResultFailureStaysBlockedAfterRestart(t *testing.T) {
	app := newHTTPSApplication(t)
	admin := app.clock.Create(factories.User, func(user *models.User) { user.Administrator = true })
	database := openRegistryFixture(t, app.databasePath)
	_, err := database.Pool().ExecContext(t.Context(), `CREATE TRIGGER reject_gc_result BEFORE UPDATE ON registry_maintenance
		WHEN NEW.outcome = 'collected' BEGIN SELECT RAISE(ABORT, 'simulated result persistence failure'); END`)
	if err != nil {
		t.Fatal(err)
	}

	app.clock.ActingAs(&admin).PostJSON("/admin/maintenance", map[string]string{"action": "gc"}).
		AssertStatus(500)
	app.restartRegistry(t)
	writeRegistryRequest(t, app, http.MethodPost, "/v2/team/app/blobs/uploads/", http.StatusServiceUnavailable)
	app.clock.ActingAs(&admin).Get("/admin/maintenance/status").AssertOK().
		AssertJSON(map[string]any{"blocked": true, "ready": true, "outcome": "blocked"})
	app.clock.ActingAs(&admin).PostJSON("/admin/maintenance", map[string]string{"action": "recover"}).
		AssertOK().AssertProp("blocked", false)
}

func TestGarbageCollectionWaitsForAnAdmittedStreamingUpload(t *testing.T) {
	app := newHTTPSApplication(t)
	admin := app.clock.Create(factories.User, func(user *models.User) { user.Administrator = true })
	seedPATFixture(t, app.databasePath, "drain-pat", "drain-secret", "drain-user",
		"repository:drain-fixture:pull,push", date.Now(app.clock.Context()).Add(time.Hour))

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
	t.Cleanup(func() { _ = writer.Close() })
	chunk, err := http.NewRequest(http.MethodPatch, uploadURL, reader)
	if err != nil {
		t.Fatal(err)
	}
	chunk.Header.Set("Authorization", "Bearer "+token.Token)
	chunk.Header.Set("Content-Type", "application/octet-stream")
	chunk.Header.Set("Expect", "100-continue")
	continueSent := make(chan struct{})
	trace := &httptrace.ClientTrace{Got100Continue: func() { close(continueSent) }}
	chunk = chunk.WithContext(httptrace.WithClientTrace(chunk.Context(), trace))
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
	select {
	case <-continueSent:
	case err := <-uploadDone:
		t.Fatalf("streaming upload ended before admission was acknowledged: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("server did not begin reading the streaming upload")
	}
	if _, err := writer.Write([]byte("a partial upload chunk")); err != nil {
		t.Fatal(err)
	}

	maintenanceDone := make(chan struct{})
	go func() {
		app.clock.ActingAs(&admin).PostJSON("/admin/maintenance", map[string]string{"action": "gc"}).
			AssertOK().AssertProp("blocked", true).AssertProp("ready", true).AssertProp("outcome", "collected")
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

func TestFailedMaintenanceTransitionPersistsFailClosedState(t *testing.T) {
	app := newHTTPSApplication(t)
	admin := app.clock.Create(factories.User, func(user *models.User) { user.Administrator = true })
	database := openRegistryFixture(t, app.databasePath)
	_, err := database.Pool().ExecContext(t.Context(), `CREATE TRIGGER reject_draining BEFORE UPDATE ON registry_maintenance
		WHEN NEW.outcome = 'draining' BEGIN SELECT RAISE(ABORT, 'simulated transition failure'); END`)
	if err != nil {
		t.Fatal(err)
	}

	app.clock.ActingAs(&admin).PostJSON("/admin/maintenance", map[string]string{"action": "block"}).
		AssertStatus(500)

	app.clock.ActingAs(&admin).Get("/admin/maintenance/status").AssertOK().
		AssertJSON(map[string]any{"blocked": true, "ready": false, "outcome": "failed"})
	app.clock.AssertDatabaseHas("security_audit_events", db.Values{
		"actor": admin.Email, "target": "registry", "event": "maintenance.failed", "outcome": "failure",
	})
	app.restartRegistry(t)
	writeRegistryRequest(t, app, http.MethodPost, "/v2/team/app/blobs/uploads/", http.StatusServiceUnavailable)

	_, err = database.Pool().ExecContext(t.Context(), "DROP TRIGGER reject_draining")
	if err != nil {
		t.Fatal(err)
	}
	app.clock.ActingAs(&admin).PostJSON("/admin/maintenance", map[string]string{"action": "recover"}).
		AssertOK().AssertInertia("Admin/Maintenance/Index").AssertProp("blocked", false)
	writeRegistryRequest(t, app, http.MethodPost, "/v2/team/app/blobs/uploads/", http.StatusUnauthorized)
}

func TestCanceledMaintenanceContextStillPersistsFailClosedState(t *testing.T) {
	app := newHTTPSApplication(t)
	admin := app.clock.Create(factories.User, func(user *models.User) { user.Administrator = true })
	ctx, cancel := context.WithCancel(app.clock.Context())
	cancel()

	err := services.From(app.clock.Context()).Registry.SetMaintenance(ctx, true, admin.Email)
	if err == nil {
		t.Fatal("maintenance unexpectedly succeeded with a canceled request context")
	}
	app.clock.ActingAs(&admin).Get("/admin/maintenance/status").AssertOK().
		AssertJSON(map[string]any{"blocked": true, "ready": false, "outcome": "failed"})
	app.clock.AssertDatabaseHas("security_audit_events", db.Values{
		"actor": admin.Email, "event": "maintenance.failed", "outcome": "failure",
	})
	app.restartRegistry(t)
	writeRegistryRequest(t, app, http.MethodPost, "/v2/team/app/blobs/uploads/", http.StatusServiceUnavailable)
}

func TestConcurrentMaintenanceControlsLeaveOneConsistentDurableState(t *testing.T) {
	app := newHTTPSApplication(t)
	admin := app.clock.Create(factories.User, func(user *models.User) { user.Administrator = true })
	client := app.clock.ActingAs(&admin)
	controls := make(chan int, 2)
	for _, action := range []string{"block", "recover"} {
		action := action
		go func() {
			response := client.PostJSON("/admin/maintenance", map[string]string{"action": action})
			controls <- response.Status
		}()
	}
	for range 2 {
		if status := <-controls; status != http.StatusOK {
			t.Errorf("maintenance control returned %d, want %d", status, http.StatusOK)
		}
	}
	status := client.Get("/admin/maintenance/status").AssertOK()
	var state struct {
		Blocked bool   `json:"blocked"`
		Ready   bool   `json:"ready"`
		Outcome string `json:"outcome"`
	}
	if err := json.Unmarshal([]byte(status.Body), &state); err != nil {
		t.Fatal(err)
	}
	if !state.Ready || state.Blocked && state.Outcome != "blocked" || !state.Blocked && state.Outcome != "recovered" {
		t.Fatalf("concurrent controls left inconsistent state: %+v", state)
	}
	app.clock.AssertDatabaseCount("security_audit_events", 2)
}

func TestRegistryAdmissionsResumeAfterConcurrentMaintenanceRecovery(t *testing.T) {
	app := newHTTPSApplication(t)
	admin := app.clock.Create(factories.User, func(user *models.User) { user.Administrator = true })
	app.clock.ActingAs(&admin).PostJSON("/admin/maintenance", map[string]string{"action": "block"}).
		AssertOK().AssertProp("blocked", true)

	const attempts = 64
	start := make(chan struct{})
	results := make(chan int, attempts)
	var pending sync.WaitGroup
	for range attempts {
		pending.Add(1)
		go func() {
			defer pending.Done()
			<-start
			request, err := http.NewRequest(http.MethodPost, app.origin+"/v2/team/app/blobs/uploads/", nil)
			if err != nil {
				results <- 0
				return
			}
			response, err := app.http.Do(request)
			if err != nil {
				results <- 0
				return
			}
			response.Body.Close()
			results <- response.StatusCode
		}()
	}

	close(start)
	recoveryDone := make(chan struct{})
	go func() {
		app.clock.ActingAs(&admin).PostJSON("/admin/maintenance", map[string]string{"action": "recover"}).
			AssertOK().AssertProp("blocked", false)
		close(recoveryDone)
	}()
	pending.Wait()
	for range attempts {
		if status := <-results; status != http.StatusServiceUnavailable && status != http.StatusUnauthorized {
			t.Errorf("mutation during recovery returned %d", status)
		}
	}
	<-recoveryDone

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
