package feature_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig"
	_ "github.com/caddyserver/caddy/v2/modules/standard"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/model"
	"go.laravel.com/schema"

	"github.com/eslym/registry-auth/app/models"
	"github.com/eslym/registry-auth/app/opaqueauth"
	"github.com/eslym/registry-auth/app/registry"
	"github.com/eslym/registry-auth/bootstrap"
	"github.com/eslym/registry-auth/database/migrations"
)

func configureCaddyFixture(t *testing.T, origin string) (caddyRoot, databasePath string) {
	t.Helper()
	caddyRoot = t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(caddyRoot, "config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(caddyRoot, "data"))
	// Caddy initializes this exported path before test environment overrides.
	autosavePath := caddy.ConfigAutosavePath
	caddy.ConfigAutosavePath = filepath.Join(caddy.AppConfigDir(), "autosave.json")
	t.Cleanup(func() { caddy.ConfigAutosavePath = autosavePath })
	t.Setenv("APP_ENV", "testing")
	t.Setenv("APP_KEY", "base64:MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE=")
	opaqueKey, err := opaqueauth.CreateSetup()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("AUTH_OPAQUE_SERVER_SETUP", opaqueKey)
	databasePath = t.TempDir() + "/app.sqlite"
	t.Setenv("DATABASE_URL", "sqlite:"+databasePath)
	t.Setenv("SESSION_DRIVER", "memory")
	t.Setenv("CACHE_STORE", "memory")
	t.Setenv("QUEUE_CONNECTION", "sync")

	bootstrap.ConfigureCaddy()
	migrateRegistryFixture(t, databasePath)

	t.Setenv("REGISTRY_STORAGE_PATH", t.TempDir())
	t.Setenv("REGISTRY_HTTP_SECRET", "test-secret-at-least-32-bytes-long")
	t.Setenv("APP_PUBLIC_ORIGIN", origin)
	return caddyRoot, databasePath
}

func TestEmbeddedRegistryIsServedByCaddyOverHTTPS(t *testing.T) {
	port := freePort(t)
	caddyRoot, databasePath := configureCaddyFixture(t, fmt.Sprintf("https://localhost:%d", port))
	seedPATFixture(t, databasePath, "fixture-pat", "fixture-secret", "fixture-user", "repository:fixture:pull", time.Now().Add(time.Hour))
	seedPATFixture(t, databasePath, "docker-pat", "docker-secret", "docker-user", "repository:docker-fixture:pull,push", time.Now().Add(time.Hour))
	seedPATFixture(t, databasePath, "admin-pat", "admin-secret", "admin-user", "repository:admin-fixture:pull", time.Now().Add(time.Hour))
	caddyfile := fmt.Sprintf(`{
	admin 127.0.0.1:0
	persist_config off
	skip_install_trust
	auto_https disable_redirects
	storage file_system {
		root %q
	}
}

localhost:%d {
	tls internal
	laravel
}`, filepath.Join(caddyRoot, "data", "caddy"), port)
	adapter := caddyconfig.GetAdapter("caddyfile")
	if adapter == nil {
		t.Fatal("Caddyfile adapter is not registered")
	}
	config, _, err := adapter.Adapt([]byte(caddyfile), nil)
	if err != nil {
		t.Fatal(err)
	}

	if err := caddy.Load(config, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = caddy.Stop()
	})

	client := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true, ServerName: "localhost"},
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, fmt.Sprintf("127.0.0.1:%d", port))
			},
		},
	}
	var response *http.Response
	var requestErr error
	if !eventually(t, 10*time.Second, 100*time.Millisecond, func() bool {
		response, requestErr = client.Get(fmt.Sprintf("https://localhost:%d/v2/", port))
		return requestErr == nil
	}) {
		t.Fatalf("Caddy did not serve the embedded registry over HTTPS: %v", requestErr)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusUnauthorized {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("unexpected status: got %d, want %d, location %q, headers %v, body %q", response.StatusCode, http.StatusUnauthorized, response.Header.Get("Location"), response.Header, body)
	}
	if got := response.Header.Get("Docker-Distribution-Api-Version"); got != "registry/2.0" {
		t.Fatalf("unexpected registry API header: got %q", got)
	}
	if got := response.Header.Get("Set-Cookie"); got != "" {
		t.Fatalf("registry response unexpectedly set a browser cookie: %q", got)
	}
	if got := response.Header.Get("WWW-Authenticate"); !strings.HasPrefix(got, `Bearer realm="https://`) || !strings.HasSuffix(got, `/api/token",service="registry"`) {
		t.Fatalf("unexpected registry challenge: %q", got)
	}
	response.Body.Close()

	tokenRequest, err := http.NewRequest(http.MethodGet, fmt.Sprintf("https://localhost:%d/api/token?service=registry&scope=repository:fixture:pull&offline_token=true", port), nil)
	if err != nil {
		t.Fatal(err)
	}
	tokenRequest.SetBasicAuth("fixture-pat", "fixture-secret")
	response, err = client.Do(tokenRequest)
	if err != nil {
		t.Fatal(err)
	}
	var tokenResponse struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		Refresh     string `json:"refresh_token"`
	}
	if err := json.NewDecoder(response.Body).Decode(&tokenResponse); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || tokenResponse.Token == "" || tokenResponse.Token != tokenResponse.AccessToken || tokenResponse.ExpiresIn <= 0 || tokenResponse.Refresh != "" {
		t.Fatalf("unexpected token response: status=%d response=%+v", response.StatusCode, tokenResponse)
	}
	if len(tokenResponse.Token) != 43 {
		t.Fatalf("registry access token is not a 256-bit opaque bearer: length=%d", len(tokenResponse.Token))
	}

	fixtureDB := openRegistryFixture(t, databasePath)
	requestToken := func(target, authorization string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		if authorization != "" {
			req.Header.Set("Authorization", authorization)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	resourceURL := fmt.Sprintf("https://localhost:%d/v2/fixture/manifests/latest", port)
	fixtureUser, err := model.Query[models.User]().WhereEq("email", "fixture-user").First(fixtureDB.Context(t.Context()))
	if err != nil {
		t.Fatal(err)
	}
	fixturePolicy := db.Table("user_authorization_rules").WhereEq("user_id", fixtureUser.ID).WhereEq("position", 0)
	if _, err := fixturePolicy.Update(fixtureDB.Context(t.Context()), db.Values{
		"expression": `resource_type == "repository" && glob("fi*ure", resource_name)`,
	}); err != nil {
		t.Fatal(err)
	}
	globTokenRequest, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("https://localhost:%d/api/token?service=registry&scope=repository:fixture:pull", port), nil)
	globTokenRequest.SetBasicAuth("fixture-pat", "fixture-secret")
	response, err = client.Do(globTokenRequest)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		t.Fatalf("repository glob did not authorize token issuance: status=%d body=%q", response.StatusCode, body)
	}
	response.Body.Close()
	adminUser, err := model.Query[models.User]().WhereEq("email", "admin-user").First(fixtureDB.Context(t.Context()))
	if err != nil {
		t.Fatal(err)
	}
	fixtureUpdate(t, fixtureDB, "users", "email", adminUser.Email, db.Values{"administrator": true})
	adminTokenRequest, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("https://localhost:%d/api/token?service=registry&scope=repository:admin-fixture:pull", port), nil)
	adminTokenRequest.SetBasicAuth("admin-pat", "admin-secret")
	response, err = client.Do(adminTokenRequest)
	if err != nil {
		t.Fatal(err)
	}
	var adminBearer struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(response.Body).Decode(&adminBearer); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || adminBearer.Token == "" {
		t.Fatalf("administrator's explicit user rule should issue a bounded bearer: status=%d", response.StatusCode)
	}
	adminRule := db.Table("user_authorization_rules").WhereEq("user_id", adminUser.ID).WhereEq("position", 0)
	if _, err := adminRule.Update(fixtureDB.Context(t.Context()), db.Values{"actions": "[]"}); err != nil {
		t.Fatal(err)
	}
	response = requestToken(fmt.Sprintf("https://localhost:%d/v2/admin-fixture/manifests/latest", port), "Bearer "+adminBearer.Token)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("administrator status bypassed a live content-policy denial: status=%d", response.StatusCode)
	}
	response.Body.Close()
	response = requestToken(resourceURL, "Bearer "+tokenResponse.Token)
	if response.StatusCode == http.StatusUnauthorized {
		t.Fatal("granted pull scope was not accepted")
	}
	response.Body.Close()
	group := models.Group{Name: "release"}
	if err := model.Create(fixtureDB.Context(t.Context()), &group); err != nil {
		t.Fatal(err)
	}
	membership := models.GroupMembership{UserID: fixtureUser.ID, GroupID: group.ID, Position: 0}
	if err := model.Create(fixtureDB.Context(t.Context()), &membership); err != nil {
		t.Fatal(err)
	}
	groupRule := models.GroupAuthorizationRule{
		GroupID: group.ID, Position: 0, Expression: `principal_groups[0] == "release" && resource_name == "fixture"`,
		Actions: `["pull"]`,
	}
	if err := model.Create(fixtureDB.Context(t.Context()), &groupRule); err != nil {
		t.Fatal(err)
	}
	if _, err := fixturePolicy.Update(fixtureDB.Context(t.Context()), db.Values{"expression": `resource_name == "elsewhere"`}); err != nil {
		t.Fatal(err)
	}
	policyRules, policyGroups, policyNames, policyErr := registry.AccountAuthorizationPolicy(fixtureDB.Context(t.Context()), fixtureUser.ID)
	if policyErr != nil {
		t.Fatal(policyErr)
	}
	policyResult, policyErr := registry.EvaluateAccount(policyRules, policyGroups, registry.AuthorizationContext{
		Principal:  registry.Principal{ID: fmt.Sprint(fixtureUser.ID), Groups: policyNames},
		Resource:   registry.Resource{Type: "repository", Name: "fixture"},
		Credential: registry.Credential{Kind: "pat"},
	})
	if policyErr != nil || !policyResult.Matched {
		t.Fatalf("group policy did not authorize fixture: rules=%+v groups=%+v names=%v result=%+v err=%v", policyRules, policyGroups, policyNames, policyResult, policyErr)
	}
	response = requestToken(resourceURL, "Bearer "+tokenResponse.Token)
	if response.StatusCode == http.StatusUnauthorized {
		t.Fatalf("existing bearer did not use the current ordered group policy: %s", response.Header.Get("WWW-Authenticate"))
	}
	response.Body.Close()
	blockedGroup := models.Group{Name: "blocked"}
	if err := model.Create(fixtureDB.Context(t.Context()), &blockedGroup); err != nil {
		t.Fatal(err)
	}
	membership.Position = 1
	if err := model.Save(fixtureDB.Context(t.Context()), &membership); err != nil {
		t.Fatal(err)
	}
	blockedMembership := models.GroupMembership{UserID: fixtureUser.ID, GroupID: blockedGroup.ID, Position: 0}
	if err := model.Create(fixtureDB.Context(t.Context()), &blockedMembership); err != nil {
		t.Fatal(err)
	}
	blockedRule := models.GroupAuthorizationRule{
		GroupID: blockedGroup.ID, Position: 0, Expression: `resource_name == "fixture"`, Actions: `[]`,
	}
	if err := model.Create(fixtureDB.Context(t.Context()), &blockedRule); err != nil {
		t.Fatal(err)
	}
	response = requestToken(resourceURL, "Bearer "+tokenResponse.Token)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("first matching empty group grant did not deny live registry access: status=%d", response.StatusCode)
	}
	response.Body.Close()
	// Keep each persisted ordering update visible: their order is the live-policy assertion.
	if _, err := db.Table("group_memberships").WhereEq("user_id", fixtureUser.ID).
		WhereEq("group_id", group.ID).Update(fixtureDB.Context(t.Context()), db.Values{"position": 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Table("group_memberships").WhereEq("user_id", fixtureUser.ID).
		WhereEq("group_id", blockedGroup.ID).Update(fixtureDB.Context(t.Context()), db.Values{"position": 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Table("group_memberships").WhereEq("user_id", fixtureUser.ID).
		WhereEq("group_id", group.ID).Update(fixtureDB.Context(t.Context()), db.Values{"position": 0}); err != nil {
		t.Fatal(err)
	}
	response = requestToken(resourceURL, "Bearer "+tokenResponse.Token)
	if response.StatusCode == http.StatusUnauthorized {
		t.Fatalf("reordering the granting group first did not restore live registry access: %s", response.Header.Get("WWW-Authenticate"))
	}
	response.Body.Close()
	if err := model.Update(fixtureDB.Context(t.Context()), &groupRule, db.Values{"actions": "[]"}); err != nil {
		t.Fatal(err)
	}
	response = requestToken(resourceURL, "Bearer "+tokenResponse.Token)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("live group-rule reduction did not revoke existing bearer authority: status=%d", response.StatusCode)
	}
	response.Body.Close()
	groupRule.Actions = `["pull"]`
	if err := model.Save(fixtureDB.Context(t.Context()), &groupRule); err != nil {
		t.Fatal(err)
	}
	if err := model.Delete(fixtureDB.Context(t.Context()), &membership); err != nil {
		t.Fatal(err)
	}
	response = requestToken(resourceURL, "Bearer "+tokenResponse.Token)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("membership removal did not revoke existing bearer authority: status=%d", response.StatusCode)
	}
	response.Body.Close()
	policyUpdate := db.Table("user_authorization_rules").WhereEq("user_id", fixtureUser.ID).WhereEq("position", 0)
	if _, err := policyUpdate.Update(fixtureDB.Context(t.Context()), db.Values{"actions": "[]"}); err != nil {
		t.Fatal(err)
	}
	response = requestToken(resourceURL, "Bearer "+tokenResponse.Token)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("live user policy reduction did not revoke existing bearer authority: status=%d", response.StatusCode)
	}
	response.Body.Close()
	deniedIssue, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("https://localhost:%d/api/token?service=registry&scope=repository:fixture:pull", port), nil)
	deniedIssue.SetBasicAuth("fixture-pat", "fixture-secret")
	response, err = client.Do(deniedIssue)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("token issuance exceeded current user policy: status=%d", response.StatusCode)
	}
	if _, err := policyUpdate.Update(fixtureDB.Context(t.Context()), db.Values{
		"expression": `resource_type == "repository" && glob("fi*ure", resource_name)`,
		"actions":    `["pull"]`,
	}); err != nil {
		t.Fatal(err)
	}
	// A permission added after issuance can be used by a newly issued bearer,
	// but must not expand the ceiling of the existing pull-only bearer.
	if _, err := policyUpdate.Update(fixtureDB.Context(t.Context()), db.Values{"actions": `["pull","push"]`}); err != nil {
		t.Fatal(err)
	}
	oldPushRequest, _ := http.NewRequest(http.MethodPut, resourceURL, strings.NewReader("manifest"))
	oldPushRequest.Header.Set("Authorization", "Bearer "+tokenResponse.Token)
	response, err = client.Do(oldPushRequest)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized || !strings.Contains(response.Header.Get("WWW-Authenticate"), `error="insufficient_scope"`) {
		t.Fatalf("existing bearer gained newly added push authority: status=%d header=%q", response.StatusCode, response.Header.Get("WWW-Authenticate"))
	}
	fixtureUpdate(t, fixtureDB, "registry_personal_access_tokens", "id", "fixture-pat", db.Values{"scope_ceiling": "repository:fixture:pull,push"})
	pushTokenRequest, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("https://localhost:%d/api/token?service=registry&scope=repository:fixture:push", port), nil)
	pushTokenRequest.SetBasicAuth("fixture-pat", "fixture-secret")
	response, err = client.Do(pushTokenRequest)
	if err != nil {
		t.Fatal(err)
	}
	var expandedBearer struct {
		Token string `json:"token"`
		Scope string `json:"scope"`
	}
	if err := json.NewDecoder(response.Body).Decode(&expandedBearer); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || expandedBearer.Token == "" || expandedBearer.Scope != "repository:fixture:push" {
		t.Fatalf("new bearer could not obtain newly granted push authority: status=%d scope=%q", response.StatusCode, expandedBearer.Scope)
	}
	response = requestToken(fmt.Sprintf("https://localhost:%d/v2/other/manifests/latest", port), "Bearer "+tokenResponse.Token)
	if response.StatusCode != http.StatusUnauthorized || !strings.Contains(response.Header.Get("WWW-Authenticate"), `error="insufficient_scope"`) {
		t.Fatalf("resource outside issued scope was not rejected with a client challenge: status=%d header=%q", response.StatusCode, response.Header.Get("WWW-Authenticate"))
	}
	response.Body.Close()
	pushRequest, _ := http.NewRequest(http.MethodPut, resourceURL, strings.NewReader("manifest"))
	pushRequest.Header.Set("Authorization", "Bearer "+tokenResponse.Token)
	response, err = client.Do(pushRequest)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("pull-only bearer authorized a push action: status=%d", response.StatusCode)
	}
	response.Body.Close()
	fixtureUpdate(t, fixtureDB, "registry_personal_access_tokens", "id", "fixture-pat", db.Values{"scope_ceiling": "repository:fixture:push"})
	response = requestToken(resourceURL, "Bearer "+tokenResponse.Token)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("existing bearer retained a scope removed from its PAT: status=%d", response.StatusCode)
	}
	response.Body.Close()
	fixtureUpdate(t, fixtureDB, "registry_personal_access_tokens", "id", "fixture-pat", db.Values{"scope_ceiling": "repository:fixture:pull"})
	fixtureUpdate(t, fixtureDB, "registry_personal_access_tokens", "id", "fixture-pat", db.Values{
		"mode": "restricted", "restriction_rules": `[{"expression":"false","actions":[]}]`,
	})
	response = requestToken(resourceURL, "Bearer "+tokenResponse.Token)
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("existing bearer retained authority after PAT restriction reduction: status=%d", response.StatusCode)
	}
	fixtureUpdate(t, fixtureDB, "registry_personal_access_tokens", "id", "fixture-pat", db.Values{
		"mode": "inherit", "restriction_rules": "[]",
	})
	fixtureUpdate(t, fixtureDB, "registry_personal_access_tokens", "id", "fixture-pat", db.Values{"scope_ceiling": "repository:fixture:pull"})
	response = requestToken(resourceURL, "Bearer malformed token")
	if response.StatusCode != http.StatusUnauthorized || !strings.Contains(response.Header.Get("WWW-Authenticate"), `error="invalid_token"`) {
		t.Fatalf("malformed bearer was not rejected: status=%d header=%q", response.StatusCode, response.Header.Get("WWW-Authenticate"))
	}
	response.Body.Close()

	badService, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("https://localhost:%d/api/token?service=other&scope=repository:fixture:pull", port), nil)
	badService.SetBasicAuth("fixture-pat", "fixture-secret")
	response, err = client.Do(badService)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("token service mismatch was accepted: status=%d", response.StatusCode)
	}
	badScope, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("https://localhost:%d/api/token?service=registry&scope=repository:fixture:push", port), nil)
	badScope.SetBasicAuth("fixture-pat", "fixture-secret")
	response, err = client.Do(badScope)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusUnauthorized || !strings.Contains(response.Header.Get("WWW-Authenticate"), `error="insufficient_scope"`) {
		t.Fatalf("scope beyond PAT ceiling was not rejected: status=%d header=%q", response.StatusCode, response.Header.Get("WWW-Authenticate"))
	}
	response.Body.Close()
	malformedScope, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("https://localhost:%d/api/token?service=registry&scope=not-a-scope", port), nil)
	malformedScope.SetBasicAuth("fixture-pat", "fixture-secret")
	response, err = client.Do(malformedScope)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("malformed requested scope was accepted: status=%d", response.StatusCode)
	}
	partialScope, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("https://localhost:%d/api/token?service=registry&scope=repository:fixture:pull,push", port), nil)
	partialScope.SetBasicAuth("fixture-pat", "fixture-secret")
	response, err = client.Do(partialScope)
	if err != nil {
		t.Fatal(err)
	}
	var partialResponse tokenResponseFixture
	if err := json.NewDecoder(response.Body).Decode(&partialResponse); err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK || partialResponse.Scope != "repository:fixture:pull" {
		t.Fatalf("token response exceeded or failed to report the PAT grant ceiling: status=%d scope=%q", response.StatusCode, partialResponse.Scope)
	}
	refreshRequest, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("https://localhost:%d/api/token?grant_type=refresh_token&refresh_token=anything", port), nil)
	response, err = client.Do(refreshRequest)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("refresh grant was accepted: status=%d", response.StatusCode)
	}
	refreshGet, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("https://localhost:%d/api/token?service=registry&grant_type=refresh_token", port), nil)
	refreshGet.SetBasicAuth("fixture-pat", "fixture-secret")
	response, err = client.Do(refreshGet)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("GET refresh grant was accepted: status=%d", response.StatusCode)
	}
	wrongPAT, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("https://localhost:%d/api/token?service=registry&scope=repository:fixture:pull", port), nil)
	wrongPAT.SetBasicAuth("fixture-pat", "wrong-secret")
	response, err = client.Do(wrongPAT)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid PAT credential was accepted: status=%d", response.StatusCode)
	}

	request, err := http.NewRequest(http.MethodGet, fmt.Sprintf("https://localhost:%d/v2/", port), nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+tokenResponse.Token)
	response, err = client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		t.Fatalf("opaque fixture bearer was not authorized through HTTPS: status=%d body=%q", response.StatusCode, body)
	}
	response.Body.Close()
	fixtureUpdate(t, fixtureDB, "users", "email", "fixture-user", db.Values{"disabled": true})
	response = requestToken(resourceURL, "Bearer "+tokenResponse.Token)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("disabled account retained an issued registry bearer: status=%d", response.StatusCode)
	}
	response.Body.Close()
	fixtureUpdate(t, fixtureDB, "users", "email", "fixture-user", db.Values{"disabled": false})

	request, err = http.NewRequest(http.MethodPost, fmt.Sprintf("https://localhost:%d/v2/", port), nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err = client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("registry POST did not require registry authorization: got %d", response.StatusCode)
	}
	if got := response.Header.Get("Set-Cookie"); got != "" {
		t.Fatalf("registry request unexpectedly set a browser cookie: %q", got)
	}
	response.Body.Close()

	t.Run("resumable streaming survives reload", func(t *testing.T) {
		origin := fmt.Sprintf("https://localhost:%d", port)
		req, _ := http.NewRequest(http.MethodGet, origin+"/api/token?service=registry&scope=repository:docker-fixture:pull,push", nil)
		req.SetBasicAuth("docker-pat", "docker-secret")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var issued struct {
			Token string `json:"token"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&issued); err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		do := func(method, target string, body io.Reader, want int) *http.Response {
			t.Helper()
			req, err := http.NewRequest(method, target, body)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+issued.Token)
			req.Header.Set("Content-Type", "application/octet-stream")
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != want {
				data, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				t.Fatalf("%s %s: got %d want %d location=%q body=%s", method, target, resp.StatusCode, want, resp.Header.Get("Location"), data)
			}
			return resp
		}
		location := func(resp *http.Response) string {
			t.Helper()
			defer resp.Body.Close()
			target := resp.Header.Get("Location")
			if !strings.HasPrefix(target, origin+"/v2/") {
				t.Fatalf("incorrect external upload URL: %q", target)
			}
			return target
		}
		upload := location(do("POST", origin+"/v2/docker-fixture/blobs/uploads/", nil, http.StatusAccepted))
		const resumeAt = 1 << 20
		const patchSize = 8 << 20
		data := bytes.Repeat([]byte("registry"), (resumeAt+patchSize)/len("registry"))
		reader, writer := io.Pipe()
		defer writer.Close()
		request, _ := http.NewRequest("PATCH", upload, reader)
		request.Header.Set("Authorization", "Bearer "+issued.Token)
		request.Header.Set("Content-Type", "application/octet-stream")
		type result struct {
			response *http.Response
			err      error
		}
		completed := make(chan result, 1)
		go func() { response, err := client.Do(request); completed <- result{response, err} }()
		if _, err := writer.Write(data[:65536]); err != nil {
			t.Fatal(err)
		}
		// Reload while the chunked transfer is still open, not only between requests.
		if err := caddy.Load(config, true); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write(data[65536:resumeAt]); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		transferred := <-completed
		if transferred.err != nil {
			t.Fatal(transferred.err)
		}
		if transferred.response.StatusCode != http.StatusAccepted {
			t.Fatalf("in-flight upload failed across reload: %d", transferred.response.StatusCode)
		}
		upload = location(transferred.response)
		status := do("GET", upload, nil, http.StatusNoContent)
		if status.Header.Get("Range") != fmt.Sprintf("0-%d", resumeAt-1) {
			t.Fatalf("incorrect resume range: %q", status.Header.Get("Range"))
		}
		upload = location(status)
		upload = location(do("PATCH", upload, bytes.NewReader(data[resumeAt:]), http.StatusAccepted))
		digest := fmt.Sprintf("sha256:%x", sha256.Sum256(data))
		target, _ := url.Parse(upload)
		query := target.Query()
		query.Set("digest", digest)
		target.RawQuery = query.Encode()
		blob := location(do("PUT", target.String(), nil, http.StatusCreated))
		resp = do("GET", blob, nil, http.StatusOK)
		first := make([]byte, 64*1024)
		n, err := io.ReadFull(resp.Body, first)
		if err != nil {
			resp.Body.Close()
			t.Fatal(err)
		}
		if err := caddy.Load(config, true); err != nil {
			resp.Body.Close()
			t.Fatalf("reload during large registry read: %v", err)
		}
		rest, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		got := append(first[:n], rest...)
		if err != nil || !bytes.Equal(got, data) {
			t.Fatalf("content roundtrip across reload mismatch: bytes=%d err=%v", len(got), err)
		}
	})

	t.Run("rejected reload preserves current owner", func(t *testing.T) {
		secret := os.Getenv("REGISTRY_HTTP_SECRET")
		t.Setenv("REGISTRY_HTTP_SECRET", "changed-secret-at-least-thirty-two-bytes")
		if err := caddy.Load(config, true); err == nil {
			t.Fatal("reload accepted competing registry configuration")
		}
		t.Setenv("REGISTRY_HTTP_SECRET", secret)
		response := requestToken(resourceURL, "Bearer "+tokenResponse.Token)
		defer response.Body.Close()
		if response.StatusCode == http.StatusUnauthorized || response.StatusCode >= 500 {
			t.Fatalf("rejected reload disrupted the active owner: %d", response.StatusCode)
		}
	})

	t.Run("registry client round trip", func(t *testing.T) {
		client := registryClient(t)
		if client == "container" {
			t.Skip("Apple Container needs a trusted HTTPS certificate; covered by the loopback client tests")
		}
		client.roundTrip(t, fmt.Sprintf("localhost:%d", port), "docker-fixture", "docker-pat", "docker-secret", false, nil)
	})

	verifier := sha256.Sum256([]byte(tokenResponse.Token))
	fixtureUpdate(t, fixtureDB, "registry_access_tokens", "verifier", verifier[:], db.Values{"service": "other"})
	response = requestToken(resourceURL, "Bearer "+tokenResponse.Token)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bearer bound to a different service was accepted: status=%d", response.StatusCode)
	}
	response.Body.Close()

	fixtureUpdate(t, fixtureDB, "registry_access_tokens", "verifier", verifier[:], db.Values{"service": "registry"})
	response = requestToken(resourceURL, "Bearer "+tokenResponse.Token)
	if response.StatusCode == http.StatusUnauthorized {
		t.Fatal("restored service-bound bearer was not accepted")
	}
	response.Body.Close()

	fixtureUpdate(t, fixtureDB, "registry_personal_access_tokens", "id", "fixture-pat", db.Values{"expires_at": time.Now().Add(-time.Minute).Unix()})
	response = requestToken(resourceURL, "Bearer "+tokenResponse.Token)
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("existing bearer remained valid after parent PAT expiry: status=%d", response.StatusCode)
	}

	fixtureUpdate(t, fixtureDB, "registry_access_tokens", "verifier", verifier[:], db.Values{"expires_at": time.Now().Add(-time.Second).Unix()})
	response = requestToken(resourceURL, "Bearer "+tokenResponse.Token)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expired bearer was accepted: status=%d", response.StatusCode)
	}
	response.Body.Close()

	if err := schema.Drop(fixtureDB.Context(t.Context()), "registry_personal_access_tokens"); err != nil {
		t.Fatal(err)
	}
	response = requestToken(resourceURL, "Bearer "+tokenResponse.Token)
	defer response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("authorization did not fail closed when the database was unavailable: status=%d", response.StatusCode)
	}
}

func seedPATFixture(t *testing.T, path, id, secret, subject, scope string, expires time.Time) {
	t.Helper()
	database := openRegistryFixture(t, path)
	user, err := model.Query[models.User]().WhereEq("email", subject).First(database.Context(t.Context()))
	if db.IsNotFound(err) {
		user = models.User{Name: subject, Email: subject, Password: "OPAQUE-only:test"}
		if err := model.Create(database.Context(t.Context()), &user); err != nil {
			t.Fatal(err)
		}
		err = nil
	}
	if err != nil {
		t.Fatal(err)
	}
	existingRules, err := model.Query[models.UserAuthorizationRule]().WhereEq("user_id", user.ID).Get(database.Context(t.Context()))
	if err != nil {
		t.Fatal(err)
	}
	for i := range existingRules {
		if err := model.Delete(database.Context(t.Context()), &existingRules[i]); err != nil {
			t.Fatal(err)
		}
	}
	for position, value := range strings.Fields(scope) {
		parts := strings.Split(value, ":")
		if len(parts) != 3 {
			t.Fatalf("invalid fixture scope %q", value)
		}
		actionsList := strings.Split(parts[2], ",")
		actions, err := json.Marshal(actionsList)
		if err != nil {
			t.Fatal(err)
		}
		rule := models.UserAuthorizationRule{
			UserID: user.ID, Position: position,
			Expression: fmt.Sprintf(`resource_type == %q && (resource_name == %q || resource_name == "*")`, parts[0], parts[1]),
			Actions:    string(actions),
		}
		if err := model.Create(database.Context(t.Context()), &rule); err != nil {
			t.Fatal(err)
		}
	}
	hash := sha256.Sum256([]byte(secret))
	pat := models.RegistryPersonalAccessToken{ID: id, SecretHash: hash[:], Subject: subject, ExpiresAt: expires.Unix(), ScopeCeiling: scope}
	if err := model.Create(database.Context(t.Context()), &pat); err != nil {
		t.Fatal(err)
	}
}

func openRegistryFixture(t *testing.T, path string) *db.DB {
	t.Helper()
	conn, err := db.Open(db.Config{URL: "sqlite:" + path}, sqlite.Driver)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Error(err)
		}
	})
	return conn
}

func fixtureUpdate(t *testing.T, conn *db.DB, table, key string, value any, values db.Values) {
	t.Helper()
	query := db.Table(table)
	if key != "" {
		query = query.WhereEq(key, value)
	}
	if _, err := query.Update(conn.Context(t.Context()), values); err != nil {
		t.Fatal(err)
	}
}

func migrateRegistryFixture(t *testing.T, path string) {
	t.Helper()
	conn, err := db.Open(db.Config{URL: "sqlite:" + path}, sqlite.Driver)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := (db.Migrator{DB: conn, Migrations: migrations.All}).Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
}

type tokenResponseFixture struct {
	Scope string `json:"scope"`
}

func TestRegistryClientRenewsExpiredPATBearer(t *testing.T) {
	client := registryClient(t)
	process := newRegistryProcess(t)
	process.env = append(process.env, "REGISTRY_ACCESS_TOKEN_LIFETIME=5s")
	seedPATFixture(t, filepath.Join(process.root, "app.sqlite"), "docker-pat", "docker-secret", "renewal-user",
		"repository:docker-fixture:pull,push", time.Now().Add(time.Hour))
	host := client.startRegistry(t, process)
	database := openRegistryFixture(t, filepath.Join(process.root, "app.sqlite"))
	latestExpiry := func() int64 {
		t.Helper()
		token, err := model.Query[models.RegistryAccessToken]().WhereEq("subject", "renewal-user").
			Latest("expires_at").First(database.Context(t.Context()))
		if err != nil {
			t.Fatal(err)
		}
		return token.ExpiresAt
	}
	var expiry int64
	client.roundTrip(t, host, "docker-fixture", "docker-pat", "docker-secret", false, func() {
		expiry = latestExpiry()
		wait := time.Until(time.Unix(expiry, 0))
		if expiry == 0 || wait > 5*time.Second {
			t.Fatalf("expected a five-second bearer from the push, got expiry %d", expiry)
		}
		time.Sleep(wait)
	})
	if latestExpiry() <= expiry {
		t.Fatal("registry client did not obtain a fresh bearer after expiry")
	}
	if strings.Contains(process.logs(), "docker-secret") {
		t.Fatal("operational logs leaked the PAT secret")
	}
}

type containerClient string

func (client containerClient) startRegistry(t *testing.T, process *registryProcess) string {
	t.Helper()
	if client == "container" {
		// Apple Container supports HTTP loopback but cannot trust a per-test Caddy CA.
		port := strconv.Itoa(freePort(t))
		process.origin = "http://127.0.0.1:" + port
		process.startCommand([]string{"laravel", "serve"}, "SERVER_HOST=127.0.0.1", "SERVER_PORT="+port, "APP_PUBLIC_ORIGIN="+process.origin)
	} else {
		process.start()
	}
	process.waitHealthy()
	u, err := url.Parse(process.origin)
	if err != nil {
		t.Fatal(err)
	}
	return u.Host
}

func registryClient(t *testing.T) containerClient {
	t.Helper()
	var failures []string
	for _, name := range []string{"docker", "podman", "nerdctl", "wslc.exe", "container"} {
		if _, err := exec.LookPath(name); err != nil {
			failures = append(failures, name+" not found")
			continue
		}
		args := []string{"info"}
		if name == "container" {
			args = []string{"system", "status"}
		}
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		err := exec.CommandContext(ctx, name, args...).Run()
		cancel()
		if err == nil {
			t.Logf("registry client: %s", name)
			return containerClient(name)
		}
		failures = append(failures, name+": "+err.Error())
	}
	t.Skipf("no available registry client: %s", strings.Join(failures, "; "))
	return ""
}

func (client containerClient) roundTrip(t *testing.T, registry, repository, username, password string, anonymous bool, beforePull func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	image := registry + "/" + repository + ":roundtrip"
	configDir := t.TempDir()
	if client == "podman" {
		if err := os.WriteFile(filepath.Join(configDir, "auth.json"), []byte(`{"auths":{}}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	command := func(ctx context.Context, args ...string) *exec.Cmd {
		switch client {
		case "container":
			switch args[0] {
			case "login":
				args = append([]string{"registry", "login", "--scheme", "http"}, args[1:]...)
			case "logout":
				args = append([]string{"registry"}, args...)
			case "push", "pull":
				args = append([]string{"image", args[0], "--scheme", "http"}, args[1:]...)
			case "save":
				args = append([]string{"image"}, args...)
			}
		case "podman":
			switch args[0] {
			case "login", "push", "pull":
				args = append([]string{args[0], "--tls-verify=false"}, args[1:]...)
			}
		case "nerdctl":
			args = append([]string{"--insecure-registry"}, args...)
		}
		cmd := exec.CommandContext(ctx, string(client), args...)
		cmd.Env = append(os.Environ(), "DOCKER_CONFIG="+configDir, "REGISTRY_AUTH_FILE="+filepath.Join(configDir, "auth.json"))
		return cmd
	}
	run := func(stdin io.Reader, args ...string) []byte {
		t.Helper()
		cmd := command(ctx, args...)
		cmd.Stdin = stdin
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		output, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v: %s", cmd, err, stderr.String())
		}
		return output
	}
	run(strings.NewReader(password+"\n"), "login", "--username", username, "--password-stdin", registry)
	loggedIn := true
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		if loggedIn {
			_ = command(cleanup, "logout", registry).Run()
		}
		_ = command(cleanup, "image", "rm", image).Run()
	}()
	content := []byte("real registry push and pull through Laravel\n")
	if client == "container" {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "fixture.txt"), content, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\nCOPY fixture.txt /fixture.txt\n"), 0600); err != nil {
			t.Fatal(err)
		}
		run(nil, "build", "-t", image, dir)
	} else {
		run(fixtureRootFS(t, content), "import", "-", image)
	}
	run(nil, "push", image)
	run(nil, "image", "rm", image)
	if anonymous {
		run(nil, "logout", registry)
		loggedIn = false
	}
	if beforePull != nil {
		beforePull()
	}
	run(nil, "pull", image)
	var saved []byte
	if client == "container" {
		path := filepath.Join(configDir, "saved.tar")
		run(nil, "save", "--output", path, image)
		var err error
		saved, err = os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
	} else {
		saved = run(nil, "save", image)
	}
	verifySavedImage(t, saved, content)
	t.Logf("%s login, push, remove, pull and content verification passed", client)
}

func fixtureRootFS(t *testing.T, content []byte) io.Reader {
	t.Helper()
	var rootfs bytes.Buffer
	archive := tar.NewWriter(&rootfs)
	if err := archive.WriteHeader(&tar.Header{Name: "fixture.txt", Mode: 0644, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}
	if _, err := archive.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return &rootfs
}

func verifySavedImage(t *testing.T, saved, content []byte) {
	t.Helper()
	found := false
	outer := tar.NewReader(bytes.NewReader(saved))
	for {
		_, err := outer.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		entry, err := io.ReadAll(outer)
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
		t.Fatal("pulled image does not contain the original fixture content")
	}
}

func eventually(t *testing.T, timeout, interval time.Duration, condition func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return true
		}
		time.Sleep(interval)
	}

	return false
}
