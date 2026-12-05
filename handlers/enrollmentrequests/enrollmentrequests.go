package enrollmentrequests

import (
	"app/actions"
	"go.laravel.com/web"
)

type Input struct {
	Invitation string `json:"invitation"`
	Value      string `json:"value"`
}

func Store(r *web.Request) *web.Response {
	input, err := r.Bind[Input]()
	if err != nil {
		return web.Invalid("invitation", "This invitation could not be accepted.")
	}
	message, err := actions.EnrollmentResponse(r, input.Invitation, input.Value)
	if err != nil {
		return web.Invalid("invitation", "This invitation is invalid, expired, or already used.")
	}
	return web.JSON(message)
}
