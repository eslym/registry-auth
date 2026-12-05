package enrollments

import (
	"app/actions"
	"app/handlers/enrollmentrequests"
	"go.laravel.com/inertia"
	"go.laravel.com/web"
)

func Create(r *web.Request) *web.Response { return inertia.Render("Auth/Enroll") }

func Store(r *web.Request) *web.Response {
	input, err := r.Bind[enrollmentrequests.Input]()
	if err != nil {
		return web.Invalid("invitation", "This invitation could not be accepted.")
	}
	if err := actions.Enroll(r, input.Invitation, input.Value); err != nil {
		return web.Invalid("invitation", "This invitation is invalid, expired, or already used.")
	}
	inertia.Flash(r, "notification", "Your account is ready. Sign in to continue.")
	return web.Redirect("/login")
}
