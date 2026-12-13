package feature_test

import (
	"fmt"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"github.com/eslym/registry-auth/app/models"
	"github.com/eslym/registry-auth/app/registry"
	"github.com/eslym/registry-auth/database/factories"
	"github.com/eslym/registry-auth/tests"
)

func TestAdministratorsCanCreateGroupsOrderMembershipsAndPreviewEffectiveAccess(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	user := client.Create(factories.User)
	adminClient := client.ActingAs(&admin)

	adminClient.PostJSON("/admin/groups", map[string]any{"name": "release"}).
		AssertRedirect("/admin/groups")
	adminClient.PostJSON("/admin/groups", map[string]any{"name": "restricted"}).
		AssertRedirect("/admin/groups")

	groups, err := model.Query[models.Group]().OrderBy("id").Get(client.Context())
	if err != nil || len(groups) != 2 {
		t.Fatalf("groups=%v err=%v", groups, err)
	}
	first, second := groups[0], groups[1]

	adminClient.PutJSON(fmt.Sprintf("/admin/groups/%d/rules", first.ID), map[string]any{
		"rules": []map[string]any{{"expression": `resource_name == "team/app"`, "actions": []string{"pull"}}},
	}).AssertRedirect("/admin/groups")
	adminClient.PutJSON(fmt.Sprintf("/admin/groups/%d/rules", second.ID), map[string]any{
		"rules": []map[string]any{{"expression": `resource_name == "team/app"`, "actions": []string{"push"}}},
	}).AssertRedirect("/admin/groups")

	adminClient.PutJSON(fmt.Sprintf("/admin/users/%d/groups", user.ID), map[string]any{"group_ids": []int64{first.ID, second.ID}}).
		AssertRedirect("/admin/groups")
	adminClient.PostJSON(fmt.Sprintf("/admin/groups/%d/rules/preview", first.ID), map[string]any{
		"user_id":       user.ID,
		"rules":         []map[string]any{{"expression": `principal_groups[0] == "release" && resource_name == "team/app"`, "actions": []string{}}},
		"resource_type": "repository", "resource_name": "team/app", "credential_kind": "pat",
	}).AssertOK().AssertJSONPath("matched", true).AssertJSONPath("actions", []string{})
	adminClient.PostJSON(fmt.Sprintf("/admin/users/%d/rules/preview", user.ID), map[string]any{
		"rules":         []map[string]any{{"expression": `principal_groups[0] == "release"`, "actions": []string{"pull"}}},
		"resource_type": "repository", "resource_name": "team/app", "credential_kind": "pat",
	}).AssertOK().AssertJSONPath("matched", true).AssertJSONPath("actions", []string{"pull"})

	userRules := []registry.AuthorizationRule{{Expression: `resource_name == "elsewhere"`, Actions: []string{"delete"}}}
	result, err := registry.EvaluateAccount(userRules, []registry.GroupPolicy{
		{Name: first.Name, Rules: []registry.AuthorizationRule{{Expression: `resource_name == "team/app"`, Actions: []string{}}}},
		{Name: second.Name, Rules: []registry.AuthorizationRule{{Expression: `resource_name == "team/app"`, Actions: []string{"push"}}}},
	}, registry.AuthorizationContext{
		Principal: registry.Principal{ID: fmt.Sprint(user.ID), Groups: []string{first.Name, second.Name}},
		Resource:  registry.Resource{Type: "repository", Name: "team/app"},
	})
	if err != nil || !result.Matched || len(result.Actions) != 0 {
		t.Fatalf("first group's empty grant must deny later group: result=%+v err=%v", result, err)
	}

	adminClient.PutJSON(fmt.Sprintf("/admin/users/%d/groups", user.ID), map[string]any{"group_ids": []int64{second.ID, first.ID}}).
		AssertRedirect("/admin/groups")
	loadedRules, loadedGroups, names, err := registry.AccountAuthorizationPolicy(client.Context(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 || names[0] != second.Name || names[1] != first.Name {
		t.Fatalf("membership order=%v, want [%s %s]", names, second.Name, first.Name)
	}
	adminClient.PostJSON(fmt.Sprintf("/admin/users/%d/rules/preview", user.ID), map[string]any{
		"rules":         []map[string]any{{"expression": `principal_groups[0] == "restricted"`, "actions": []string{"push"}}},
		"resource_type": "repository", "resource_name": "team/app", "credential_kind": "pat",
	}).AssertOK().AssertJSONPath("matched", true)
	result, err = registry.EvaluateAccount(loadedRules, loadedGroups, registry.AuthorizationContext{
		Principal: registry.Principal{ID: fmt.Sprint(user.ID)},
		Resource:  registry.Resource{Type: "repository", Name: "team/app"},
	})
	if err != nil || len(result.Actions) != 1 || result.Actions[0] != "push" {
		t.Fatalf("reordered first group should grant push: result=%+v err=%v", result, err)
	}
	adminClient.PutJSON(fmt.Sprintf("/admin/users/%d/groups", user.ID), map[string]any{"group_ids": []int64{}}).
		AssertRedirect("/admin/groups")
	_, removedGroups, removedNames, err := registry.AccountAuthorizationPolicy(client.Context(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	removedResult, err := registry.EvaluateAccount(nil, removedGroups, registry.AuthorizationContext{
		Principal: registry.Principal{ID: fmt.Sprint(user.ID)},
		Resource:  registry.Resource{Type: "repository", Name: "team/app"},
	})
	if err != nil || removedResult.Matched || len(removedNames) != 0 {
		t.Fatalf("membership removal should immediately remove group grants: names=%v result=%+v err=%v", removedNames, removedResult, err)
	}

	adminClient.Get("/admin/groups").
		AssertOK().
		AssertInertia("Groups/Index")
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor": fmt.Sprintf("user:%d", admin.ID), "target": fmt.Sprintf("user:%d", user.ID),
		"event": "group_memberships.updated", "outcome": "success",
	})
}

func TestNonAdministratorsCannotUseGroupOrMembershipEndpoints(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	ordinary := client.Create(factories.User)
	adminClient := client.ActingAs(&admin)
	adminClient.PostJSON("/admin/groups", map[string]any{"name": "release"}).AssertRedirect("/admin/groups")
	group, err := model.Query[models.Group]().First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/admin/groups/%d", group.ID)
	ordinaryClient := client.ActingAs(&ordinary)
	ordinaryClient.Get("/admin/groups").AssertForbidden()
	ordinaryClient.PostJSON("/admin/groups", map[string]any{"name": "another"}).AssertForbidden()
	ordinaryClient.PutJSON(path, map[string]any{"name": "changed"}).AssertForbidden()
	ordinaryClient.PutJSON("/admin/groups/sensitive-secret", map[string]any{"name": "changed"}).AssertForbidden()
	ordinaryClient.Delete(path).AssertForbidden()
	ordinaryClient.PutJSON(path+"/rules", map[string]any{
		"rules": []map[string]any{{"expression": `resource_name == "secret-value"`, "actions": []string{"pull"}}},
	}).AssertForbidden()
	ordinaryClient.PostJSON(path+"/rules/preview", map[string]any{
		"user_id": ordinary.ID, "rules": []any{}, "resource_type": "repository",
		"resource_name": "team/app", "credential_kind": "pat",
	}).AssertForbidden()
	ordinaryClient.PutJSON(fmt.Sprintf("/admin/users/%d/groups", ordinary.ID), map[string]any{"group_ids": []int64{group.ID}}).AssertForbidden()
	client.AssertDatabaseCount("groups", 1)
	client.AssertDatabaseCount("group_memberships", 0)
	for _, audit := range []db.Values{
		{"actor": fmt.Sprintf("user:%d", ordinary.ID), "target": "groups", "event": "groups.created", "outcome": "rejected"},
		{"actor": fmt.Sprintf("user:%d", ordinary.ID), "target": fmt.Sprintf("group:%d", group.ID), "event": "groups.updated", "outcome": "rejected"},
		{"actor": fmt.Sprintf("user:%d", ordinary.ID), "target": "unknown", "event": "groups.updated", "outcome": "rejected"},
		{"actor": fmt.Sprintf("user:%d", ordinary.ID), "target": fmt.Sprintf("group:%d", group.ID), "event": "groups.deleted", "outcome": "rejected"},
		{"actor": fmt.Sprintf("user:%d", ordinary.ID), "target": fmt.Sprintf("group:%d", group.ID), "event": "group_authorization_rules.updated", "outcome": "rejected"},
		{"actor": fmt.Sprintf("user:%d", ordinary.ID), "target": fmt.Sprintf("user:%d", ordinary.ID), "event": "group_memberships.updated", "outcome": "rejected"},
	} {
		client.AssertDatabaseHas("security_audit_events", audit)
	}
	client.AssertDatabaseMissing("security_audit_events", db.Values{"target": "secret-value"})
	client.AssertDatabaseMissing("security_audit_events", db.Values{"target": "sensitive-secret"})
}

func TestMembershipReplacementValidatesDuplicatesAndUnknownGroups(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	user := client.Create(factories.User)
	adminClient := client.ActingAs(&admin)
	adminClient.PostJSON("/admin/groups", map[string]any{"name": "release"}).AssertRedirect("/admin/groups")
	group, err := model.Query[models.Group]().First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/admin/users/%d/groups", user.ID)
	adminClient.PutJSON(path, map[string]any{"group_ids": []int64{group.ID, group.ID}}).
		AssertUnprocessable().AssertInvalid("group_ids.0", "group_ids.1")
	adminClient.PutJSON(path, map[string]any{"group_ids": []int64{group.ID + 9000}}).
		AssertUnprocessable().AssertInvalid("group_ids.0")
	client.AssertDatabaseCount("group_memberships", 0)
}

func TestGroupRuleReplacementRejectsInvalidRulesWithoutChangingActivePolicy(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	adminClient := client.ActingAs(&admin)
	adminClient.PostJSON("/admin/groups", map[string]any{"name": "release"}).AssertRedirect("/admin/groups")
	group, err := model.Query[models.Group]().First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/admin/groups/%d/rules", group.ID)
	adminClient.PutJSON(path, map[string]any{
		"rules": []map[string]any{{"expression": "true", "actions": []string{"pull"}}},
	}).AssertRedirect("/admin/groups")
	adminClient.PutJSON(path, map[string]any{
		"rules": []map[string]any{{"expression": `principal_password == "secret"`, "actions": []string{"pull"}}},
	}).AssertUnprocessable().AssertInvalid("rules")
	rules, err := registry.GroupAuthorizationRules(client.Context(), group.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 1 || rules[0].Expression != "true" {
		t.Fatalf("invalid replacement changed policy: %+v", rules)
	}
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor": fmt.Sprintf("user:%d", admin.ID), "target": fmt.Sprintf("group:%d", group.ID),
		"event": "group_authorization_rules.updated", "outcome": "rejected",
	})
}

func TestGroupPreviewUsesSavedUserRulesBeforeDraftGroupRules(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	user := client.Create(factories.User)
	adminClient := client.ActingAs(&admin)

	adminClient.PostJSON("/admin/groups", map[string]any{"name": "release"}).AssertRedirect("/admin/groups")
	group, err := model.Query[models.Group]().First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	adminClient.PutJSON(fmt.Sprintf("/admin/users/%d/groups", user.ID), map[string]any{
		"group_ids": []int64{group.ID},
	}).AssertRedirect("/admin/groups")
	adminClient.PutJSON(fmt.Sprintf("/admin/users/%d/rules", user.ID), map[string]any{
		"rules": []map[string]any{{"expression": "true", "actions": []string{}}},
	}).AssertRedirect(fmt.Sprintf("/admin/users/%d/rules", user.ID))

	adminClient.PostJSON(fmt.Sprintf("/admin/groups/%d/rules/preview", group.ID), map[string]any{
		"user_id": user.ID,
		"rules": []map[string]any{{
			"expression": `principal_groups.exists(group, group == "release")`,
			"actions":    []string{"pull"},
		}},
		"resource_type": "repository", "resource_name": "team/app", "credential_kind": "pat",
	}).AssertOK().AssertJSONPath("matched", true).AssertJSONPath("actions", []string{}).AssertJSONPath("index", 0)
}

func TestGroupPreviewDoesNotApplyDraftRulesToUsersOutsideTheGroup(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	user := client.Create(factories.User)
	adminClient := client.ActingAs(&admin)

	adminClient.PostJSON("/admin/groups", map[string]any{"name": "release"}).AssertRedirect("/admin/groups")
	group, err := model.Query[models.Group]().First(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	adminClient.PostJSON(fmt.Sprintf("/admin/groups/%d/rules/preview", group.ID), map[string]any{
		"user_id": user.ID,
		"rules": []map[string]any{{
			"expression": "true",
			"actions":    []string{"pull"},
		}},
		"resource_type": "repository", "resource_name": "team/app", "credential_kind": "pat",
	}).AssertOK().AssertJSONPath("matched", false).AssertJSONPath("actions", []string{}).AssertJSONPath("index", -1)
}

func TestGuestsCannotReachGroupAdministrationOrPreviewEndpoints(t *testing.T) {
	client := tests.New(t)
	client.Get("/admin/groups").AssertRedirect("/login")
	client.PostJSON("/admin/groups", map[string]any{"name": "release"}).AssertUnauthorized()
	client.PutJSON("/admin/groups/1", map[string]any{"name": "changed"}).AssertUnauthorized()
	client.DeleteJSON("/admin/groups/1", nil).AssertUnauthorized()
	client.PutJSON("/admin/groups/1/rules", map[string]any{"rules": []any{}}).AssertUnauthorized()
	client.PostJSON("/admin/groups/1/rules/preview", map[string]any{}).AssertUnauthorized()
	client.PutJSON("/admin/users/1/groups", map[string]any{"group_ids": []int64{}}).AssertUnauthorized()
}

func TestAdministratorsCanRenameAndDeleteGroupsWithDependentState(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	user := client.Create(factories.User)
	adminClient := client.ActingAs(&admin)
	adminClient.PostJSON("/admin/groups", map[string]any{"name": "release"}).AssertRedirect("/admin/groups")
	group, err := model.Query[models.Group]().First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	rulesByGroup, err := registry.GroupAuthorizationRulesForGroups(client.Context(), []int64{group.ID})
	if err != nil {
		t.Fatal(err)
	}
	if rulesByGroup[group.ID] == nil || len(rulesByGroup[group.ID]) != 0 {
		t.Fatalf("group without rules should have an empty rule slice, got %#v", rulesByGroup[group.ID])
	}
	adminClient.PutJSON(fmt.Sprintf("/admin/groups/%d", group.ID), map[string]any{"name": "production"}).AssertRedirect("/admin/groups")
	client.AssertDatabaseHas("groups", db.Values{"id": group.ID, "name": "production"})
	adminClient.PutJSON(fmt.Sprintf("/admin/users/%d/groups", user.ID), map[string]any{"group_ids": []int64{group.ID}}).AssertRedirect("/admin/groups")
	adminClient.PutJSON(fmt.Sprintf("/admin/groups/%d/rules", group.ID), map[string]any{"rules": []any{}}).AssertRedirect("/admin/groups")
	adminClient.Delete(fmt.Sprintf("/admin/groups/%d", group.ID)).AssertRedirect("/admin/groups")
	client.AssertDatabaseMissing("groups", db.Values{"id": group.ID})
	client.AssertDatabaseCount("group_memberships", 0)
	client.AssertDatabaseCount("group_authorization_rules", 0)
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor": fmt.Sprintf("user:%d", admin.ID), "target": fmt.Sprintf("group:%d", group.ID), "event": "groups.deleted", "outcome": "success",
	})
}
