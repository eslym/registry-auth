package auth

import (
	"strconv"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/event"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/eslym/registry-auth/app/actions"
	"github.com/eslym/registry-auth/app/events"
	"github.com/eslym/registry-auth/app/models"
)

func ShowPasswordChange(*web.Request) *web.Response {
	return inertia.Render("Profile/Password")
}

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
	message, err := actions.LoginResponse(r, user.Email, input.Value, "credential-confirmation:"+r.Session().ID(), events.CredentialConfirmation)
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
	user, err := actions.ConfirmCredential(r, models.CurrentUser(r).ID, input.Tx, input.Value, "credential-confirmation:"+r.Session().ID())
	if err != nil {
		return web.Invalid("value", "Unable to confirm your password.")
	}
	if err := event.Dispatch(r, events.CredentialConfirmed{UserID: user.ID}); err != nil {
		return web.Fail(err)
	}
	r.Session().Put("opaque_confirmed_user", user.ID)
	r.Session().Put("opaque_confirmed_at", date.Now(r).Unix())
	r.Session().Put("opaque_confirmed_generation", user.AuthGeneration)
	return web.JSON(map[string]bool{"confirmed": true})
}

type PasswordChangeRequestInput struct {
	Value string `json:"value"`
}

func (f *PasswordChangeRequestInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Value, rule.Required, rule.Max(2048)))
}

func StartPasswordChange(r *web.Request) *web.Response {
	input, err := r.Validate[PasswordChangeRequestInput]()
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	message, err := actions.LoginResponse(r, user.Email, input.Value, "password-change:"+r.Session().ID(), events.PasswordChange)
	if err != nil {
		return web.Invalid("current_password", "Unable to change your password. Check your current password and try again.")
	}
	return web.JSON(message)
}

type PasswordChangeRegistrationInput struct {
	Value string `json:"value"`
}

func (f *PasswordChangeRegistrationInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Value, rule.Required, rule.Max(2048)))
}

func StartPasswordChangeRegistration(r *web.Request) *web.Response {
	input, err := r.Validate[PasswordChangeRegistrationInput]()
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	message, err := actions.PasswordChangeRegistrationResponse(r, user.ID, input.Value)
	if err != nil {
		return web.Invalid("new_password", "Unable to prepare the new credential.")
	}
	return web.JSON(message)
}

type ChangePasswordInput struct {
	Tx                 string `json:"tx"`
	Value              string `json:"value"`
	RegistrationRecord string `json:"registration_record"`
}

func (f *ChangePasswordInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Tx, rule.Required, rule.Max(64)),
		rule.Field(&f.Value, rule.Required, rule.Max(2048)),
		rule.Field(&f.RegistrationRecord, rule.Required, rule.Max(8192)),
	)
}

func ChangePassword(r *web.Request) *web.Response {
	input, err := r.Validate[ChangePasswordInput]()
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	binding := "password-change:" + r.Session().ID()
	if err := actions.ChangePassword(r, user.ID, input.Tx, input.Value, binding, input.RegistrationRecord); err != nil {
		return web.Invalid("current_password", "Unable to change your password. Check your current password and try again.")
	}
	fresh, err := model.Find[models.User](r, user.ID)
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Login(r, &fresh, false); err != nil {
		return web.Fail(err)
	}
	r.Session().DestroyOtherSessions(strconv.FormatInt(user.ID, 10))
	r.Session().Put("opaque_confirmed_user", user.ID)
	r.Session().Put("opaque_confirmed_at", date.Now(r).Unix())
	r.Session().Put("opaque_confirmed_generation", user.AuthGeneration)
	return web.JSON(map[string]bool{"changed": true})
}
