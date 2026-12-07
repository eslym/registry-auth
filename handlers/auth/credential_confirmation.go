package auth

import (
	"fmt"

	"go.laravel.com/date"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
)

type CredentialConfirmationInput struct {
	Value string `json:"value"`
}

func (f *CredentialConfirmationInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Value, rule.Required, rule.Max(2048)))
}

func StartCredentialConfirmation(r *web.Request) *web.Response {
	input, err := r.Validate[CredentialConfirmationInput]()
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	message, err := actions.LoginResponse(r, user.Email, input.Value, "credential-confirmation:"+r.Session().ID())
	if err != nil {
		return web.Invalid("value", "Unable to confirm your password.")
	}
	return web.JSON(message)
}

func ConfirmCredential(r *web.Request) *web.Response {
	input, err := r.Validate[LoginInput]()
	if err != nil {
		return web.Fail(err)
	}
	user, err := actions.FinishLogin(r, input.Tx, input.Value, "credential-confirmation:"+r.Session().ID())
	if err != nil || user.ID != models.CurrentUser(r).ID {
		return web.Invalid("value", "Unable to confirm your password.")
	}
	if err := actions.AuditAuthentication(r, fmt.Sprint(user.ID), fmt.Sprint(user.ID), "credential.confirmed", "success"); err != nil {
		return web.Fail(err)
	}
	r.Session().Put("opaque_confirmed_user", user.ID)
	r.Session().Put("opaque_confirmed_at", date.Now(r).Unix())
	return web.JSON(map[string]bool{"confirmed": true})
}
