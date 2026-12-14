package auth

import (
	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/eslym/registry-auth/app/actions"
	"github.com/eslym/registry-auth/app/events"
	"github.com/eslym/registry-auth/app/utils/toast"
)

type StartLoginInput struct {
	Email string `json:"email"`
	Value string `json:"value"`
}

func ShowLogin(*web.Request) *web.Response { return inertia.Render("Auth/Login") }

type LoginInput struct {
	Value string `json:"value"`
	Tx    string `json:"tx"`
}

func (f *LoginInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Value, rule.Required, rule.Max(2048)),
		rule.Field(&f.Tx, rule.Required, rule.Max(64)),
	)
}

func FinishLogin(r *web.Request) *web.Response {
	input, err := r.Validate[LoginInput]()
	if err != nil {
		return web.Fail(err)
	}
	user, err := actions.FinishLogin(r, input.Tx, input.Value, r.Session().ID())
	if err != nil {
		return web.Invalid("email", "Unable to sign in. Check your credentials and try again.")
	}
	if err := auth.Login(r, user, false); err != nil {
		return web.Fail(err)
	}
	r.Session().Put("opaque_confirmed_user", user.ID)
	r.Session().Put("opaque_confirmed_at", date.Now(r).Unix())
	r.Session().Put("opaque_auth_generation", user.AuthGeneration)

	inertia.ClearHistory(r)

	toast.Success("Signed in successfully.").
		SetDescription("Welcome back! " + user.Name).
		Flash(r)

	return web.Redirect("/")
}

func Logout(r *web.Request) *web.Response {
	if err := auth.Logout(r); err != nil {
		return web.Fail(err)
	}
	inertia.ClearHistory(r)

	toast.Success("Signed out successfully.").
		SetDescription("You have been signed out.").
		Flash(r)

	return web.Redirect("/login")
}

func (f *StartLoginInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(254)),
		rule.Field(&f.Value, rule.Required, rule.Max(2048)),
	)
}

func StartLogin(r *web.Request) *web.Response {
	input, err := r.Validate[StartLoginInput]()
	if err != nil {
		return web.Fail(err)
	}
	message, err := actions.LoginResponse(r, input.Email, input.Value, r.Session().ID(), events.Login)
	if err != nil {
		return web.Invalid("email", "Unable to sign in. Check your credentials and try again.")
	}
	return web.JSON(message)
}
