package feature_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/schema"

	"app/database/factories"
	"app/models"
	"app/tests"
)

func TestAdministratorsManageOrderedAnonymousPullRulesAndCatalogSeparately(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	ordinary := client.Create(factories.User)
	const path = "/anonymous-policy"

	client.Get(path).AssertRedirect("/login")
	client.ActingAs(&ordinary).Get(path).AssertForbidden()
	client.ActingAs(&ordinary).PutJSON(path, map[string]any{"rules": []any{}, "catalog_enabled": true}).AssertForbidden()

	adminClient := client.ActingAs(&admin)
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
	adminClient.Get("/audit").AssertOK().AssertSee("anonymous_policy.updated").AssertSee("anonymous")

	adminClient.PostJSON(path+"/preview", map[string]any{
		"rules": rules, "resource_type": "repository", "resource_name": "public/app", "action": "pull",
	}).AssertOK().AssertJSONPath("allowed", true).AssertJSONPath("actions", []string{"pull"})
	adminClient.PostJSON(path+"/preview", map[string]any{
		"rules": rules, "resource_type": "repository", "resource_name": "private/app", "action": "pull",
	}).AssertOK().AssertJSONPath("allowed", false).AssertJSONPath("actions", []string{})

	adminClient.PutJSON(path, map[string]any{
		"rules":           []map[string]any{{"expression": "true", "actions": []string{"pull", "push"}}},
		"catalog_enabled": false,
	}).AssertUnprocessable().AssertInvalid("rules")
	adminClient.Get(path).AssertOK().AssertInertia("AnonymousPolicy/Edit").AssertProp("catalogEnabled", true)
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

	challenge := request(http.MethodGet, "/v2/public/app/manifests/missing", "")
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
	pull := request(http.MethodGet, "/v2/public/app/manifests/missing", publicToken)
	if pull.StatusCode != http.StatusNotFound {
		data, _ := io.ReadAll(pull.Body)
		t.Fatalf("explicit anonymous pull did not pass authorization: status=%d body=%q", pull.StatusCode, data)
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

	pushToken, pushResponse := issue("repository:public/app:push")
	pushResponse.Body.Close()
	if pushResponse.StatusCode != http.StatusUnauthorized || pushToken != "" {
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
