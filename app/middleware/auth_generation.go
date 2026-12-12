package middleware

import (
	"go.laravel.com/auth"
	"go.laravel.com/web"

	"github.com/eslym/registry-auth/app/models"
)

type AuthGeneration struct{}

func (AuthGeneration) Handle(r *web.Request, next web.Next) *web.Response {
	user := models.CurrentUser(r)
	if user != nil {
		generation, ok := r.Session().Value[int64]("opaque_auth_generation")
		if ok && generation != user.AuthGeneration {
			if err := auth.Logout(r); err != nil {
				return web.Fail(err)
			}
			return web.RedirectRoute("login")
		}
	}
	return next(r)
}
