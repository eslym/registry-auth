package websessions

import (
	"app/actions"
	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/web"
)

func Create(*web.Request) *web.Response { return inertia.Render("Auth/Login") }

func Store(r *web.Request) *web.Response {
	input, err := r.Bind[actions.ProtocolMessage]()
	if err != nil {
		return web.Invalid("email", "Unable to sign in. Check your credentials and try again.")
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
