package users

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/eslym/registry-auth/app/actions"
	"github.com/eslym/registry-auth/app/models"
	"github.com/eslym/registry-auth/app/services"
)

var errLastEnabledAdministrator = errors.New("the last enabled administrator cannot be removed")

type UserData struct {
	ID            int64  `json:"id"`
	Name          string `json:"name"`
	Email         string `json:"email"`
	Administrator bool   `json:"administrator"`
	Disabled      bool   `json:"disabled"`
	CreatedAt     string `json:"created_at"`
	Enrolled      bool   `json:"enrolled"`
}

func Index(r *web.Request) *web.Response {
	actor := models.CurrentUser(r)
	if err := auth.Authorize(r, models.AdministerUsers()); err != nil {
		return web.Fail(err)
	}
	records, err := model.Query[models.User]().OrderBy("name").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	users := make([]UserData, 0, len(records))
	for _, record := range records {
		users = append(users, userData(record))
	}
	props := inertia.Props{"users": users, "currentUser": map[string]any{
		"id": actor.ID, "name": actor.Name, "email": actor.Email, "administrator": actor.Administrator,
	}}
	if invitation, ok := r.Session().Pull[string]("invitation_url"); ok {
		props["invitationUrl"] = invitation
	}
	if invitation, ok := r.Session().Pull[string]("recovery_invitation_url"); ok {
		props["recoveryInvitationUrl"] = invitation
	}
	return inertia.Render("Users/Index", props)
}

type StoreUser struct {
	Name          string `json:"name"`
	Email         string `json:"email" transform:"lowercase"`
	Administrator bool   `json:"administrator"`
}

func (f *StoreUser) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(254), model.Unique[models.User]()),
	)
}

func Store(r *web.Request) *web.Response {
	actor, denied := authorize(r)
	if denied != nil {
		return denied
	}
	form, err := r.Validate[StoreUser]()
	if err != nil {
		return web.Fail(err)
	}
	var created models.User
	var token string
	err = db.Transaction(r, func(ctx context.Context) error {
		created = models.User{
			Name: form.Name, Email: form.Email,
			Password: actions.NewOpaqueOnlyPassword(), Administrator: form.Administrator,
		}
		if err := model.Create(ctx, &created); err != nil {
			return err
		}
		var err error
		token, err = actions.NewEnrollmentInvitation(ctx, created.ID, services.From(ctx).InvitationLifetime)
		if err != nil {
			return err
		}
		if err := actions.AuditAuthentication(ctx, actor.Email, created.Email, "user.created", "success"); err != nil {
			return err
		}
		return actions.AuditAuthentication(ctx, actor.Email, created.Email, "invitation.issued", "success")
	})
	if err != nil {
		return web.Fail(err)
	}
	r.Session().Flash("invitation_url", enrollmentURL(services.From(r).RegistryConfig.ExternalURL, token))
	inertia.Flash(r, "notification", "User created. Copy the enrollment invitation before leaving this page.")
	return web.Redirect("/admin/users?created=" + url.QueryEscape(fmt.Sprint(created.ID)))
}

type UpdateUser struct {
	Name          string `json:"name"`
	Email         string `json:"email" transform:"lowercase"`
	Administrator bool   `json:"administrator"`
	Disabled      bool   `json:"disabled"`
}

func (f *UpdateUser) Rules(r *web.Request) (validation.Rules, error) {
	target, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return validation.Rules{}, err
	}
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(254), model.Unique[models.User]().Ignore(target)),
	), nil
}

func Update(r *web.Request) *web.Response {
	actor, denied := authorize(r)
	if denied != nil {
		return denied
	}
	target, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[UpdateUser]()
	if err != nil {
		return web.Fail(err)
	}
	previousTarget := ""
	event := ""
	err = db.TransactionWithAttempts(r, 3, func(ctx context.Context) error {
		current, err := model.Find[models.User](ctx, target.ID)
		if err != nil {
			return err
		}
		previousTarget = fmt.Sprintf("user:%d (%s)", current.ID, current.Email)
		event = "user.updated"
		if !current.Disabled && form.Disabled {
			event = "user.disabled"
		}
		if current.Administrator && !form.Administrator && event != "user.disabled" {
			event = "user.demoted"
		}
		if err := ensureLastEnabledAdministratorRemains(ctx, current, form.Administrator && !form.Disabled); err != nil {
			return err
		}
		if current.Email != form.Email {
			if _, err := model.Query[models.RegistryPersonalAccessToken]().
				WhereEq("subject", current.Email).
				Update(ctx, db.Values{"subject": form.Email}); err != nil {
				return err
			}
			if _, err := model.Query[models.RegistryAccessToken]().
				WhereEq("subject", current.Email).
				Update(ctx, db.Values{"subject": form.Email}); err != nil {
				return err
			}
		}
		if err := model.Update(ctx, &current, db.Values{
			"name": form.Name, "email": form.Email,
			"administrator": form.Administrator, "disabled": form.Disabled,
		}); err != nil {
			return fmt.Errorf("update user: %w", err)
		}
		updatedTarget := fmt.Sprintf("user:%d (%s)", current.ID, form.Email)
		return actions.AuditAuthentication(ctx, actor.Email, updatedTarget, event, "success")
	})
	if errors.Is(err, errLastEnabledAdministrator) {
		if auditErr := actions.AuditAuthentication(r, actor.Email, previousTarget, event, "rejected_last_administrator"); auditErr != nil {
			return web.Fail(fmt.Errorf("record rejected user update: %w", auditErr))
		}
		return web.Invalid("general", "The last enabled administrator cannot be disabled or demoted.")
	}
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "notification", "User updated.")
	return web.Redirect("/admin/users")
}

func Destroy(r *web.Request) *web.Response {
	actor, denied := authorize(r)
	if denied != nil {
		return denied
	}
	target, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}
	deletionTarget := ""
	err = db.TransactionWithAttempts(r, 3, func(ctx context.Context) error {
		current, err := model.Find[models.User](ctx, target.ID)
		if err != nil {
			return err
		}
		deletionTarget = current.Email
		if err := ensureLastEnabledAdministratorRemains(ctx, current, false); err != nil {
			return err
		}
		if _, err := model.Query[models.EnrollmentInvitation]().WhereEq("user_id", current.ID).Delete(ctx); err != nil {
			return err
		}
		if _, err := model.Query[models.OpaqueLoginRequest]().WhereEq("user_id", current.ID).Delete(ctx); err != nil {
			return err
		}
		if _, err := model.Query[models.RegistryAccessToken]().WhereEq("subject", current.Email).Delete(ctx); err != nil {
			return err
		}
		if _, err := model.Query[models.RegistryPersonalAccessToken]().WhereEq("subject", current.Email).Delete(ctx); err != nil {
			return err
		}
		if err := model.Delete(ctx, &current); err != nil {
			return fmt.Errorf("delete user: %w", err)
		}
		return actions.AuditAuthentication(ctx, actor.Email, current.Email, "user.deleted", "success")
	})
	if errors.Is(err, errLastEnabledAdministrator) {
		if auditErr := actions.AuditAuthentication(r, actor.Email, deletionTarget, "user.deleted", "rejected_last_administrator"); auditErr != nil {
			return web.Fail(fmt.Errorf("record rejected user deletion: %w", auditErr))
		}
		return web.Invalid("general", "The last enabled administrator cannot be deleted.")
	}
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "notification", "User deleted.")
	return web.Redirect("/admin/users")
}

func authorize(r *web.Request) (*models.User, *web.Response) {
	actor := models.CurrentUser(r)
	if err := auth.Authorize(r, models.AdministerUsers()); err != nil {
		return nil, web.Fail(err)
	}
	return actor, nil
}

func ensureLastEnabledAdministratorRemains(ctx context.Context, current models.User, remainsEnabled bool) error {
	if !current.Administrator || current.Disabled || remainsEnabled {
		return nil
	}
	count, err := model.Query[models.User]().
		WhereEq("administrator", true).WhereEq("disabled", false).Count(ctx)
	if err != nil {
		return err
	}
	if count > 1 {
		return nil
	}
	return errLastEnabledAdministrator
}

func userData(user models.User) UserData {
	return UserData{
		ID: user.ID, Name: user.Name, Email: user.Email, Administrator: user.Administrator,
		Disabled: user.Disabled, CreatedAt: user.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
		Enrolled: user.OpaqueRecord != nil,
	}
}

func enrollmentURL(origin, token string) string {
	return strings.TrimRight(origin, "/") + "/enroll#" + token
}
