package enrollmentinvitations

import (
	"errors"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
	"app/services"
)

func Store(r *web.Request) *web.Response {
	actor := models.CurrentUser(r)
	if err := auth.Authorize(r, models.AdministerUsers()); err != nil {
		return web.Fail(err)
	}
	target, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}
	token, err := actions.IssueEnrollmentInvitation(r, actor, &target, services.From(r).InvitationLifetime)
	if errors.Is(err, actions.ErrUserAlreadyEnrolled) {
		return web.Invalid("general", "This account has already enrolled.")
	}
	if errors.Is(err, actions.ErrUserDisabled) {
		return web.Invalid("general", "Disabled accounts cannot receive enrollment invitations.")
	}
	if err != nil {
		return web.Fail(err)
	}
	r.Session().Flash("invitation_url", strings.TrimRight(services.From(r).RegistryConfig.ExternalURL, "/")+"/enroll#"+token)
	inertia.Flash(r, "notification", "Enrollment invitation issued. Copy it before leaving this page.")
	return web.Redirect("/users")
}
