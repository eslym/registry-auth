package feature_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/schema"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestDockerCanPullAnonymouslyAfterChallengeAndRetry(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("Docker anonymous protocol validation skipped: docker CLI is unavailable")
	}
	if output, err := exec.Command("docker", "info").CombinedOutput(); err != nil {
		t.Skipf("Docker anonymous protocol validation skipped: daemon unavailable: %s", output)
	}

	process := newRegistryProcess(t)
	databasePath := filepath.Join(process.root, "app.sqlite")
	seedPATFixture(t, databasePath, "anonymous-client-pat", "anonymous-client-secret", "anonymous-client-user",
		"repository:public/anonymous-client:pull,push", time.Now().Add(time.Hour))
	database := openRegistryFixture(t, databasePath)
	policy := models.AnonymousRegistryPolicy{
		ID:    1,
		Rules: `[{"expression":"resource_type == \"repository\" && resource_name == \"public/anonymous-client\"","actions":["pull"]}]`,
	}
	if err := model.Create(database.Context(t.Context()), &policy); err != nil {
		t.Fatal(err)
	}
	process.start()
	process.waitHealthy()

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	registryHost := fmt.Sprintf("localhost:%d", mustOriginPort(t, process.origin))
	image := registryHost + "/public/anonymous-client:roundtrip"
	configDir := t.TempDir()
	t.Setenv("DOCKER_CONFIG", configDir)
	runDocker := func(args ...string) []byte {
		t.Helper()
		command := exec.CommandContext(ctx, "docker", args...)
		command.Env = append(os.Environ(), "DOCKER_CONFIG="+configDir)
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("docker %s: %v\n%s", strings.Join(args, " "), err, output)
		}
		return output
	}
	defer func() {
		_ = exec.Command("docker", "image", "rm", image).Run()
		_ = exec.Command("docker", "logout", registryHost).Run()
	}()
	login := exec.CommandContext(ctx, "docker", "login", "--username", "anonymous-client-pat", "--password-stdin", registryHost)
	login.Env = append(os.Environ(), "DOCKER_CONFIG="+configDir)
	login.Stdin = strings.NewReader("anonymous-client-secret")
	if output, err := login.CombinedOutput(); err != nil {
		t.Fatalf("docker login: %v\n%s", err, output)
	}

	var archive bytes.Buffer
	tarWriter := tar.NewWriter(&archive)
	content := []byte("anonymous Docker challenge retry content\n")
	if err := tarWriter.WriteHeader(&tar.Header{Name: "anonymous.txt", Mode: 0644, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tarWriter.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatal(err)
	}
	importImage := exec.CommandContext(ctx, "docker", "import", "-", image)
	importImage.Stdin = &archive
	if output, err := importImage.CombinedOutput(); err != nil {
		t.Fatalf("docker import: %v\n%s", err, output)
	}
	runDocker("push", image)
	runDocker("logout", registryHost)
	runDocker("image", "rm", image)
	runDocker("pull", image)

	saved := runDocker("save", image)
	found := false
	reader := tar.NewReader(bytes.NewReader(saved))
	for {
		_, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		entry, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(entry, content) {
			found = true
		}
		if compressed, err := gzip.NewReader(bytes.NewReader(entry)); err == nil {
			inflated, err := io.ReadAll(compressed)
			compressed.Close()
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(inflated, content) {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("Docker pulled the image without the pushed anonymous fixture content")
	}
	anonymousBearers, err := model.Query[models.RegistryAccessToken]().
		WhereEq("subject", "anonymous").Count(database.Context(t.Context()))
	if err != nil {
		t.Fatal(err)
	}
	if anonymousBearers == 0 {
		t.Fatal("Docker pull did not issue an anonymous registry bearer after the challenge")
	}
	if strings.Contains(process.logs(), "anonymous-client-secret") {
		t.Fatal("operational logs leaked the PAT secret")
	}
}

func TestAdministratorsManageOrderedAnonymousPullRulesAndCatalogSeparately(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	ordinary := client.Create(factories.User)
	const path = "/admin/anonymous-access"

	client.Get(path).AssertRedirect("/login")
	client.ActingAs(&ordinary).Get(path).AssertForbidden()
	client.ActingAs(&ordinary).PutJSON(path, map[string]any{"rules": []any{}, "catalog_enabled": true}).AssertForbidden()

	adminClient := client.ActingAs(&admin)
	adminClient.PutJSON(path, map[string]any{"rules": []any{}}).
		AssertUnprocessable().AssertInvalid("catalog_enabled")
	adminClient.Get(path).AssertOK().AssertInertia("AnonymousPolicy/Edit").
		AssertProp("rules", []any{}).
		AssertProp("catalogEnabled", false)

	rules := []map[string]any{
		{"expression": `resource_name == "private/app"`, "actions": []string{}},
		{"expression": `resource_type == "repository" && glob("public/**", resource_name)`, "actions": []string{"pull"}},
	}
	adminClient.PutJSON(path, map[string]any{"rules": rules, "catalog_enabled": true}).AssertRedirect(path)
	adminClient.Get(path).AssertOK().AssertInertia("AnonymousPolicy/Edit").
		AssertProp("rules.0.expression", `resource_name == "private/app"`).
		AssertProp("rules.1.actions.0", "pull").
		AssertProp("catalogEnabled", true)
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor":   fmt.Sprint(admin.ID),
		"target":  "anonymous",
		"event":   "anonymous_policy.updated",
		"outcome": "success",
	})
	adminClient.Get("/admin/audit").AssertOK().AssertSee("anonymous_policy.updated").AssertSee("anonymous")

	adminClient.PostJSON(path+"/preview", map[string]any{
		"rules": rules, "resource_type": "repository", "resource_name": "public/app", "action": "pull",
	}).AssertOK().AssertJSONPath("allowed", true).AssertJSONPath("actions", []string{"pull"})
	adminClient.PostJSON(path+"/preview", map[string]any{
		"rules": rules, "resource_type": "repository", "resource_name": "private/app", "action": "pull",
	}).AssertOK().AssertJSONPath("allowed", false).AssertJSONPath("actions", []string{})
	adminClient.PostJSON(path+"/preview-catalog", map[string]any{"catalog_enabled": true}).
		AssertOK().AssertJSONPath("allowed", true)
	adminClient.PostJSON(path+"/preview-catalog", map[string]any{"catalog_enabled": false}).
		AssertOK().AssertJSONPath("allowed", false)

	adminClient.PutJSON(path, map[string]any{"rules": rules, "catalog_enabled": false}).AssertRedirect(path)
	adminClient.Get(path).AssertOK().AssertInertia("AnonymousPolicy/Edit").AssertProp("catalogEnabled", false)
	adminClient.PutJSON(path, map[string]any{"rules": rules, "catalog_enabled": true}).AssertRedirect(path)

	adminClient.PutJSON(path, map[string]any{
		"rules":           []map[string]any{{"expression": "true", "actions": []string{"pull", "push"}}},
		"catalog_enabled": false,
	}).AssertUnprocessable().AssertInvalid("rules")
	adminClient.Get(path).AssertOK().AssertInertia("AnonymousPolicy/Edit").AssertProp("catalogEnabled", true)
}

func issuePAT(t *testing.T, app *httpsApplication, id, secret, scope string) (string, *http.Response) {
	t.Helper()
	target := app.origin + "/api/token?service=registry&" + url.Values{"scope": {scope}}.Encode()
	request, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.SetBasicAuth(id, secret)
	response, err := app.http.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var token struct {
		Token string `json:"token"`
	}
	if response.StatusCode == http.StatusOK {
		if err := json.NewDecoder(response.Body).Decode(&token); err != nil {
			t.Fatal(err)
		}
	}
	return token.Token, response
}

func pushOCIManifest(t *testing.T, app *httpsApplication, bearer string) string {
	t.Helper()
	request := func(method, path string, body []byte, contentType string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, app.origin+path, strings.NewReader(string(body)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+bearer)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		if strings.Contains(path, "/manifests/") && method == http.MethodGet {
			req.Header.Set("Accept", "application/vnd.oci.image.manifest.v1+json")
		}
		response, err := app.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return response
	}
	config := []byte(`{"architecture":"amd64","os":"linux"}`)
	configHash := sha256.Sum256(config)
	configDigest := "sha256:" + hex.EncodeToString(configHash[:])
	upload := request(http.MethodPost, "/v2/public/app/blobs/uploads/", nil, "")
	if upload.StatusCode != http.StatusAccepted {
		data, _ := io.ReadAll(upload.Body)
		t.Fatalf("start config upload: status=%d body=%q", upload.StatusCode, data)
	}
	location := upload.Header.Get("Location")
	upload.Body.Close()
	parsed, err := url.Parse(location)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.IsAbs() {
		parsed.Path = strings.TrimPrefix(parsed.Path, "/")
		location = "/" + parsed.Path
		if parsed.RawQuery != "" {
			location += "?" + parsed.RawQuery
		}
	}
	location += separator(location) + "digest=" + url.QueryEscape(configDigest)
	storedConfig := request(http.MethodPut, location, config, "application/octet-stream")
	if storedConfig.StatusCode != http.StatusCreated {
		data, _ := io.ReadAll(storedConfig.Body)
		t.Fatalf("upload OCI config: status=%d body=%q", storedConfig.StatusCode, data)
	}
	storedConfig.Body.Close()
	manifest := []byte(fmt.Sprintf(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json","config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":%q,"size":%d},"layers":[]}`, configDigest, len(config)))
	manifestHash := sha256.Sum256(manifest)
	manifestDigest := "sha256:" + hex.EncodeToString(manifestHash[:])
	response := request(http.MethodPut, "/v2/public/app/manifests/latest", manifest, "application/vnd.oci.image.manifest.v1+json")
	if response.StatusCode != http.StatusCreated {
		data, _ := io.ReadAll(response.Body)
		t.Fatalf("push OCI manifest: status=%d body=%q", response.StatusCode, data)
	}
	response.Body.Close()
	return manifestDigest
}

func separator(value string) string {
	if strings.Contains(value, "?") {
		return "&"
	}
	return "?"
}

func TestAnonymousRegistryClientsReceivePolicyBoundPullAndSeparateCatalogGrants(t *testing.T) {
	app := newHTTPSApplication(t)
	policy := models.AnonymousRegistryPolicy{
		ID:    1,
		Rules: `[{"expression":"resource_type == \"repository\" && glob(\"public/**\", resource_name)","actions":["pull"]}]`,
	}
	if err := model.Create(app.clock.Context(), &policy); err != nil {
		t.Fatal(err)
	}

	request := func(method, path, bearer string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, app.origin+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		if strings.Contains(path, "/manifests/") && method == http.MethodGet {
			req.Header.Set("Accept", "application/vnd.oci.image.manifest.v1+json")
		}
		response, err := app.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return response
	}
	issue := func(scope string) (string, *http.Response) {
		t.Helper()
		target := app.origin + "/api/token?service=registry"
		if scope != "" {
			target += "&" + url.Values{"scope": {scope}}.Encode()
		}
		response, err := app.http.Get(target)
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != http.StatusOK {
			return "", response
		}
		var token struct {
			Token string `json:"token"`
		}
		if err := json.NewDecoder(response.Body).Decode(&token); err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		return token.Token, response
	}

	seedPATFixture(t, app.databasePath, "anonymous-fixture-pat", "anonymous-fixture-secret", "anonymous-fixture-user",
		"repository:public/app:pull,push", time.Now().Add(time.Hour))
	pushToken, pushResponse := issuePAT(t, app, "anonymous-fixture-pat", "anonymous-fixture-secret", "repository:public/app:pull,push")
	if pushResponse.StatusCode != http.StatusOK || pushToken == "" {
		t.Fatalf("could not issue push fixture bearer: status=%d", pushResponse.StatusCode)
	}
	pushResponse.Body.Close()
	manifestDigest := pushOCIManifest(t, app, pushToken)

	challenge := request(http.MethodGet, "/v2/public/app/manifests/"+manifestDigest, "")
	if challenge.StatusCode != http.StatusUnauthorized ||
		!strings.Contains(challenge.Header.Get("WWW-Authenticate"), `scope="repository:public/app:pull"`) {
		t.Fatalf("public pull did not receive the standard pull challenge: %d %q", challenge.StatusCode, challenge.Header.Get("WWW-Authenticate"))
	}
	challenge.Body.Close()
	publicToken, response := issue("repository:public/app:pull")
	if response.StatusCode != http.StatusOK || publicToken == "" {
		data, _ := io.ReadAll(response.Body)
		response.Body.Close()
		t.Fatalf("anonymous pull token was not issued without a PAT: status=%d body=%q", response.StatusCode, data)
	}
	pull := request(http.MethodGet, "/v2/public/app/manifests/"+manifestDigest, publicToken)
	body, readErr := io.ReadAll(pull.Body)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if pull.StatusCode != http.StatusOK || !strings.Contains(pull.Header.Get("Content-Type"), "manifest") ||
		!strings.Contains(string(body), `"schemaVersion":2`) ||
		pull.Header.Get("Docker-Content-Digest") != manifestDigest {
		data, _ := io.ReadAll(pull.Body)
		t.Fatalf("anonymous pull did not return the pushed manifest: status=%d digest=%q body=%q extra=%q", pull.StatusCode, pull.Header.Get("Docker-Content-Digest"), body, data)
	}
	pull.Body.Close()
	for _, mutation := range []struct {
		method string
		path   string
	}{
		{http.MethodPut, "/v2/public/app/manifests/latest"},
		{http.MethodPost, "/v2/public/app/blobs/uploads/"},
		{http.MethodPost, "/v2/public/app/blobs/uploads/?mount=sha256%3A0000000000000000000000000000000000000000000000000000000000000000&from=other"},
		{http.MethodDelete, "/v2/public/app/manifests/sha256%3A0000000000000000000000000000000000000000000000000000000000000000"},
	} {
		denied := request(mutation.method, mutation.path, publicToken)
		if denied.StatusCode != http.StatusUnauthorized {
			t.Errorf("anonymous %s was allowed: %d", mutation.method, denied.StatusCode)
		}
		denied.Body.Close()
	}

	if err := model.Update(app.clock.Context(), &policy, db.Values{"rules": "[]"}); err != nil {
		t.Fatal(err)
	}
	reducedPull := request(http.MethodGet, "/v2/public/app/manifests/missing", publicToken)
	if reducedPull.StatusCode != http.StatusUnauthorized {
		t.Fatalf("existing anonymous bearer retained access after a live policy reduction: %d", reducedPull.StatusCode)
	}
	reducedPull.Body.Close()
	if err := model.Update(app.clock.Context(), &policy, db.Values{"rules": `[{"expression":"resource_type == \"repository\"","actions":["push"]}]`}); err != nil {
		t.Fatal(err)
	}
	maliciousPush := request(http.MethodPut, "/v2/public/app/manifests/latest", publicToken)
	if maliciousPush.StatusCode != http.StatusUnauthorized {
		t.Fatalf("malicious stored anonymous push grant was accepted: %d", maliciousPush.StatusCode)
	}
	maliciousPush.Body.Close()
	if err := model.Update(app.clock.Context(), &policy, db.Values{
		"rules": `[{"expression":"resource_type == \"repository\" && glob(\"public/**\", resource_name)","actions":["pull"]}]`,
	}); err != nil {
		t.Fatal(err)
	}

	privateToken, privateResponse := issue("repository:private/app:pull")
	privateResponse.Body.Close()
	if privateResponse.StatusCode != http.StatusUnauthorized || privateToken != "" {
		t.Fatalf("policy-excluded anonymous pull received a bearer: status=%d", privateResponse.StatusCode)
	}
	catalogToken, catalogResponse := issue("registry:catalog:*")
	catalogResponse.Body.Close()
	if catalogResponse.StatusCode != http.StatusUnauthorized || catalogToken != "" {
		t.Fatalf("pull policy implicitly granted catalog discovery: status=%d", catalogResponse.StatusCode)
	}

	if err := model.Update(app.clock.Context(), &policy, db.Values{"catalog_enabled": true}); err != nil {
		t.Fatal(err)
	}
	catalogChallenge := request(http.MethodGet, "/v2/_catalog", "")
	if catalogChallenge.StatusCode != http.StatusUnauthorized ||
		!strings.Contains(catalogChallenge.Header.Get("WWW-Authenticate"), `scope="registry:catalog:*"`) {
		t.Fatalf("catalog endpoint did not challenge for its separate permission: %d %q", catalogChallenge.StatusCode, catalogChallenge.Header.Get("WWW-Authenticate"))
	}
	catalogChallenge.Body.Close()
	catalogToken, catalogResponse = issue("registry:catalog:*")
	if catalogResponse.StatusCode != http.StatusOK || catalogToken == "" {
		data, _ := io.ReadAll(catalogResponse.Body)
		catalogResponse.Body.Close()
		t.Fatalf("enabled catalog permission did not issue an anonymous token: status=%d body=%q", catalogResponse.StatusCode, data)
	}
	catalogResponse.Body.Close()
	if err := model.Update(app.clock.Context(), &policy, db.Values{"catalog_enabled": false}); err != nil {
		t.Fatal(err)
	}
	reducedCatalog := request(http.MethodGet, "/v2/_catalog", catalogToken)
	if reducedCatalog.StatusCode != http.StatusUnauthorized {
		t.Fatalf("existing catalog bearer retained discovery after a live policy reduction: %d", reducedCatalog.StatusCode)
	}
	reducedCatalog.Body.Close()
	if err := model.Update(app.clock.Context(), &policy, db.Values{"catalog_enabled": true}); err != nil {
		t.Fatal(err)
	}
	catalogResult := request(http.MethodGet, "/v2/_catalog", catalogToken)
	if catalogResult.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(catalogResult.Body)
		t.Fatalf("enabled anonymous catalog request failed: status=%d body=%q", catalogResult.StatusCode, data)
	}
	catalogResult.Body.Close()

	anonymousPushToken, pushResponse := issue("repository:public/app:push")
	pushResponse.Body.Close()
	if pushResponse.StatusCode != http.StatusUnauthorized || anonymousPushToken != "" {
		t.Fatalf("anonymous policy granted a repository mutation: status=%d", pushResponse.StatusCode)
	}
	if err := schema.Drop(app.clock.Context(), "anonymous_registry_policies"); err != nil {
		t.Fatal(err)
	}
	outage := request(http.MethodGet, "/v2/public/app/manifests/missing", publicToken)
	if outage.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous authorization did not fail closed on database failure: %d", outage.StatusCode)
	}
	outage.Body.Close()
}
