package routes

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/eslym/registry-auth/app/handlers/anonymouspolicy"
	"github.com/eslym/registry-auth/app/handlers/audit"
	authhandlers "github.com/eslym/registry-auth/app/handlers/auth"
	"github.com/eslym/registry-auth/app/handlers/dashboard"
	"github.com/eslym/registry-auth/app/handlers/groups"
	"github.com/eslym/registry-auth/app/handlers/maintenance"
	"github.com/eslym/registry-auth/app/handlers/personalaccesstokens"
	"github.com/eslym/registry-auth/app/handlers/repositories"
	"github.com/eslym/registry-auth/app/handlers/users"
	"github.com/eslym/registry-auth/app/handlers/welcome"
	appmiddleware "github.com/eslym/registry-auth/app/middleware"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", welcome.Show)
	route.Get("/login", authhandlers.ShowLogin).Name("login").Middleware(appmiddleware.BrowserAuthHeaders{}, auth.RedirectIfAuthenticated{})
	route.Get("/enroll", authhandlers.ShowEnrollment).Middleware(appmiddleware.BrowserAuthHeaders{})
	route.Middleware(appmiddleware.BrowserAuthHeaders{}, middleware.ThrottlePerMinute(60).WithBucket("browser-auth")).Group(func(route *routing.Router) {
		route.Post("/enroll/begin", authhandlers.StartEnrollment).Limits(web.Limits{Body: 4096})
		route.Post("/enroll/finish", authhandlers.FinishEnrollment).Limits(web.Limits{Body: 4096})
		route.Post("/login/begin", authhandlers.StartLogin).Limits(web.Limits{Body: 4096})
		route.Post("/login/finish", authhandlers.FinishLogin).Limits(web.Limits{Body: 4096})
	})
	route.Middleware(appmiddleware.BrowserAuthHeaders{}, auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Get("/dashboard", dashboard.Show).Name("dashboard")
		route.Get("/repositories", repositories.Index)
		route.Post("/repository-tags/delete", repositories.DeleteTag)
		route.Post("/repository-manifests/delete", repositories.DeleteManifest)
		route.Get("/repositories/{repository...}", repositories.Show)
		route.Post("/logout", authhandlers.Logout)
		profile := route.Prefix("/profile")
		profile.Get("/password", authhandlers.ShowPasswordChange)
		profile.Middleware(middleware.ThrottlePerMinute(30).WithBucket("credential-confirmation")).Group(func(route *routing.Router) {
			route.Post("/password/confirm/begin", authhandlers.StartCredentialConfirmation).Limits(web.Limits{Body: 4096})
			route.Post("/password/confirm/finish", authhandlers.ConfirmCredential).Limits(web.Limits{Body: 4096})
		})
		profile.Middleware(middleware.ThrottlePerMinute(30).WithBucket("password-change")).Group(func(route *routing.Router) {
			route.Post("/password/begin", authhandlers.StartPasswordChange).Limits(web.Limits{Body: 4096})
			route.Post("/password/registration/begin", authhandlers.StartPasswordChangeRegistration).Limits(web.Limits{Body: 4096})
			route.Post("/password/finish", authhandlers.ChangePassword).Limits(web.Limits{Body: 12_288})
		})
		profile.Post("/tokens", personalaccesstokens.Store)
		profile.Get("/tokens", personalaccesstokens.Index)
		profile.Get("/tokens/{pat}", personalaccesstokens.Show)
		profile.Delete("/tokens/{pat}", personalaccesstokens.Destroy)
		profile.Post("/tokens/{pat}/pause", personalaccesstokens.Pause)
		profile.Post("/tokens/{pat}/resume", personalaccesstokens.Resume)
		admin := route.Prefix("/admin")
		admin.Get("/audit", audit.Index)
		admin.Get("/maintenance", maintenance.Index)
		admin.Get("/maintenance/status", maintenance.Status)
		admin.Post("/maintenance", maintenance.Update)
		admin.Get("/anonymous-access", anonymouspolicy.Edit)
		admin.Put("/anonymous-access", anonymouspolicy.Update)
		admin.Post("/anonymous-access/preview", anonymouspolicy.Preview)
		admin.Post("/anonymous-access/preview-catalog", anonymouspolicy.PreviewCatalog)
		admin.Get("/users", users.Index)
		admin.Post("/users", users.Store)
		admin.Put("/users/{user}", users.Update)
		admin.Delete("/users/{user}", users.Destroy)
		admin.Post("/users/{user}/invitations", users.Invite)
		admin.Post("/users/{user}/recovery-invitations", users.Recover)
		admin.Get("/users/{user}/rules", users.EditAuthorizationRules)
		admin.Put("/users/{user}/rules", users.UpdateAuthorizationRules)
		admin.Post("/users/{user}/rules/preview", users.PreviewAuthorizationRules)
		admin.Get("/groups", groups.Index)
		admin.Post("/groups", groups.Store)
		admin.Put("/groups/{group}", groups.Update)
		admin.Delete("/groups/{group}", groups.Destroy)
		admin.Put("/groups/{group}/rules", groups.UpdateAuthorizationRules)
		admin.Post("/groups/{group}/rules/preview", groups.PreviewAuthorizationRules)
		admin.Put("/users/{user}/groups", groups.UpdateUserMemberships)
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
