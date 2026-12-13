package users

import (
	"errors"
	"fmt"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/event"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"github.com/eslym/registry-auth/app/actions"
	"github.com/eslym/registry-auth/app/events"
	"github.com/eslym/registry-auth/app/models"
	"github.com/eslym/registry-auth/app/services"
)

func Recover(r *web.Request) *web.Response {
	actor := models.CurrentUser(r)
	target, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.AdministerUsers()); err != nil {
		if err := event.Dispatch(r, events.RecoveryInvitation{AdministratorID: &actor.ID, UserID: target.ID, Outcome: events.RejectedUnauthorized}); err != nil {
			return web.Fail(fmt.Errorf("record rejected recovery invitation: %w", err))
		}
		return web.Fail(err)
	}
	token, err := actions.IssueRecoveryInvitation(r, actor, &target, services.From(r).InvitationLifetime)
	if errors.Is(err, actions.ErrRecoveryNotEligible) {
		return web.Invalid("general", "This account cannot be recovered.")
	}
	if err != nil {
		return web.Fail(err)
	}

	url := strings.TrimRight(services.From(r).RegistryConfig.ExternalURL, "/") + "/enroll#" + token
	r.Session().Flash("recovery_invitation_url", url)
	inertia.Flash(r, "notification", "Recovery invitation issued. Copy it before leaving this page.")
	return web.Redirect("/admin/users")
}
