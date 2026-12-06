package enrollments

import (
	"app/actions"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

func Create(r *web.Request) *web.Response { return inertia.Render("Auth/Enroll") }

type Input struct {
	Invitation string `json:"invitation"`
	Value      string `json:"value"`
}

func (f *Input) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Invitation, rule.Required, rule.Max(64)),
		rule.Field(&f.Value, rule.Required, rule.Max(2048)),
	)
}

func Store(r *web.Request) *web.Response {
	input, err := r.Validate[Input]()
	if err != nil {
		return web.Fail(err)
	}
	if err := actions.Enroll(r, input.Invitation, input.Value); err != nil {
		return web.Invalid("invitation", "This invitation is invalid, expired, or already used.")
	}
	inertia.Flash(r, "notification", "Your account is ready. Sign in to continue.")
	return web.Redirect("/login")
}
