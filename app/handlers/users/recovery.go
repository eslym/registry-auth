package users

import (
	"errors"
	"fmt"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"github.com/eslym/registry-auth/app/actions"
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
		if auditErr := actions.AuditAuthentication(r, models.AuditUser(actor.ID), models.AuditUser(target.ID), "account.recovery.invitation_issued", "rejected_unauthorized"); auditErr != nil {
			return web.Fail(fmt.Errorf("record rejected recovery invitation: %w", auditErr))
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
