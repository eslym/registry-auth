package feature_test

import (
	"net/url"
	"strconv"
	"sync"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/tests"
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
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor": admin.Email, "target": "new@example.test", "event": "user.created", "outcome": "success",
	})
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
			client := tests.New(t)
			first := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
			second := client.Create(factories.User, func(user *models.User) { user.Administrator = true })

			start := make(chan struct{})
			var requests sync.WaitGroup
			requests.Add(2)
			go func() {
				defer requests.Done()
				<-start
				changeAdministrator(client.ActingAs(&first), &second, scenario.first)
			}()
			go func() {
				defer requests.Done()
				<-start
				changeAdministrator(client.ActingAs(&second), &first, scenario.second)
			}()
			close(start)
			requests.Wait()

			enabledAdministrators, err := model.Query[models.User]().
				WhereEq("administrator", true).WhereEq("disabled", false).Count(client.Context())
			if err != nil {
				t.Fatal(err)
			}
			if enabledAdministrators < 1 {
				t.Fatal("concurrent account changes removed every enabled administrator")
			}
		})
	}
}

func changeAdministrator(client *laraveltest.Client, target *models.User, operation string) {
	path := "/admin/users/" + strconv.FormatInt(target.ID, 10)
	switch operation {
	case "demote":
		client.From("/admin/users").Put(path, url.Values{
			"name": {target.Name}, "email": {target.Email}, "administrator": {"false"}, "disabled": {"false"},
		})
	case "disable":
		client.From("/admin/users").Put(path, url.Values{
			"name": {target.Name}, "email": {target.Email}, "administrator": {"true"}, "disabled": {"true"},
		})
	case "delete":
		client.From("/admin/users").Delete(path)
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

	adminClient.From("/admin/users").Post("/admin/users/"+strconv.FormatInt(user.ID, 10)+"/invitations", url.Values{}).
		AssertRedirect("/admin/users").AssertOK()
	invitations, err := model.Query[models.EnrollmentInvitation]().
		WhereEq("user_id", user.ID).Get(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(invitations) != 1 || invitations[0].ConsumedAt != nil {
		t.Fatalf("first invitation should remain usable until replaced: %+v", invitations)
	}

	adminClient.From("/admin/users").Post("/admin/users/"+strconv.FormatInt(user.ID, 10)+"/invitations", url.Values{}).
		AssertRedirect("/admin/users").AssertOK()
	invitations, err = model.Query[models.EnrollmentInvitation]().
		WhereEq("user_id", user.ID).Get(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	consumed := 0
	active := 0
	for _, invitation := range invitations {
		if invitation.ConsumedAt == nil {
			active++
		} else {
			consumed++
		}
	}
	if len(invitations) != 2 || consumed != 1 || active != 1 {
		t.Fatalf("reissued invitation should invalidate the previous link: %+v", invitations)
	}
	client.AssertDatabaseCount("security_audit_events", 2)
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor": admin.Email, "target": user.Email, "event": "invitation.issued", "outcome": "success",
	})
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
		"actor": admin.Email, "target": user.Email, "event": "invitation.issued", "outcome": "rejected_disabled_account",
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
		"actor": admin.Email, "target": "user:" + strconv.FormatInt(admin.ID, 10) + " (" + admin.Email + ")",
		"event": "user.disabled", "outcome": "rejected_last_administrator",
	})
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor": admin.Email, "target": admin.Email, "event": "user.deleted", "outcome": "rejected_last_administrator",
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
		"actor": admin.Email, "target": "user:" + strconv.FormatInt(user.ID, 10) + " (" + newEmail + ")",
		"event": "user.updated", "outcome": "success",
	})
}
