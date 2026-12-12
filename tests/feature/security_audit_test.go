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
