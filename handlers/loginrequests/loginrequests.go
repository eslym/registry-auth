package loginrequests

import (
	"app/actions"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

type Input struct {
	Email string `json:"email"`
	Value string `json:"value"`
}

func (f *Input) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(254)),
		rule.Field(&f.Value, rule.Required, rule.Max(2048)),
	)
}

func Store(r *web.Request) *web.Response {
	input, err := r.Validate[Input]()
	if err != nil {
		return web.Fail(err)
	}
	message, err := actions.LoginResponse(r, input.Email, input.Value, r.Session().ID())
	if err != nil {
		return web.Invalid("email", "Unable to sign in. Check your credentials and try again.")
	}
	return web.JSON(message)
}
