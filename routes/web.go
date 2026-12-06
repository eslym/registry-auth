package routes

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/authorizationrulepreviews"
	"app/handlers/authorizationrules"
	"app/handlers/dashboard"
	"app/handlers/enrollmentinvitations"
	"app/handlers/enrollmentrequests"
	"app/handlers/enrollments"
	"app/handlers/loginrequests"
	"app/handlers/users"
	"app/handlers/websessions"
	"app/handlers/welcome"
	appmiddleware "app/middleware"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", welcome.Show)
	route.Get("/login", websessions.Create).Name("login").Middleware(appmiddleware.BrowserAuthHeaders{}, auth.RedirectIfAuthenticated{})
	route.Get("/enroll", enrollments.Create).Middleware(appmiddleware.BrowserAuthHeaders{})
	route.Middleware(appmiddleware.BrowserAuthHeaders{}, middleware.ThrottlePerMinute(60).WithBucket("browser-auth")).Group(func(route *routing.Router) {
		route.Post("/enrollment-requests", enrollmentrequests.Store).Limits(web.Limits{Body: 4096})
		route.Post("/enroll", enrollments.Store).Limits(web.Limits{Body: 4096})
		route.Post("/login-requests", loginrequests.Store).Limits(web.Limits{Body: 4096})
		route.Post("/login", websessions.Store).Limits(web.Limits{Body: 4096})
	})
	route.Middleware(appmiddleware.BrowserAuthHeaders{}, auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Get("/dashboard", dashboard.Show).Name("dashboard")
		route.Post("/logout", websessions.Destroy)
		route.Get("/users", users.Index)
		route.Post("/users", users.Store)
		route.Put("/users/{user}", users.Update)
		route.Delete("/users/{user}", users.Destroy)
		route.Post("/users/{user}/invitations", enrollmentinvitations.Store)
		route.Get("/users/{user}/authorization-rules", authorizationrules.Edit)
		route.Put("/users/{user}/authorization-rules", authorizationrules.Update)
		route.Post("/users/{user}/authorization-rules/preview", authorizationrulepreviews.Store)
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
