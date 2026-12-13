package feature_test

import (
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"github.com/eslym/registry-auth/app/models"
	"github.com/eslym/registry-auth/database/factories"
	"github.com/eslym/registry-auth/tests"
)

func TestAdministratorsProvisionUsersAndOrdinaryUsersCannotManageAccounts(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	ordinary := client.Create(factories.User)

	client.Get("/admin/users").AssertRedirect("/login")
	client.ActingAs(&ordinary).Get("/admin/users").AssertForbidden()
	client.ActingAs(&ordinary).Post("/admin/users", url.Values{
		"name": {"New User"}, "email": {"new@example.test"}, "administrator": {"true"},
	}).AssertForbidden()
	client.Post("/admin/users", url.Values{
		"name": {"New User"}, "email": {"new@example.test"}, "administrator": {"true"},
	}).AssertRedirect("/login")
	ordinaryClient := client.ActingAs(&ordinary)
	ordinaryClient.Put("/admin/users/"+strconv.FormatInt(admin.ID, 10), url.Values{
		"name": {admin.Name}, "email": {admin.Email}, "administrator": {"false"}, "disabled": {"true"},
	}).AssertForbidden()
	ordinaryClient.Delete("/admin/users/" + strconv.FormatInt(admin.ID, 10)).AssertForbidden()
	ordinaryClient.Post("/admin/users/"+strconv.FormatInt(admin.ID, 10)+"/invitations", url.Values{}).AssertForbidden()
	client.AssertDatabaseMissing("users", db.Values{"email": "new@example.test"})

	adminClient := client.ActingAs(&admin)
	adminClient.From("/admin/users").Post("/admin/users", url.Values{
		"name": {"New User"}, "email": {"new@example.test"}, "administrator": {"false"},
	}).AssertRedirectContains("/admin/users?created=").AssertOK().AssertSee("New User")

	client.AssertDatabaseHas("users", db.Values{
		"name": "New User", "email": "new@example.test", "administrator": false, "disabled": false,
	})
	client.AssertDatabaseCount("enrollment_invitations", 1)
	created, err := model.Query[models.User]().WhereEq("email", "new@example.test").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range []string{"user.created", "invitation.issued"} {
		client.AssertDatabaseHas("security_audit_events", db.Values{
			"actor": "", "actor_type": "user", "actor_id": admin.ID,
			"target": "", "target_type": "user", "target_id": created.ID,
			"event": event, "outcome": "success",
		})
	}
}

func TestConcurrentAdministrationCannotRemoveEveryEnabledAdministrator(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		first  string
		second string
	}{
		{name: "two demotions", first: "demote", second: "demote"},
		{name: "disable and delete", first: "disable", second: "delete"},
		{name: "demote and delete", first: "demote", second: "delete"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			// Concurrent requests need independent transactions, not a shared test rollback.
			client := newHTTPSApplication(t).clock
			first := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
			second := client.Create(factories.User, func(user *models.User) { user.Administrator = true })

			// Release both requests together without forcing authorization or transaction overlap.
			start := make(chan struct{})
			var responses [2]*webtest.Response
			var requests sync.WaitGroup
			requests.Add(2)
			go func() {
				defer requests.Done()
				<-start
				responses[0] = changeAdministrator(client.ActingAs(&first), &second, scenario.first)
			}()
			go func() {
				defer requests.Done()
				<-start
				responses[1] = changeAdministrator(client.ActingAs(&second), &first, scenario.second)
			}()
			close(start)
			requests.Wait()

			succeeded := 0
			for _, response := range responses {
				switch response.Status {
				case http.StatusFound:
					response.AssertRedirect("/admin/users")
					succeeded++
				case http.StatusUnprocessableEntity:
					response.AssertInvalid("general")
				case http.StatusForbidden, http.StatusUnauthorized:
					// The other request may have already removed this actor's access.
				default:
					t.Errorf("unexpected administration response: %d", response.Status)
				}
			}
			if succeeded != 1 {
				t.Errorf("expected one successful change, got responses %d and %d", responses[0].Status, responses[1].Status)
			}

			enabledAdministrators, err := model.Query[models.User]().
				WhereEq("administrator", true).WhereEq("disabled", false).Count(client.Context())
			if err != nil {
				t.Fatal(err)
			}
			if enabledAdministrators != 1 {
				t.Fatalf("expected one enabled administrator after concurrent changes, got %d", enabledAdministrators)
			}
		})
	}
}

func changeAdministrator(client *laraveltest.Client, target *models.User, operation string) *webtest.Response {
	path := "/admin/users/" + strconv.FormatInt(target.ID, 10)
	client = client.WithoutRedirects()
	switch operation {
	case "delete":
		return client.DeleteJSON(path)
	case "disable", "demote":
		return client.PutJSON(path, map[string]any{
			"name": target.Name, "email": target.Email,
			"administrator": operation == "disable", "disabled": operation == "disable",
		})
	default:
		panic("unknown administrator change: " + operation)
	}
}

func TestEnrollmentInvitationsAreOneTimeAndRotateUnusedLinks(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	user := client.Create(factories.User)
	adminClient := client.ActingAs(&admin)

	adminClient.Get("/admin/users").
		AssertOK().
		AssertInertia("Users/Index").
		AssertPropMissing("users.0.password").
		AssertPropMissing("users.0.opaque_record")

	issue := func() string {
		t.Helper()
		response := adminClient.From("/admin/users").Post("/admin/users/"+strconv.FormatInt(user.ID, 10)+"/invitations", url.Values{}).
			AssertRedirect("/admin/users").AssertOK()
		return invitationToken(t, response.Prop[string]("invitationUrl"))
	}
	first := map[string]string{"invitation": issue(), "value": registrationRequest}
	client.PostJSON("/enroll/begin", first).AssertOK()
	second := map[string]string{"invitation": issue(), "value": registrationRequest}
	client.AssertDatabaseCount("security_audit_events", 2)
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor_type": "user", "actor_id": admin.ID, "target_type": "user", "target_id": user.ID,
		"event": "invitation.issued", "outcome": "success",
	})
	client.PostJSON("/enroll/begin", first).AssertUnprocessable().AssertInvalid("invitation")
	client.PostJSON("/enroll/begin", second).AssertOK()
}

func TestDisabledUsersCannotReceiveEnrollmentInvitations(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	user := client.Create(factories.User, func(user *models.User) { user.Disabled = true })

	client.ActingAs(&admin).From("/admin/users").
		Post("/admin/users/"+strconv.FormatInt(user.ID, 10)+"/invitations", url.Values{}).
		AssertRedirectBackWithErrors("general")

	client.AssertDatabaseCount("enrollment_invitations", 0)
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor_type": "user", "actor_id": admin.ID, "target_type": "user", "target_id": user.ID,
		"event": "invitation.issued", "outcome": "rejected_disabled_account",
	})
}

func TestUserAdministrationProtectsLastEnabledAdministrator(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	adminClient := client.ActingAs(&admin)

	adminClient.From("/admin/users").Put("/admin/users/"+strconv.FormatInt(admin.ID, 10), url.Values{
		"name": {admin.Name}, "email": {admin.Email}, "administrator": {"true"}, "disabled": {"true"},
	}).AssertRedirectBackWithErrors("general")
	client.AssertDatabaseHas("users", db.Values{"id": admin.ID, "disabled": false, "administrator": true})

	adminClient.From("/admin/users").Delete("/admin/users/" + strconv.FormatInt(admin.ID, 10)).
		AssertRedirectBack()
	client.AssertModelExists(&admin)
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor_type": "user", "actor_id": admin.ID, "target_type": "user", "target_id": admin.ID,
		"event": "user.disabled", "outcome": "rejected_last_administrator",
	})
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor_type": "user", "actor_id": admin.ID, "target_type": "user", "target_id": admin.ID,
		"event": "user.deleted", "outcome": "rejected_last_administrator",
	})
}

func TestUserEmailChangesKeepAuditTargetIdentifiable(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	user := client.Create(factories.User)
	newEmail := "renamed@example.test"

	client.ActingAs(&admin).From("/admin/users").Put("/admin/users/"+strconv.FormatInt(user.ID, 10), url.Values{
		"name": {user.Name}, "email": {newEmail}, "administrator": {"false"}, "disabled": {"false"},
	}).AssertRedirect("/admin/users").AssertOK()

	client.AssertDatabaseHas("users", db.Values{"id": user.ID, "email": newEmail})
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor_type": "user", "actor_id": admin.ID, "target_type": "user", "target_id": user.ID,
		"event": "user.updated", "outcome": "success",
	})

	client.ActingAs(&admin).Delete("/admin/users/" + strconv.FormatInt(user.ID, 10)).AssertRedirect("/admin/users")
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor_type": "user", "actor_id": admin.ID, "target_type": "user", "target_id": user.ID,
		"event": "user.deleted", "outcome": "success",
	})
}
