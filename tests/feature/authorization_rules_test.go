package feature_test

import (
	"fmt"
	"testing"

	"go.laravel.com/db"

	"app/database/factories"
	"app/models"
	"app/registry"
	"app/tests"
)

func TestAdministratorsCanPersistOrderedUserAuthorizationRules(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	user := client.Create(factories.User)
	adminClient := client.ActingAs(&admin)

	path := fmt.Sprintf("/users/%d/authorization-rules", user.ID)
	adminClient.PutJSON(path, map[string]any{
		"rules": []map[string]any{
			{"expression": `resource_name == "team/private"`, "actions": []string{}},
			{"expression": `resource_type == "repository"`, "actions": []string{"pull"}},
		},
	}).AssertRedirect(path)

	client.AssertDatabaseCount("user_authorization_rules", 2)
	adminClient.Get(path).
		AssertOK().
		AssertInertia("AuthorizationRules/Edit").
		AssertProp("rules.0.expression", `resource_name == "team/private"`).
		AssertProp("rules.1.actions.0", "pull")
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor": fmt.Sprint(admin.ID), "target": fmt.Sprint(user.ID), "event": "authorization_rules.updated", "outcome": "success",
	})

	result, err := registry.Evaluate([]registry.AuthorizationRule{
		{Expression: `resource_name == "team/private"`, Actions: []string{}},
		{Expression: `resource_type == "repository"`, Actions: []string{"pull"}},
	}, registry.AuthorizationContext{Resource: registry.Resource{Type: "repository", Name: "team/private"}})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Matched || len(result.Actions) != 0 {
		t.Fatalf("first matching empty rule did not deny: %+v", result)
	}
}

func TestOnlyAdministratorsCanEditAuthorizationRulesAndInvalidRulesStayInactive(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	user := client.Create(factories.User)
	ordinary := client.Create(factories.User)
	path := fmt.Sprintf("/users/%d/authorization-rules", user.ID)

	client.ActingAs(&ordinary).Get(path).AssertForbidden()
	client.ActingAs(&ordinary).PutJSON(path, map[string]any{"rules": []map[string]any{}}).AssertForbidden()
	client.ActingAs(&ordinary).PostJSON(path+"/preview", map[string]any{
		"rules":           []map[string]any{},
		"resource_type":   "repository",
		"resource_name":   "team/app",
		"credential_kind": "pat",
	}).AssertForbidden()

	client.ActingAs(&admin).PutJSON(path, map[string]any{
		"rules": []map[string]any{{"expression": `principal_password == "secret"`, "actions": []string{"pull"}}},
	}).AssertUnprocessable().AssertInvalid("rules")
	client.AssertDatabaseCount("user_authorization_rules", 0)
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor": fmt.Sprint(admin.ID), "target": fmt.Sprint(user.ID),
		"event": "authorization_rules.updated", "outcome": "rejected",
	})
}

func TestAuthorizationRulePreviewDeniesRuntimeEvaluationErrors(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	user := client.Create(factories.User)

	client.ActingAs(&admin).PostJSON(fmt.Sprintf("/users/%d/authorization-rules/preview", user.ID), map[string]any{
		"rules":           []map[string]any{{"expression": `principal_groups[0] == "release"`, "actions": []string{"pull"}}},
		"resource_type":   "repository",
		"resource_name":   "team/app",
		"credential_kind": "pat",
	}).AssertUnprocessable().AssertInvalid("rules")
}
