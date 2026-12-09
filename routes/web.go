package routes

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/anonymouspolicy"
	"app/handlers/audit"
	authhandlers "app/handlers/auth"
	"app/handlers/dashboard"
	"app/handlers/groups"
	"app/handlers/personalaccesstokens"
	"app/handlers/repositories"
	"app/handlers/users"
	"app/handlers/welcome"
	appmiddleware "app/middleware"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", welcome.Show)
	route.Get("/login", authhandlers.ShowLogin).Name("login").Middleware(appmiddleware.BrowserAuthHeaders{}, auth.RedirectIfAuthenticated{})
	route.Get("/enroll", authhandlers.ShowEnrollment).Middleware(appmiddleware.BrowserAuthHeaders{})
	route.Middleware(appmiddleware.BrowserAuthHeaders{}, middleware.ThrottlePerMinute(60).WithBucket("browser-auth")).Group(func(route *routing.Router) {
		route.Post("/enrollment-requests", authhandlers.StartEnrollment).Limits(web.Limits{Body: 4096})
		route.Post("/enroll", authhandlers.FinishEnrollment).Limits(web.Limits{Body: 4096})
		route.Post("/login-requests", authhandlers.StartLogin).Limits(web.Limits{Body: 4096})
		route.Post("/login", authhandlers.FinishLogin).Limits(web.Limits{Body: 4096})
	})
	route.Middleware(appmiddleware.BrowserAuthHeaders{}, auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Get("/dashboard", dashboard.Show).Name("dashboard")
		route.Get("/repositories", repositories.Index)
		route.Get("/repositories/{repository...}", repositories.Show)
		route.Get("/profile/password", authhandlers.ShowPasswordChange)
		route.Get("/audit", audit.Index)
		route.Get("/anonymous-policy", anonymouspolicy.Edit)
		route.Put("/anonymous-policy", anonymouspolicy.Update)
		route.Post("/anonymous-policy/preview", anonymouspolicy.Preview)
		route.Post("/anonymous-policy/preview-catalog", anonymouspolicy.PreviewCatalog)
		route.Post("/logout", authhandlers.Logout)
		route.Middleware(middleware.ThrottlePerMinute(30).WithBucket("credential-confirmation")).Group(func(route *routing.Router) {
			route.Post("/credential-confirmation-requests", authhandlers.StartCredentialConfirmation).Limits(web.Limits{Body: 4096})
			route.Post("/credential-confirmation", authhandlers.ConfirmCredential).Limits(web.Limits{Body: 4096})
		})
		route.Middleware(middleware.ThrottlePerMinute(30).WithBucket("password-change")).Group(func(route *routing.Router) {
			route.Post("/password-change-requests", authhandlers.StartPasswordChange).Limits(web.Limits{Body: 4096})
			route.Post("/password-change-registration-requests", authhandlers.StartPasswordChangeRegistration).Limits(web.Limits{Body: 4096})
			route.Post("/password-change", authhandlers.ChangePassword).Limits(web.Limits{Body: 12_288})
		})
		route.Post("/personal-access-tokens", personalaccesstokens.Store)
		route.Get("/personal-access-tokens", personalaccesstokens.Index)
		route.Get("/personal-access-tokens/{pat}", personalaccesstokens.Show)
		route.Delete("/personal-access-tokens/{pat}", personalaccesstokens.Destroy)
		route.Post("/personal-access-tokens/{pat}/pause", personalaccesstokens.Pause)
		route.Post("/personal-access-tokens/{pat}/resume", personalaccesstokens.Resume)
		route.Get("/users", users.Index)
		route.Post("/users", users.Store)
		route.Put("/users/{user}", users.Update)
		route.Delete("/users/{user}", users.Destroy)
		route.Post("/users/{user}/invitations", users.Invite)
		route.Post("/users/{user}/recovery-invitations", users.Recover)
		route.Get("/users/{user}/authorization-rules", users.EditAuthorizationRules)
		route.Put("/users/{user}/authorization-rules", users.UpdateAuthorizationRules)
		route.Post("/users/{user}/authorization-rules/preview", users.PreviewAuthorizationRules)
		route.Get("/groups", groups.Index)
		route.Post("/groups", groups.Store)
		route.Put("/groups/{group}", groups.Update)
		route.Delete("/groups/{group}", groups.Destroy)
		route.Put("/groups/{group}/authorization-rules", groups.UpdateAuthorizationRules)
		route.Post("/groups/{group}/authorization-rules/preview", groups.PreviewAuthorizationRules)
		route.Put("/users/{user}/groups", groups.UpdateUserMemberships)
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
