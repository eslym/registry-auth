package websessions

import (
	"app/actions"
	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

func Create(*web.Request) *web.Response { return inertia.Render("Auth/Login") }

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

func Store(r *web.Request) *web.Response {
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
	inertia.ClearHistory(r)
	inertia.Flash(r, "notification", "Signed in successfully.")
	return web.Redirect("/dashboard")
}

func Destroy(r *web.Request) *web.Response {
	if err := auth.Logout(r); err != nil {
		return web.Fail(err)
	}
	inertia.ClearHistory(r)
	inertia.Flash(r, "notification", "You have been signed out.")
	return web.Redirect("/login")
}
