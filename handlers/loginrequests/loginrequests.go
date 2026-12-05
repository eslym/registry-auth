package loginrequests

import (
	"app/actions"
	"go.laravel.com/web"
)

type Input struct {
	Email string `json:"email"`
	Value string `json:"value"`
}

func Store(r *web.Request) *web.Response {
	input, err := r.Bind[Input]()
	if err != nil || len(input.Email) == 0 || len(input.Email) > 254 {
		return web.Invalid("email", "Enter your email address.")
	}
	message, err := actions.LoginResponse(r, input.Email, input.Value, r.Session().ID())
	if err != nil {
		return web.Invalid("email", "Unable to sign in. Check your credentials and try again.")
	}
	return web.JSON(message)
}
