package feature_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/model"

	"github.com/eslym/registry-auth/app/models"
	"github.com/eslym/registry-auth/database/factories"
	"github.com/eslym/registry-auth/tests"
)

func TestOnlyAdministratorsCanInspectSecretFreeSecurityAuditHistory(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	ordinary := client.Create(factories.User)

	for _, event := range []models.SecurityAuditEvent{
		{Actor: admin.Email, Target: "new@example.test", Event: "invitation.issued", Outcome: "success", OccurredAt: 1_800_000_000},
		{Actor: "browser", Target: "unknown", Event: "login", Outcome: "rejected", OccurredAt: 1_800_000_001},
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
		Actor: fmt.Sprintf("user:%d", admin.ID), Target: fmt.Sprintf("user:%d", target.ID),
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

func TestAuditHistoryDistinguishesLegacyIDsFromResourceNames(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	group := models.Group{Name: "Developers"}
	if err := model.Create(client.Context(), &group); err != nil {
		t.Fatal(err)
	}
	actor := fmt.Sprint(admin.ID)
	tag := "user:" + actor
	for _, event := range []models.SecurityAuditEvent{
		{Actor: "local-operator", Target: tag, Event: "account.recovery.local", Outcome: "rejected"},
		{Actor: actor, Target: tag + " (former@example.test)", Event: "user.updated"},
		{Actor: actor, Target: fmt.Sprint(group.ID), Event: "groups.updated"},
		{Actor: actor, Target: actor, Event: "group_memberships.updated"},
		{Actor: "previous@example.test", Target: tag, Event: "repository.tag.deleted"},
		{Actor: actor, Target: fmt.Sprintf("group:%d", group.ID), Event: "group_authorization_rules.updated"},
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
		AssertProp("events.4.target", admin.Email).
		AssertProp("events.5.actor", "Local operator").
		AssertProp("events.5.target", tag)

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
			Actor: "administrator", Target: fmt.Sprintf("target-%02d", i),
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
	if strings.Contains(page.Body, invitation) || strings.Contains(page.Body, strings.TrimPrefix(invitation, "https://registry.test/enroll#")) {
		t.Fatal("audit history exposed an enrollment invitation")
	}
	page.AssertProp("events.0.event", "invitation.issued").
		AssertPropMissing("events.0.secret").
		AssertPropMissing("events.0.password").
		AssertPropMissing("events.0.opaque_record")
}
