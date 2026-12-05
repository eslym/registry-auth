package users

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
	"app/services"
)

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
	if actor == nil || !actor.Administrator {
		return web.Abort(403)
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
	created, token, err := actions.CreateUser(r, actor, form.Name, form.Email, form.Administrator, services.From(r).InvitationLifetime)
	if err != nil {
		return web.Fail(err)
	}
	r.Session().Flash("invitation_url", enrollmentURL(services.From(r).RegistryConfig.ExternalURL, token))
	inertia.Flash(r, "notification", "User created. Copy the enrollment invitation before leaving this page.")
	return web.Redirect("/users?created=" + url.QueryEscape(fmt.Sprint(created.ID)))
}

type UpdateUser struct {
	Name          string `json:"name"`
	Email         string `json:"email" transform:"lowercase"`
	Administrator bool   `json:"administrator"`
	Disabled      bool   `json:"disabled"`
}

func (f *UpdateUser) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(254)),
	)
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
	conflict, err := model.Query[models.User]().WhereEq("email", form.Email).Where("id", "!=", target.ID).Count(r)
	if err != nil {
		return web.Fail(err)
	}
	if conflict > 0 {
		return web.Invalid("email", "That email address is already in use.")
	}
	err = actions.UpdateUser(r, actor, &target, form.Name, form.Email, form.Administrator, form.Disabled)
	if errors.Is(err, actions.ErrLastEnabledAdministrator) {
		return web.Invalid("general", "The last enabled administrator cannot be disabled or demoted.")
	}
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "notification", "User updated.")
	return web.Redirect("/users")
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
	err = actions.DeleteUser(r, actor, &target)
	if errors.Is(err, actions.ErrLastEnabledAdministrator) {
		return web.Invalid("general", "The last enabled administrator cannot be deleted.")
	}
	if err != nil {
		return web.Fail(err)
	}
	inertia.Flash(r, "notification", "User deleted.")
	return web.Redirect("/users")
}

func Invite(r *web.Request) *web.Response {
	actor, denied := authorize(r)
	if denied != nil {
		return denied
	}
	target, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}
	token, err := actions.IssueEnrollmentInvitation(r, actor, &target, services.From(r).InvitationLifetime)
	if errors.Is(err, actions.ErrUserAlreadyEnrolled) {
		return web.Invalid("general", "This account has already enrolled.")
	}
	if err != nil {
		return web.Fail(err)
	}
	r.Session().Flash("invitation_url", enrollmentURL(services.From(r).RegistryConfig.ExternalURL, token))
	inertia.Flash(r, "notification", "Enrollment invitation issued. Copy it before leaving this page.")
	return web.Redirect("/users")
}

func authorize(r *web.Request) (*models.User, *web.Response) {
	actor := models.CurrentUser(r)
	if actor == nil {
		return nil, web.Abort(401)
	}
	if !actor.Administrator {
		return nil, web.Abort(403)
	}
	return actor, nil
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
