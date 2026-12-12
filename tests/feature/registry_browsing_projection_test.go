package feature_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"go.laravel.com/model"
	"go.laravel.com/schema"

	"github.com/eslym/registry-auth/app/models"
	"github.com/eslym/registry-auth/app/services"
)

func TestRegistryPushesProjectDigestTagsAndPlatformRelationships(t *testing.T) {
	p := newHTTPSApplication(t)
	seedPATFixture(t, p.databasePath, "browse-pat", "browse-secret", "browse-user",
		"repository:browse-fixture:pull,push", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	database := openRegistryFixture(t, p.databasePath)
	user, err := model.Query[models.User]().WhereEq("email", "browse-user").First(database.Context(t.Context()))
	if err != nil {
		t.Fatal(err)
	}
	catalogRule := models.UserAuthorizationRule{
		UserID: user.ID, Position: 2, Expression: `resource_type == "registry" && resource_name == "catalog"`,
		Actions: `["*"]`,
	}
	if err := model.Create(database.Context(t.Context()), &catalogRule); err != nil {
		t.Fatal(err)
	}
	token := issueBrowseBearer(t, p, "browse-pat", "browse-secret")
	push := func(method, path, mediaType string, body []byte, want int) *http.Response {
		t.Helper()
		request, err := http.NewRequest(method, p.origin+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Authorization", "Bearer "+token)
		if mediaType != "" {
			request.Header.Set("Content-Type", mediaType)
		}
		response, err := p.http.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != want {
			data, _ := io.ReadAll(response.Body)
			response.Body.Close()
			t.Fatalf("%s %s: status=%d want=%d body=%s", method, path, response.StatusCode, want, data)
		}
		return response
	}
	uploadBlob := func(payload []byte) (string, int64) {
		t.Helper()
		digest := "sha256:" + digestHex(payload)
		response := push(http.MethodPost, "/v2/browse-fixture/blobs/uploads/", "", nil, http.StatusAccepted)
		location := response.Header.Get("Location")
		response.Body.Close()
		parsed, err := url.Parse(location)
		if err != nil {
			t.Fatal(err)
		}
		query := parsed.Query()
		query.Set("digest", digest)
		parsed.RawQuery = query.Encode()
		response = push(http.MethodPut, parsed.RequestURI(), "application/octet-stream", payload, http.StatusCreated)
		response.Body.Close()
		return digest, int64(len(payload))
	}
	child := func(architecture string) (string, int64) {
		t.Helper()
		configBytes, err := json.Marshal(map[string]string{"architecture": architecture, "os": "linux"})
		if err != nil {
			t.Fatal(err)
		}
		configDigest, configSize := uploadBlob(configBytes)
		payload, err := json.Marshal(map[string]any{
			"schemaVersion": 2,
			"mediaType":     "application/vnd.oci.image.manifest.v1+json",
			"config": map[string]any{
				"mediaType": "application/vnd.oci.image.config.v1+json",
				"digest":    configDigest,
				"size":      configSize,
			},
			"layers": []any{},
		})
		if err != nil {
			t.Fatal(err)
		}
		digest := "sha256:" + digestHex(payload)
		response := push(http.MethodPut, "/v2/browse-fixture/manifests/"+digest, "application/vnd.oci.image.manifest.v1+json", payload, http.StatusCreated)
		response.Body.Close()
		return digest, int64(len(payload))
	}
	amd64, amd64Size := child("amd64")
	arm64, arm64Size := child("arm64")
	indexPayload := func(children ...map[string]any) []byte {
		t.Helper()
		payload, err := json.Marshal(map[string]any{
			"schemaVersion": 2,
			"mediaType":     "application/vnd.oci.image.index.v1+json",
			"manifests":     children,
		})
		if err != nil {
			t.Fatal(err)
		}
		return payload
	}
	descriptor := func(digest, architecture string, size int64) map[string]any {
		return map[string]any{
			"mediaType": "application/vnd.oci.image.manifest.v1+json",
			"digest":    digest,
			"size":      size,
			"platform":  map[string]string{"os": "linux", "architecture": architecture},
		}
	}
	firstIndex := indexPayload(descriptor(amd64, "amd64", amd64Size))
	firstDigest := "sha256:" + digestHex(firstIndex)
	response := push(http.MethodPut, "/v2/browse-fixture/manifests/stable", "application/vnd.oci.image.index.v1+json", firstIndex, http.StatusCreated)
	response.Body.Close()
	replacement := indexPayload(descriptor(arm64, "arm64", arm64Size))
	replacementDigest := "sha256:" + digestHex(replacement)
	response = push(http.MethodPut, "/v2/browse-fixture/manifests/stable", "application/vnd.oci.image.index.v1+json", replacement, http.StatusCreated)
	response.Body.Close()
	digestOnly := indexPayload(descriptor(amd64, "amd64", amd64Size), descriptor(arm64, "arm64", arm64Size))
	digestOnlyDigest := "sha256:" + digestHex(digestOnly)
	response = push(http.MethodPut, "/v2/browse-fixture/manifests/"+digestOnlyDigest, "application/vnd.oci.image.index.v1+json", digestOnly, http.StatusCreated)
	response.Body.Close()

	if !eventually(t, 5*time.Second, 20*time.Millisecond, func() bool {
		tag, err := model.Query[models.RegistryTag]().WhereEq("repository", "browse-fixture").WhereEq("tag", "stable").First(database.Context(t.Context()))
		if err != nil || tag.Digest != replacementDigest {
			return false
		}
		count, err := model.Query[models.RegistryManifestReference]().
			WhereEq("repository", "browse-fixture").WhereEq("manifest_digest", digestOnlyDigest).Count(database.Context(t.Context()))
		return err == nil && count == 2
	}) {
		t.Fatal("successful registry pushes were not reflected in the browsing projection")
	}
	firstTag := models.RegistryTag{}
	firstTag, err = model.Query[models.RegistryTag]().WhereEq("repository", "browse-fixture").WhereEq("tag", "stable").First(database.Context(t.Context()))
	if err != nil || firstTag.Digest != replacementDigest || firstTag.Digest == firstDigest {
		t.Fatalf("tag replacement was not reflected: tag=%+v err=%v", firstTag, err)
	}
	manifest, err := model.Query[models.RegistryManifest]().WhereEq("repository", "browse-fixture").WhereEq("digest", digestOnlyDigest).First(database.Context(t.Context()))
	if err != nil || manifest.AuthoredAt != nil || manifest.ObservedAt.IsZero() {
		t.Fatalf("digest-only manifest did not retain observation separately from authored time: manifest=%+v err=%v", manifest, err)
	}
	if err := model.Delete(database.Context(t.Context()), &firstTag); err != nil {
		t.Fatal(err)
	}
	references, err := model.Query[models.RegistryManifestReference]().
		WhereEq("repository", "browse-fixture").WhereEq("manifest_digest", digestOnlyDigest).Get(database.Context(t.Context()))
	if err != nil || len(references) != 2 {
		t.Fatalf("read digest-only relationships before restart: references=%+v err=%v", references, err)
	}
	if err := model.Delete(database.Context(t.Context()), &references[0]); err != nil {
		t.Fatal(err)
	}
	p.restartRegistry(t)
	repairedTag, err := model.Query[models.RegistryTag]().
		WhereEq("repository", "browse-fixture").WhereEq("tag", "stable").First(database.Context(t.Context()))
	if err != nil || repairedTag.Digest != replacementDigest {
		t.Fatalf("startup reconciliation did not restore tag projection: tag=%+v err=%v", repairedTag, err)
	}
	repairedReferences, err := model.Query[models.RegistryManifestReference]().
		WhereEq("repository", "browse-fixture").WhereEq("manifest_digest", digestOnlyDigest).Get(database.Context(t.Context()))
	if err != nil || len(repairedReferences) != 2 {
		t.Fatalf("startup reconciliation did not restore manifest relationships: references=%+v err=%v", repairedReferences, err)
	}
	page := p.clock.ActingAs(&user).Get("/repositories/browse-fixture")
	page.AssertOK().AssertInertia("Repositories/Show").
		AssertProp("repository.name", "browse-fixture").
		AssertProp("tags.0.digest", replacementDigest)
	page.AssertSee("linux/amd64").AssertSee("linux/arm64")
	runRepositoryBrowser(t, p, firstDigest, replacementDigest, digestOnlyDigest)

	if err := schema.Drop(p.clock.Context(), "registry_tags"); err != nil {
		t.Fatal(err)
	}
	response = push(http.MethodPut, "/v2/browse-fixture/manifests/projection-failure", "application/vnd.oci.image.index.v1+json", replacement, http.StatusCreated)
	response.Body.Close()
	response = push(http.MethodGet, "/v2/browse-fixture/manifests/"+replacementDigest, "", nil, http.StatusOK)
	response.Body.Close()
	if err := schema.Create(p.clock.Context(), "registry_tags", func(table *schema.Blueprint) {
		table.ID()
		table.String("repository")
		table.String("tag")
		table.String("digest")
		table.Timestamp("observed_at")
		table.Timestamp("deleted_at").Nullable()
		table.Timestamps()
		table.Unique("repository", "tag")
		table.Index("repository", "deleted_at")
	}); err != nil {
		t.Fatal(err)
	}
	p.restartRegistry(t)
	recoveredTag, err := model.Query[models.RegistryTag]().
		WhereEq("repository", "browse-fixture").WhereEq("tag", "projection-failure").First(database.Context(t.Context()))
	if err != nil || recoveredTag.Digest != replacementDigest {
		t.Fatalf("startup reconciliation did not repair a failed callback projection: tag=%+v err=%v", recoveredTag, err)
	}
}

func TestRegistryRestartOnlyRestoresDeletedProjectionFromNewerObservations(t *testing.T) {
	p := newHTTPSApplication(t)
	deletedAt := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	p.clock.TravelTo(deletedAt.Add(-time.Minute))
	seedPATFixture(t, p.databasePath, "projection-manager", "projection-secret", "projection@example.test",
		"repository:public/app:pull,push,delete", deletedAt.Add(time.Hour))
	token := issueManagementBearer(t, p, "projection-manager", "projection-secret")
	digest := pushOCIManifest(t, p, token)

	projection := func() (models.RegistryTag, models.RegistryManifest) {
		t.Helper()
		tag, err := model.Query[models.RegistryTag]().
			WhereEq("repository", "public/app").WhereEq("tag", "latest").First(p.clock.Context())
		if err != nil {
			t.Fatal(err)
		}
		manifest, err := model.Query[models.RegistryManifest]().
			WhereEq("repository", "public/app").WhereEq("digest", digest).First(p.clock.Context())
		if err != nil {
			t.Fatal(err)
		}
		return tag, manifest
	}

	// Leave the content in storage so every startup observes the same assignment.
	tag, manifest := projection()
	tag.DeletedAt, tag.ObservedAt = &deletedAt, deletedAt
	manifest.DeletedAt, manifest.ObservedAt = &deletedAt, deletedAt
	if err := model.Save(p.clock.Context(), &tag); err != nil {
		t.Fatal(err)
	}
	if err := model.Save(p.clock.Context(), &manifest); err != nil {
		t.Fatal(err)
	}

	for _, at := range []time.Time{deletedAt.Add(-time.Second), deletedAt, deletedAt.Add(time.Second)} {
		p.clock.TravelTo(at)
		p.restartRegistry(t)
		if status := services.From(p.clock.Context()).Registry.ReconciliationStatus(); status != "ok" {
			t.Fatalf("reconciliation at %v: %s", at, status)
		}
		tag, manifest := projection()
		if at.After(deletedAt) {
			if tag.DeletedAt != nil || manifest.DeletedAt != nil || tag.Digest != digest ||
				!tag.ObservedAt.Equal(at) || !manifest.ObservedAt.Equal(at) {
				t.Fatalf("newer observation did not restore content: tag=%+v manifest=%+v", tag, manifest)
			}
		} else if tag.DeletedAt == nil || manifest.DeletedAt == nil ||
			!tag.ObservedAt.Equal(deletedAt) || !manifest.ObservedAt.Equal(deletedAt) {
			t.Fatalf("observation at %v changed deletion: tag=%+v manifest=%+v", at, tag, manifest)
		}
	}
}

func TestRegistryRestartRepairsProjectionAfterSQLFailure(t *testing.T) {
	p := newHTTPSApplication(t)
	seedPATFixture(t, p.databasePath, "reconcile-pat", "reconcile-secret", "reconcile-user",
		"repository:public/app:pull,push", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	database := openRegistryFixture(t, p.databasePath)
	user, err := model.Query[models.User]().WhereEq("email", "reconcile-user").First(database.Context(t.Context()))
	if err != nil {
		t.Fatal(err)
	}
	rule := models.UserAuthorizationRule{UserID: user.ID, Position: 10, Expression: "true", Actions: `["pull","push"]`}
	if err := model.Create(database.Context(t.Context()), &rule); err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(http.MethodGet,
		p.origin+"/api/token?service=registry&scope=repository:public/app:pull,push", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.SetBasicAuth("reconcile-pat", "reconcile-secret")
	response, err := p.http.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var issued struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(response.Body).Decode(&issued); err != nil {
		response.Body.Close()
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || issued.Token == "" {
		t.Fatalf("issue registry bearer: status=%d token present=%t", response.StatusCode, issued.Token != "")
	}
	if err := schema.Drop(p.clock.Context(), "registry_tags"); err != nil {
		t.Fatal(err)
	}
	pushOCIManifest(t, p, issued.Token)
	if status := services.From(p.clock.Context()).Registry.ReconciliationStatus(); status != "failed" {
		t.Fatalf("SQL callback failure status was %q, want failed", status)
	}
	if err := schema.Create(p.clock.Context(), "registry_tags", func(table *schema.Blueprint) {
		table.ID()
		table.String("repository")
		table.String("tag")
		table.String("digest")
		table.Timestamp("observed_at")
		table.Timestamp("deleted_at").Nullable()
		table.Timestamps()
		table.Unique("repository", "tag")
		table.Index("repository", "deleted_at")
	}); err != nil {
		t.Fatal(err)
	}
	p.restartRegistry(t)
	if status := services.From(p.clock.Context()).Registry.ReconciliationStatus(); status != "ok" {
		t.Fatalf("recovered reconciliation status was %q, want ok", status)
	}
	tag, err := model.Query[models.RegistryTag]().
		WhereEq("repository", "public/app").WhereEq("tag", "latest").First(database.Context(t.Context()))
	if err != nil || tag.Digest == "" {
		t.Fatalf("restart did not reconcile the stored manifest tag: tag=%+v err=%v", tag, err)
	}
}

func runRepositoryBrowser(t *testing.T, p *httpsApplication, oldDigest, replacementDigest, digestOnly string) {
	t.Helper()
	invitation := p.clock.Command("admin:bootstrap --email=repository-browser@example.test").
		AssertSuccessful().Stdout
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, "bun", "tests/browser/repositories.ts")
	command.Dir = "../.."
	command.Env = append(os.Environ(),
		"TEST_ORIGIN="+p.origin,
		"TEST_INVITATION="+strings.TrimSpace(invitation),
		"TEST_OLD_DIGEST="+oldDigest,
		"TEST_REPLACEMENT_DIGEST="+replacementDigest,
		"TEST_DIGEST_ONLY="+digestOnly,
	)
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(stdout)
	if !scanner.Scan() || scanner.Text() != "ACCOUNT_READY" {
		_ = command.Process.Kill()
		t.Fatalf("browser account enrollment: %v\n%s", scanner.Err(), stderr.String())
	}

	database := openRegistryFixture(t, p.databasePath)
	user, err := model.Query[models.User]().WhereEq("email", "repository-browser@example.test").
		First(database.Context(t.Context()))
	if err != nil {
		t.Fatal(err)
	}
	for position, rule := range []models.UserAuthorizationRule{
		{UserID: user.ID, Position: 0, Expression: `resource_type == "registry" && resource_name == "catalog"`, Actions: `["*"]`},
		{UserID: user.ID, Position: 1, Expression: `resource_type == "repository" && resource_name == "browse-fixture"`, Actions: `["pull"]`},
	} {
		rule.Position = position
		if err := model.Create(database.Context(t.Context()), &rule); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := io.WriteString(stdin, "continue\n"); err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	for scanner.Scan() {
		output.WriteString(scanner.Text() + "\n")
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if err := command.Wait(); err != nil {
		t.Fatalf("repository browser journey: %v\n%s%s", err, output.String(), stderr.String())
	}
	t.Log(output.String())
}

func issueBrowseBearer(t *testing.T, p *httpsApplication, id, secret string) string {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, p.origin+"/api/token?service=registry&scope=repository:browse-fixture:pull,push", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.SetBasicAuth(id, secret)
	response, err := p.http.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("issue registry bearer: status=%d body=%s", response.StatusCode, body)
	}
	var token struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(response.Body).Decode(&token); err != nil {
		t.Fatal(err)
	}
	if token.Token == "" {
		t.Fatal("token endpoint returned no bearer")
	}
	return token.Token
}

func digestHex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
