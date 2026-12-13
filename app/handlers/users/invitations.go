package users

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"github.com/eslym/registry-auth/app/actions"
	"github.com/eslym/registry-auth/app/models"
	"github.com/eslym/registry-auth/app/services"
)

var (
	errUserAlreadyEnrolled = errors.New("this user has already established browser credentials")
	errUserDisabled        = errors.New("disabled accounts cannot be invited")
)

func Invite(r *web.Request) *web.Response {
	actor := models.CurrentUser(r)
	if err := auth.Authorize(r, models.AdministerUsers()); err != nil {
		return web.Fail(err)
	}
	target, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}
	service := services.From(r)
	var token string
	auditTarget := models.AuditUser(target.ID)
	err = db.TransactionWithAttempts(r, 3, func(ctx context.Context) error {
		current, err := model.Find[models.User](ctx, target.ID)
		if err != nil {
			return err
		}
		if current.Disabled {
			return errUserDisabled
		}
		if current.OpaqueRecord != nil {
			return errUserAlreadyEnrolled
		}
		now := date.Now(ctx).Unix()
		if _, err := model.Query[models.EnrollmentInvitation]().
			WhereEq("user_id", current.ID).WhereNull("consumed_at").
			Update(ctx, db.Values{"consumed_at": now}); err != nil {
			return err
		}
		token, err = actions.NewEnrollmentInvitation(ctx, current.ID, service.InvitationLifetime)
		if err != nil {
			return err
		}
		return actions.AuditAuthentication(ctx, models.AuditUser(actor.ID), auditTarget, "invitation.issued", "success")
	})
	if errors.Is(err, errUserAlreadyEnrolled) {
		if auditErr := actions.AuditAuthentication(r, models.AuditUser(actor.ID), auditTarget, "invitation.issued", "rejected_already_enrolled"); auditErr != nil {
			return web.Fail(fmt.Errorf("record rejected enrollment invitation: %w", auditErr))
		}
		return web.Invalid("general", "This account has already enrolled.")
	}
	if errors.Is(err, errUserDisabled) {
		if auditErr := actions.AuditAuthentication(r, models.AuditUser(actor.ID), auditTarget, "invitation.issued", "rejected_disabled_account"); auditErr != nil {
			return web.Fail(fmt.Errorf("record rejected enrollment invitation: %w", auditErr))
		}
		return web.Invalid("general", "Disabled accounts cannot receive enrollment invitations.")
	}
	if err != nil {
		return web.Fail(err)
	}
	r.Session().Flash("invitation_url", strings.TrimRight(service.RegistryConfig.ExternalURL, "/")+"/enroll#"+token)
	inertia.Flash(r, "notification", "Enrollment invitation issued. Copy it before leaving this page.")
	return web.Redirect("/admin/users")
}
