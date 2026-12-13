package feature_test

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/eslym/registry-auth/app/models"
	"github.com/eslym/registry-auth/database/factories"
	"github.com/eslym/registry-auth/tests"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
)

func TestPATCreationRequiresRecentOPAQUEAuthentication(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	client.PostJSON("/profile/tokens", map[string]any{"name": "automation", "mode": "inherit"}).AssertUnauthorized()
	client.ActingAs(&user).PostJSON("/profile/tokens", map[string]any{
		"name": "automation", "mode": "inherit",
	}).AssertForbidden()
	client.AssertDatabaseCount("registry_personal_access_tokens", 0)
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor_type": "user", "actor_id": user.ID, "target_type": "user", "target_id": user.ID,
		"event": "pat.created", "outcome": "rejected",
	})
}

func TestPATCredentialConfirmationRequiresRealOPAQUEProof(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	browser := client.ActingAs(&user)
	browser.PostJSON("/profile/password/confirm/begin", map[string]string{"value": "malformed"}).
		AssertUnprocessable().AssertInvalid("value")
	browser.PostJSON("/profile/password/confirm/finish", map[string]string{"tx": "invalid", "value": "malformed"}).
		AssertUnprocessable().AssertInvalid("value")
	browser.PostJSON("/profile/tokens", map[string]any{"name": "unproven", "mode": "inherit"}).AssertForbidden()
}

func TestRestrictedPATsCannotExtendAccountGrantsAndRevocationIsImmediate(t *testing.T) {
	p := newHTTPSApplication(t)
	user := p.clock.Create(factories.User)
	account := models.UserAuthorizationRule{UserID: user.ID, Position: 0, Expression: "true", Actions: `["pull","push"]`}
	if err := model.Create(p.clock.Context(), &account); err != nil {
		t.Fatal(err)
	}
	browser := p.clock.ActingAs(&user).WithSession(map[string]any{
		"opaque_confirmed_user": user.ID, "opaque_confirmed_at": date.Now(p.clock.Context()).Unix(),
	})
	response := browser.PostJSON("/profile/tokens", map[string]any{
		"name": "restricted", "mode": "restricted",
		"rules": []map[string]any{
			{"expression": `resource_name == "team/private"`, "actions": []string{}},
			{"expression": "true", "actions": []string{"pull", "delete"}},
		},
	}).AssertCreated()
	var issued struct {
		Token struct {
			ID string `json:"id"`
		} `json:"token"`
		Secret string `json:"secret"`
	}
	if err := json.Unmarshal([]byte(response.Body), &issued); err != nil {
		t.Fatal(err)
	}
	request, _ := http.NewRequest(http.MethodGet, p.origin+"/api/token?service=registry&scope=repository:team/app:pull,push,delete", nil)
	request.SetBasicAuth(issued.Token.ID, issued.Secret)
	tokenResponse, err := p.http.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer tokenResponse.Body.Close()
	var bearer struct {
		Token string `json:"token"`
		Scope string `json:"scope"`
	}
	if err := json.NewDecoder(tokenResponse.Body).Decode(&bearer); err != nil {
		t.Fatal(err)
	}
	if bearer.Scope != "repository:team/app:pull" {
		t.Fatalf("delegation expanded account or restriction grants: %s", bearer.Scope)
	}
	request, _ = http.NewRequest(http.MethodGet, p.origin+"/api/token?service=registry&scope=repository:team/private:pull", nil)
	request.SetBasicAuth(issued.Token.ID, issued.Secret)
	denied, err := p.http.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	denied.Body.Close()
	if denied.StatusCode != http.StatusUnauthorized {
		t.Fatalf("ordered deny bypassed: %d", denied.StatusCode)
	}
	browser.DeleteJSON("/profile/tokens/" + issued.Token.ID).AssertRedirect("/profile/tokens")
	request, _ = http.NewRequest(http.MethodGet, p.origin+"/api/token?service=registry", nil)
	request.SetBasicAuth(issued.Token.ID, issued.Secret)
	revoked, err := p.http.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	revoked.Body.Close()
	if revoked.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked PAT still accepted: %d", revoked.StatusCode)
	}
	request, _ = http.NewRequest(http.MethodGet, p.origin+"/v2/team/app/manifests/latest", nil)
	request.Header.Set("Authorization", "Bearer "+bearer.Token)
	revokedBearer, err := p.http.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer revokedBearer.Body.Close()
	body, _ := io.ReadAll(revokedBearer.Body)
	if revokedBearer.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked parent still authorized bearer: %d %s", revokedBearer.StatusCode, body)
	}
}

func TestPATExpiryAndRestrictionValidation(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	browser := client.ActingAs(&user).WithSession(map[string]any{
		"opaque_confirmed_user": user.ID, "opaque_confirmed_at": date.Now(client.Context()).Unix(),
	})
	for _, expiry := range []any{nil, "", "not-a-date", date.Now(client.Context()).Format(time.RFC3339), date.Now(client.Context()).Add(366 * 24 * time.Hour).Format(time.RFC3339)} {
		browser.PostJSON("/profile/tokens", map[string]any{
			"name": "invalid expiry", "mode": "inherit", "expires_at": expiry,
		}).AssertUnprocessable().AssertInvalid("expires_at")
	}
	for _, rules := range []any{nil,
		[]map[string]any{{"expression": "password == 'secret'", "actions": []string{"pull"}}},
		[]map[string]any{{"expression": "true", "actions": []string{"admin"}}},
		[]map[string]any{{"expression": `glob("broken/{", resource_name)`, "actions": []string{"pull"}}},
	} {
		browser.PostJSON("/profile/tokens", map[string]any{
			"name": "invalid restrictions", "mode": "restricted", "rules": rules,
		}).AssertUnprocessable().AssertInvalid("rules")
	}
	browser.PostJSON("/profile/tokens", map[string]any{
		"name": "ambiguous", "mode": "inherit", "rules": []map[string]any{{"expression": "true", "actions": []string{"pull"}}},
	}).AssertUnprocessable().AssertInvalid("rules")
	browser.PostJSON("/profile/tokens", map[string]any{"mode": "anything"}).
		AssertUnprocessable().AssertInvalid("name", "mode")
	client.AssertDatabaseCount("registry_personal_access_tokens", 0)
	browser.PostJSON("/profile/tokens", map[string]any{
		"name": "maximum expiry", "mode": "restricted", "rules": []any{},
		"expires_at": date.Now(client.Context()).Add(365 * 24 * time.Hour).UTC().Format(time.RFC3339),
	}).AssertCreated().AssertJSONPath("token.rules", []any{})
	other := client.Create(factories.User)
	browser.WithSession(map[string]any{"opaque_confirmed_user": other.ID}).
		PostJSON("/profile/tokens", map[string]any{"name": "wrong identity", "mode": "inherit"}).AssertForbidden()
}

func TestPATDefaultLifetimeAndConfirmationExpiry(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"AUTH_PAT_LIFETIME": "24h"}))
	user := client.Create(factories.User)
	browser := client.ActingAs(&user).WithSession(map[string]any{
		"opaque_confirmed_user": user.ID, "opaque_confirmed_at": date.Now(client.Context()).Unix(),
	})
	browser.PostJSON("/profile/tokens", map[string]any{"name": "one day", "mode": "inherit"}).
		AssertCreated().AssertJSONPath("token.expires_at", date.Now(client.Context()).Add(24*time.Hour).Unix())
	browser.Travel(5*time.Minute).PostJSON("/profile/tokens", map[string]any{"name": "stale", "mode": "inherit"}).AssertForbidden()
	browser.Get("/profile/tokens").AssertOK().AssertInertia("PersonalAccessTokens/Index").
		AssertProp("freshAuthentication", false).AssertProp("tokens.0.name", "one day").
		AssertProp("maxExpiry", date.Now(client.Context()).Add(365*24*time.Hour).UTC().Format(time.RFC3339))
	browser.PutJSON(fmt.Sprintf("/admin/users/%d/rules", user.ID), map[string]any{"rules": []any{}}).AssertForbidden()
	browser.PutJSON(fmt.Sprintf("/admin/users/%d/groups", user.ID), map[string]any{"groups": []any{}}).AssertForbidden()
}

func TestOwnersCanIssueAndInspectExpiringPATsWithoutRedisplayingSecrets(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	user := client.Create(factories.User)
	browser := client.ActingAs(&user).WithSession(map[string]any{
		"opaque_confirmed_user": user.ID, "opaque_confirmed_at": date.Now(client.Context()).Unix(),
	})
	response := browser.PostJSON("/profile/tokens", map[string]any{"name": "automation", "mode": "inherit"}).
		AssertCreated().AssertHeader("Cache-Control", "no-store").AssertJSONPath("token.name", "automation").
		AssertJSONPath("token.mode", "inherit").
		AssertJSONPath("token.expires_at", date.Now(client.Context()).Add(90*24*time.Hour).Unix())
	var issued struct {
		Token struct {
			ID string `json:"id"`
		} `json:"token"`
		Secret string `json:"secret"`
	}
	if err := json.Unmarshal([]byte(response.Body), &issued); err != nil {
		t.Fatal(err)
	}
	if len(issued.Secret) != 43 {
		t.Fatal("expected a 256-bit secret at issuance")
	}
	stored, err := model.Find[models.RegistryPersonalAccessToken](client.Context(), issued.Token.ID)
	if err != nil {
		t.Fatal(err)
	}
	verifier := sha256.Sum256([]byte(issued.Secret))
	if string(stored.SecretHash) != string(verifier[:]) || strings.Contains(stored.RestrictionRules, issued.Secret) {
		t.Fatal("PAT must persist only the one-way secret verifier")
	}
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor_type": "user", "actor_id": user.ID, "target": issued.Token.ID, "target_type": nil, "target_id": nil,
		"event": "pat.created", "outcome": "success",
	})
	inspection := browser.GetJSON("/profile/tokens/"+issued.Token.ID).AssertOK().
		AssertJSONPath("name", "automation")
	if strings.Contains(inspection.Body, issued.Secret) || strings.Contains(inspection.Body, "secret_hash") {
		t.Fatal("inspection leaked a reusable secret or verifier")
	}
	other := client.Create(factories.User)
	client.NewBrowser().ActingAs(&other).Get("/profile/tokens").
		AssertOK().AssertInertia("PersonalAccessTokens/Index").AssertProp("tokens", []any{})
	client.NewBrowser().ActingAs(&other).GetJSON("/profile/tokens/" + issued.Token.ID).AssertNotFound()
	client.NewBrowser().ActingAs(&other).DeleteJSON("/profile/tokens/" + issued.Token.ID).AssertNotFound()
	client.NewBrowser().ActingAs(&other).Post("/profile/tokens/"+issued.Token.ID+"/pause", nil).AssertNotFound()
	client.NewBrowser().ActingAs(&other).Post("/profile/tokens/"+issued.Token.ID+"/resume", nil).AssertNotFound()
	index := browser.Get("/profile/tokens").AssertOK()
	if strings.Contains(index.Body, issued.Secret) || strings.Contains(index.Body, "secret_hash") {
		t.Fatal("token list leaked a reusable secret or verifier")
	}
	browser.DeleteJSON("/profile/tokens/" + issued.Token.ID).AssertRedirect("/profile/tokens")
	browser.GetJSON("/profile/tokens/"+issued.Token.ID).AssertOK().
		AssertJSONPath("revoked_at", date.Now(client.Context()).Unix())
	events, err := model.Query[models.SecurityAuditEvent]().Get(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), issued.Secret) {
		t.Fatal("audit exposed reusable PAT secret")
	}
	auditPage := client.ActingAs(&admin).Get("/admin/audit").AssertOK().AssertInertia("Audit/Index")
	if strings.Contains(auditPage.Body, issued.Secret) ||
		!strings.Contains(auditPage.Body, "pat.created") ||
		!strings.Contains(auditPage.Body, "pat.revoked") {
		t.Fatal("administrator audit history omitted PAT events or exposed the reusable PAT secret")
	}
}

func TestExpiredPATCannotIssueRegistryCredentials(t *testing.T) {
	p := newHTTPSApplicationWithEnv(t, map[string]string{"AUTH_PAT_LIFETIME": "1h"})
	user := p.clock.Create(factories.User)
	browser := p.clock.ActingAs(&user).WithSession(map[string]any{
		"opaque_confirmed_user": user.ID, "opaque_confirmed_at": date.Now(p.clock.Context()).Unix(),
	})
	response := browser.PostJSON("/profile/tokens", map[string]any{"name": "one hour", "mode": "inherit"}).AssertCreated()
	var issued struct {
		Token struct {
			ID string `json:"id"`
		} `json:"token"`
		Secret string `json:"secret"`
	}
	if err := json.Unmarshal([]byte(response.Body), &issued); err != nil {
		t.Fatal(err)
	}
	p.clock.Travel(time.Hour)
	request, _ := http.NewRequest(http.MethodGet, p.origin+"/api/token?service=registry", nil)
	request.SetBasicAuth(issued.Token.ID, issued.Secret)
	result, err := p.http.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	result.Body.Close()
	if result.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expired PAT accepted: %d", result.StatusCode)
	}
}

func TestResumeRejectsExpiredAndRevokedPATs(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	browser := client.ActingAs(&user).WithSession(map[string]any{
		"opaque_confirmed_user": user.ID, "opaque_confirmed_at": date.Now(client.Context()).Unix(),
	})
	expired := models.RegistryPersonalAccessToken{
		ID: rand.Text(), SecretHash: []byte("verifier"), Subject: user.Email,
		ExpiresAt: date.Now(client.Context()).Unix(), ScopeCeiling: "repository:*:pull",
		UserID: &user.ID, PausedAt: ptr(date.Now(client.Context()).Unix()),
	}
	if err := model.Create(client.Context(), &expired); err != nil {
		t.Fatal(err)
	}
	browser.Post("/profile/tokens/"+expired.ID+"/resume", nil).AssertConflict()

	revokedAt := date.Now(client.Context()).Unix()
	revoked := models.RegistryPersonalAccessToken{
		ID: rand.Text(), SecretHash: []byte("verifier"), Subject: user.Email,
		ExpiresAt: date.Now(client.Context()).Add(time.Hour).Unix(), ScopeCeiling: "repository:*:pull",
		UserID: &user.ID, PausedAt: &revokedAt, RevokedAt: &revokedAt,
	}
	if err := model.Create(client.Context(), &revoked); err != nil {
		t.Fatal(err)
	}
	browser.Post("/profile/tokens/"+revoked.ID+"/resume", nil).AssertConflict()
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"target": expired.ID, "event": "pat.resumed", "outcome": "rejected",
	})
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"target": revoked.ID, "event": "pat.resumed", "outcome": "rejected",
	})
}

func ptr(value int64) *int64 { return &value }

func TestPausedPATRejectsIssuanceAndOldBearerAfterResume(t *testing.T) {
	p := newHTTPSApplication(t)
	user := p.clock.Create(factories.User)
	if err := model.Create(p.clock.Context(), &models.UserAuthorizationRule{
		UserID: user.ID, Position: 0, Expression: "true", Actions: `["pull"]`,
	}); err != nil {
		t.Fatal(err)
	}
	browser := p.clock.ActingAs(&user).WithSession(map[string]any{
		"opaque_confirmed_user": user.ID, "opaque_confirmed_at": date.Now(p.clock.Context()).Unix(),
	})
	created := browser.PostJSON("/profile/tokens", map[string]any{
		"name": "deploy", "mode": "inherit",
	}).AssertCreated()
	var pat struct {
		Token struct {
			ID string `json:"id"`
		} `json:"token"`
		Secret string `json:"secret"`
	}
	if err := json.Unmarshal([]byte(created.Body), &pat); err != nil {
		t.Fatal(err)
	}
	issue := func() (int, string) {
		request, _ := http.NewRequest(http.MethodGet, p.origin+"/api/token?service=registry&scope=repository:team/app:pull", nil)
		request.SetBasicAuth(pat.Token.ID, pat.Secret)
		response, err := p.http.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var token struct {
			Token string `json:"token"`
		}
		if response.StatusCode == http.StatusOK {
			if err := json.NewDecoder(response.Body).Decode(&token); err != nil {
				t.Fatal(err)
			}
		}
		return response.StatusCode, token.Token
	}
	bearerStatus, oldBearer := issue()
	if bearerStatus != http.StatusOK || oldBearer == "" {
		t.Fatalf("initial PAT issuance: status=%d bearer=%q", bearerStatus, oldBearer)
	}

	type lifecycleResult struct {
		status int
		body   string
	}
	concurrent := func(path string) (int, string, lifecycleResult) {
		start := make(chan struct{})
		issued := make(chan struct {
			status int
			token  string
		}, 1)
		changed := make(chan lifecycleResult, 1)
		go func() {
			<-start
			status, token := issue()
			issued <- struct {
				status int
				token  string
			}{status, token}
		}()
		go func() {
			<-start
			response := browser.PostJSON(path, map[string]any{})
			changed <- lifecycleResult{status: response.Status, body: response.Body}
		}()
		close(start)
		issueResult := <-issued
		lifecycle := <-changed
		return issueResult.status, issueResult.token, lifecycle
	}

	issuanceDuringPause, bearerDuringPause, pauseResponse := concurrent("/profile/tokens/" + pat.Token.ID + "/pause")
	if pauseResponse.status != http.StatusOK {
		t.Fatalf("concurrent pause returned status=%d body=%s", pauseResponse.status, pauseResponse.body)
	}
	if issuanceDuringPause != http.StatusOK && issuanceDuringPause != http.StatusUnauthorized {
		t.Fatalf("concurrent issuance during pause returned unexpected status=%d", issuanceDuringPause)
	}
	var lifecycle struct {
		Token struct {
			PausedAt *int64 `json:"paused_at"`
		} `json:"token"`
	}
	if issuanceDuringPause == http.StatusOK && bearerDuringPause == "" {
		t.Fatal("successful concurrent issuance returned no bearer")
	}
	if issuanceDuringPause == http.StatusOK {
		request, _ := http.NewRequest(http.MethodGet, p.origin+"/v2/team/app/manifests/latest", nil)
		request.Header.Set("Authorization", "Bearer "+bearerDuringPause)
		response, err := p.http.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusUnauthorized {
			t.Fatalf("bearer issued concurrently with pause remained usable: status=%d", response.StatusCode)
		}
	}
	if err := json.Unmarshal([]byte(pauseResponse.body), &lifecycle); err != nil {
		t.Fatal(err)
	}
	if lifecycle.Token.PausedAt == nil {
		t.Fatal("pause response did not expose the paused state")
	}
	if status, _ := issue(); status != http.StatusUnauthorized {
		t.Fatalf("issuance after pause returned status=%d", status)
	}
	browser.Get("/profile/tokens").AssertInertia("PersonalAccessTokens/Index").
		AssertProp("tokens.0.paused_at", *lifecycle.Token.PausedAt)
	p.clock.NewBrowser().ActingAs(&user).
		Post("/profile/tokens/"+pat.Token.ID+"/resume", nil).
		AssertForbidden()
	if status, _ := issue(); status != http.StatusUnauthorized {
		t.Fatalf("paused PAT issued a registry access token: status=%d", status)
	}
	request, _ := http.NewRequest(http.MethodGet, p.origin+"/v2/team/app/manifests/latest", nil)
	request.Header.Set("Authorization", "Bearer "+oldBearer)
	pausedBearer, err := p.http.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	pausedBearer.Body.Close()
	if pausedBearer.StatusCode != http.StatusUnauthorized {
		t.Fatalf("paused PAT's existing bearer remained authorized: status=%d", pausedBearer.StatusCode)
	}

	if status, _ := issue(); status != http.StatusUnauthorized {
		t.Fatalf("issuance while paused returned status=%d", status)
	}
	issuanceDuringResume, bearerDuringResume, resumeResponse := concurrent("/profile/tokens/" + pat.Token.ID + "/resume")
	if resumeResponse.status != http.StatusOK {
		t.Fatalf("concurrent resume returned status=%d body=%s", resumeResponse.status, resumeResponse.body)
	}
	if issuanceDuringResume != http.StatusOK && issuanceDuringResume != http.StatusUnauthorized {
		t.Fatalf("concurrent issuance during resume returned unexpected status=%d", issuanceDuringResume)
	}
	var resumed struct {
		Token struct {
			PausedAt *int64 `json:"paused_at"`
		} `json:"token"`
	}
	if err := json.Unmarshal([]byte(resumeResponse.body), &resumed); err != nil {
		t.Fatal(err)
	}
	if resumed.Token.PausedAt != nil {
		t.Fatal("resume response still exposed paused state")
	}
	if issuanceDuringResume == http.StatusOK && bearerDuringResume == "" {
		t.Fatal("successful concurrent issuance returned no bearer")
	}
	if issuanceDuringResume == http.StatusOK {
		request, _ := http.NewRequest(http.MethodGet, p.origin+"/v2/team/app/manifests/latest", nil)
		request.Header.Set("Authorization", "Bearer "+bearerDuringResume)
		response, err := p.http.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode == http.StatusUnauthorized {
			t.Fatal("bearer issued during resume was rejected after resume completed")
		}
	}
	freshStatus, freshBearer := issue()
	if freshStatus != http.StatusOK || freshBearer == "" {
		t.Fatalf("resumed PAT could not issue a fresh bearer: status=%d", freshStatus)
	}
	p.restartRegistry(t)
	restartedStatus, restartedBearer := issue()
	if restartedStatus != http.StatusOK || restartedBearer == "" {
		t.Fatalf("resumed PAT could not issue after registry restart: status=%d", restartedStatus)
	}
	request, _ = http.NewRequest(http.MethodGet, p.origin+"/v2/team/app/manifests/latest", nil)
	request.Header.Set("Authorization", "Bearer "+oldBearer)
	resumedOldBearer, err := p.http.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	resumedOldBearer.Body.Close()
	if resumedOldBearer.StatusCode != http.StatusUnauthorized {
		t.Fatalf("resume revived a pre-pause bearer: status=%d", resumedOldBearer.StatusCode)
	}
	browser.Get("/profile/tokens").AssertInertia("PersonalAccessTokens/Index").
		AssertProp("tokens.0.paused_at", nil)
	p.clock.AssertDatabaseHas("security_audit_events", db.Values{
		"target": pat.Token.ID, "event": "pat.paused", "outcome": "success",
	})
	p.clock.AssertDatabaseHas("security_audit_events", db.Values{
		"target": pat.Token.ID, "event": "pat.resumed", "outcome": "success",
	})
}
