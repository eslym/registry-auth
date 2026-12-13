package feature_test

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/schema"

	"github.com/eslym/registry-auth/app/models"
	"github.com/eslym/registry-auth/database/factories"
	"github.com/eslym/registry-auth/database/migrations"
	"github.com/eslym/registry-auth/tests"
)

func TestInvalidLoginProofProducesOneRejection(t *testing.T) {
	client := tests.New(t)
	client.PostJSON("/login/finish", map[string]string{"tx": "expired", "value": "invalid"}).
		AssertUnprocessable().AssertInvalid("email")
	client.AssertDatabaseCount("security_audit_events", 1)
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor": "browser", "target": "unknown", "event": "login", "outcome": "rejected",
	})
}

func TestCredentialConfirmationRejectionIsNotALogin(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	client.ActingAs(&user).PostJSON("/profile/password/confirm/finish", map[string]string{
		"tx": "expired", "value": "invalid",
	}).AssertUnprocessable().AssertInvalid("value")
	client.AssertDatabaseCount("security_audit_events", 1)
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor": "browser", "target_type": "user", "target_id": user.ID,
		"event": "credential.confirmed", "outcome": "rejected",
	})
}

func TestGroupWriteFailureIsNotAPolicyRejection(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	group := models.Group{Name: "Developers"}
	if err := model.Create(client.Context(), &group); err != nil {
		t.Fatal(err)
	}
	if err := schema.Drop(client.Context(), "group_authorization_rules"); err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&admin).PutJSON(fmt.Sprintf("/admin/groups/%d/rules", group.ID), map[string]any{
		"rules": []map[string]any{{"expression": "true", "actions": []string{"pull"}}},
	}).AssertStatus(500)
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"event": "group_authorization_rules.updated", "outcome": "failure", "target_id": group.ID,
	})
}

func TestUserCreationRollsBackWhenAuditCannotBeRecorded(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	if err := schema.Drop(client.Context(), "security_audit_events"); err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&admin).Post("/admin/users", url.Values{
		"name": {"Unrecorded"}, "email": {"unrecorded@example.test"},
	}).AssertStatus(500)
	client.AssertDatabaseMissing("users", db.Values{"email": "unrecorded@example.test"})
	client.AssertDatabaseCount("enrollment_invitations", 0)
}

func TestOnlyAdministratorsCanInspectSecretFreeSecurityAuditHistory(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	ordinary := client.Create(factories.User)

	for _, event := range []models.SecurityAuditEvent{
		{ActorLiteral: admin.Email, TargetLiteral: "new@example.test", Event: "invitation.issued", Outcome: "success", OccurredAt: 1_800_000_000},
		{ActorLiteral: "browser", TargetLiteral: "unknown", Event: "login", Outcome: "rejected", OccurredAt: 1_800_000_001},
	} {
		if err := model.Create(client.Context(), &event); err != nil {
			t.Fatal(err)
		}
	}

	client.Get("/admin/audit").AssertRedirect("/login")
	client.ActingAs(&ordinary).Get("/admin/audit").AssertForbidden()
	client.ActingAs(&admin).Get("/admin/audit").
		AssertOK().
		AssertInertia("Audit/Index").
		AssertProp("events.0.actor", "browser").
		AssertProp("events.0.target", "unknown").
		AssertProp("events.0.event", "login").
		AssertProp("events.0.outcome", "rejected").
		AssertProp("events.0.occurred_at", 1_800_000_001).
		AssertProp("events.1.event", "invitation.issued").
		AssertPropMissing("events.0.password").
		AssertPropMissing("events.0.token").
		AssertPropMissing("events.0.payload")
}

func TestAuditHistoryFollowsUserIDsAcrossEmailChangesAndDeletion(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	target := client.Create(factories.User)
	event := models.SecurityAuditEvent{
		ActorType: new("user"), ActorID: &admin.ID, TargetType: new("user"), TargetID: &target.ID,
		Event: "user.updated", Outcome: "success", OccurredAt: 1_800_000_000,
	}
	if err := model.Create(client.Context(), &event); err != nil {
		t.Fatal(err)
	}
	target.Email = "changed@example.test"
	if err := model.Save(client.Context(), &target); err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&admin).Get("/admin/audit").AssertOK().
		AssertProp("events.0.actor", admin.Email).
		AssertProp("events.0.target", target.Email)

	if err := model.Delete(client.Context(), &target); err != nil {
		t.Fatal(err)
	}
	client.Create(factories.User, func(user *models.User) { user.Email = target.Email })
	client.ActingAs(&admin).Get("/admin/audit").AssertOK().
		AssertProp("events.0.target", fmt.Sprintf("User #%d", target.ID))
}

func TestAuditUpgradeKeepsLegacyIDsAndLiteralTargetsDistinct(t *testing.T) {
	conn := openRegistryFixture(t, filepath.Join(t.TempDir(), "history.sqlite"))
	ctx := conn.Context(t.Context())
	var previous []db.Migration
	for _, migration := range migrations.All {
		if migration.Name == "2026_12_13_000001_add_audit_subjects" {
			break
		}
		previous = append(previous, migration)
	}
	if _, err := (db.Migrator{DB: conn, Migrations: previous}).Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	for event, target := range map[string]string{
		"user.updated": "user:42 (former@example.test)", "groups.updated": "42",
		"group_memberships.updated": "42", "repository.tag.deleted": "user:42",
		"invitation.issued": "former@example.test", "pat.created": "42",
	} {
		if err := db.Table("security_audit_events").Insert(ctx, db.Values{
			"actor": "17", "target": target, "event": event, "outcome": "success", "occurred_at": 100,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := (db.Migrator{DB: conn, Migrations: migrations.All}).Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := model.Query[models.SecurityAuditEvent]().Get(ctx)
	if err != nil || len(rows) != 6 {
		t.Fatalf("upgrade returned %d events: %v", len(rows), err)
	}
	want := map[string]string{
		"user.updated": "User #42", "groups.updated": "Group #42",
		"group_memberships.updated": "User #42", "repository.tag.deleted": "user:42",
		"invitation.issued": "former@example.test", "pat.created": "42",
	}
	for _, row := range rows {
		if row.Event == "user.updated" && row.TargetLiteral != "user:42 (former@example.test)" {
			t.Error("upgrade discarded the original user update target")
		}
		if row.ActorLabel() != "User #17" || row.TargetLabel() != want[row.Event] {
			t.Errorf("%s: got %q -> %q", row.Event, row.ActorLabel(), row.TargetLabel())
		}
	}
}

func TestAuditHistoryDistinguishesModelReferencesFromResourceNames(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	group := models.Group{Name: "Developers"}
	if err := model.Create(client.Context(), &group); err != nil {
		t.Fatal(err)
	}
	tag := fmt.Sprintf("user:%d", admin.ID)
	for _, event := range []models.SecurityAuditEvent{
		{ActorLiteral: "local-operator", TargetLiteral: tag, Event: "account.recovery.local", Outcome: "rejected"},
		{TargetType: new("group"), TargetID: &group.ID, Event: "groups.updated"},
		{TargetType: new("user"), TargetID: &admin.ID, Event: "group_memberships.updated"},
		{ActorLiteral: "previous@example.test", TargetLiteral: tag, Event: "repository.tag.deleted"},
		{ActorType: new("user"), ActorID: &admin.ID, TargetType: new("group"), TargetID: &group.ID, Event: "group_authorization_rules.updated"},
	} {
		if err := model.Create(client.Context(), &event); err != nil {
			t.Fatal(err)
		}
	}
	client.ActingAs(&admin).Get("/admin/audit").AssertOK().
		AssertProp("events.0.actor", admin.Email).
		AssertProp("events.0.target", group.Name).
		AssertProp("events.1.actor", "previous@example.test").
		AssertProp("events.1.target", tag).
		AssertProp("events.2.target", admin.Email).
		AssertProp("events.3.target", group.Name).
		AssertProp("events.4.actor", "Local operator").
		AssertProp("events.4.target", tag)

	group.Name = "Maintainers"
	if err := model.Save(client.Context(), &group); err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&admin).Get("/admin/audit").AssertOK().
		AssertProp("events.0.target", "Maintainers")
	if err := model.Delete(client.Context(), &group); err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&admin).Get("/admin/audit").AssertOK().
		AssertProp("events.0.target", fmt.Sprintf("Group #%d", group.ID)).
		AssertProp("events.3.target", fmt.Sprintf("Group #%d", group.ID))
}

func TestAdministratorsCanPageThroughAuditHistory(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	for i := 1; i <= 51; i++ {
		event := models.SecurityAuditEvent{
			ActorLiteral: "administrator", TargetLiteral: fmt.Sprintf("target-%02d", i),
			Event: "user.updated", Outcome: "success", OccurredAt: int64(i),
		}
		if err := model.Create(client.Context(), &event); err != nil {
			t.Fatal(err)
		}
	}

	firstPage := client.ActingAs(&admin).Get("/admin/audit").AssertOK().AssertInertia("Audit/Index")
	firstPage.AssertProp("events.0.target", "target-51")
	if firstPage.Prop[string]("nextURL") == "" {
		t.Fatal("the first audit page should link to older events")
	}

	secondPage := client.ActingAs(&admin).Get("/admin/audit?page=2").AssertOK().AssertInertia("Audit/Index")
	secondPage.AssertProp("events.0.target", "target-01")
	if secondPage.Prop[string]("previousURL") == "" || secondPage.Prop[string]("nextURL") != "" {
		t.Fatal("the last audit page should link back but not forward")
	}
}

func TestAuditHistoryDoesNotExposeEnrollmentInvitation(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })

	response := client.ActingAs(&admin).From("/admin/users").Post("/admin/users", url.Values{
		"name": {"Invited account"}, "email": {"invited@example.test"},
	}).AssertRedirectContains("/admin/users?created=")
	invitation := response.Prop[string]("invitationUrl")
	if invitation == "" {
		t.Fatal("expected the invitation to be shown once on the user administration page")
	}

	page := client.ActingAs(&admin).Get("/admin/audit").AssertOK().AssertInertia("Audit/Index")
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor_id": admin.ID, "actor_type": "user", "actor": "", "target_type": "user", "target": "",
		"event": "invitation.issued",
	})
	page.AssertProp("events.0.actor", admin.Email).AssertProp("events.0.target", "invited@example.test").
		AssertPropMissing("events.0.actor_id").AssertPropMissing("events.0.target_type")
	if strings.Contains(page.Body, invitation) || strings.Contains(page.Body, strings.TrimPrefix(invitation, "https://registry.test/enroll#")) {
		t.Fatal("audit history exposed an enrollment invitation")
	}
	page.AssertProp("events.0.event", "invitation.issued").
		AssertPropMissing("events.0.secret").
		AssertPropMissing("events.0.password").
		AssertPropMissing("events.0.opaque_record")
}
