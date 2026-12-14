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
	appmiddleware "github.com/eslym/registry-auth/app/middleware"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/login", authhandlers.ShowLogin).Name("login").Middleware(appmiddleware.BrowserAuthHeaders{}, auth.RedirectIfAuthenticated{})
	route.Get("/enroll", authhandlers.ShowEnrollment).Name("enroll").Middleware(appmiddleware.BrowserAuthHeaders{})
	route.Middleware(appmiddleware.BrowserAuthHeaders{}, middleware.ThrottlePerMinute(60).WithBucket("browser-auth")).Group(func(route *routing.Router) {
		route.Post("/enroll/begin", authhandlers.StartEnrollment).Name("enroll.begin").Limits(web.Limits{Body: 4096})
		route.Post("/enroll/finish", authhandlers.FinishEnrollment).Name("enroll.finish").Limits(web.Limits{Body: 4096})
		route.Post("/login/begin", authhandlers.StartLogin).Name("login.begin").Limits(web.Limits{Body: 4096})
		route.Post("/login/finish", authhandlers.FinishLogin).Name("login.finish").Limits(web.Limits{Body: 4096})
	})
	route.Middleware(appmiddleware.BrowserAuthHeaders{}, auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Get("/", dashboard.Show).Name("dashboard")
		route.Get("/repositories", repositories.Index).Name("repo.list")
		route.Post("/repository-tags/delete", repositories.DeleteTag)
		route.Post("/repository-manifests/delete", repositories.DeleteManifest)
		route.Get("/repositories/{repository...}", repositories.Show).Name("repo.show")
		route.Post("/logout", authhandlers.Logout).Name("logout")
		route.Prefix("/profile").Group(func(route *routing.Router) {
			route.Get("/password", authhandlers.ShowPasswordChange).Name("profile.password")
			route.Middleware(middleware.ThrottlePerMinute(30).WithBucket("credential-confirmation")).Group(func(route *routing.Router) {
				route.Post("/password/confirm/begin", authhandlers.StartCredentialConfirmation).Name("profile.password.confirm.begin").Limits(web.Limits{Body: 4096})
				route.Post("/password/confirm/finish", authhandlers.ConfirmCredential).Name("profile.password.confirm.finish").Limits(web.Limits{Body: 4096})
			})
			route.Middleware(middleware.ThrottlePerMinute(30).WithBucket("password-change")).Group(func(route *routing.Router) {
				route.Post("/password/begin", authhandlers.StartPasswordChange).Name("profile.password.begin").Limits(web.Limits{Body: 4096})
				route.Post("/password/registration/begin", authhandlers.StartPasswordChangeRegistration).Name("profile.password.new").Limits(web.Limits{Body: 4096})
				route.Post("/password/finish", authhandlers.ChangePassword).Name("profile.password.finish").Limits(web.Limits{Body: 12_288})
			})
			route.Post("/tokens", personalaccesstokens.Store)
			route.Get("/tokens", personalaccesstokens.Index).Name("profile.tokens")
			route.Get("/tokens/{pat}", personalaccesstokens.Show).Name("profile.tokens.show")
			route.Delete("/tokens/{pat}", personalaccesstokens.Destroy)
			route.Post("/tokens/{pat}/pause", personalaccesstokens.Pause)
			route.Post("/tokens/{pat}/resume", personalaccesstokens.Resume)
		})
		route.Prefix("/admin").Group(func(route *routing.Router) {
			route.Get("/audit", audit.Index).Name("admin.audit")
			route.Get("/maintenance", maintenance.Index).Name("admin.maintenance")
			route.Get("/maintenance/status", maintenance.Status).Name("admin.maintenance.status")
			route.Post("/maintenance", maintenance.Update)
			route.Get("/anonymous-access", anonymouspolicy.Edit).Name("admin.anonymous-access.edit")
			route.Put("/anonymous-access", anonymouspolicy.Update)
			route.Post("/anonymous-access/preview", anonymouspolicy.Preview)
			route.Post("/anonymous-access/preview-catalog", anonymouspolicy.PreviewCatalog)
			route.Get("/users", users.Index).Name("admin.users")
			route.Post("/users", users.Store)
			route.Put("/users/{user}", users.Update)
			route.Delete("/users/{user}", users.Destroy)
			route.Post("/users/{user}/invitations", users.Invite).Name("admin.users.invitations")
			route.Post("/users/{user}/recovery-invitations", users.Recover).Name("admin.users.recovery-invitations")
			route.Get("/users/{user}/rules", users.EditAuthorizationRules).Name("admin.users.rules.edit")
			route.Put("/users/{user}/rules", users.UpdateAuthorizationRules)
			route.Post("/users/{user}/rules/preview", users.PreviewAuthorizationRules)
			route.Get("/groups", groups.Index).Name("admin.groups")
			route.Post("/groups", groups.Store)
			route.Put("/groups/{group}", groups.Update)
			route.Delete("/groups/{group}", groups.Destroy)
			route.Put("/groups/{group}/rules", groups.UpdateAuthorizationRules)
			route.Post("/groups/{group}/rules/preview", groups.PreviewAuthorizationRules)
			route.Put("/users/{user}/groups", groups.UpdateUserMemberships)
		})
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
