package auth

import (
	"github.com/eslym/registry-auth/app/actions"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

func ShowEnrollment(*web.Request) *web.Response { return inertia.Render("Auth/Enroll") }

type StartEnrollmentInput struct {
	Invitation string `json:"invitation"`
	Value      string `json:"value"`
}

func (f *StartEnrollmentInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Invitation, rule.Required, rule.Max(64)),
		rule.Field(&f.Value, rule.Required, rule.Max(2048)),
	)
}

func StartEnrollment(r *web.Request) *web.Response {
	input, err := r.Validate[StartEnrollmentInput]()
	if err != nil {
		return web.Fail(err)
	}
	message, err := actions.EnrollmentResponse(r, input.Invitation, input.Value)
	if err != nil {
		return web.Invalid("invitation", "This invitation is invalid, expired, or already used.")
	}
	return web.JSON(message)
}

type FinishEnrollmentInput struct {
	Invitation string `json:"invitation"`
	Value      string `json:"value"`
}

func (f *FinishEnrollmentInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Invitation, rule.Required, rule.Max(64)),
		rule.Field(&f.Value, rule.Required, rule.Max(2048)),
	)
}

func FinishEnrollment(r *web.Request) *web.Response {
	input, err := r.Validate[FinishEnrollmentInput]()
	if err != nil {
		return web.Fail(err)
	}
	if err := actions.Enroll(r, input.Invitation, input.Value); err != nil {
		return web.Invalid("invitation", "This invitation is invalid, expired, or already used.")
	}
	inertia.Flash(r, "notification", "Your account is ready. Sign in to continue.")
	return web.Redirect("/login")
}
