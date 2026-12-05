package bootstrap

import (
	"context"
	"io"
	"net/http"

	caddylaravel "github.com/devhammed/caddy-laravel"
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/commands"
	"app/database/migrations"
	"app/database/schema"
	"app/database/seeders"
	"app/jobs"
	"app/listeners"
	"app/models"
	"app/resources"
	"app/routes"
	"app/services"
)

func Options() laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{
			Web:      routes.Web,
			API:      routes.API,
			Channels: routes.Channels,
			Bare: func(route *routing.Router, _ *config.Config) {
				registryHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					handler := services.From(r.Context()).Registry
					if handler == nil {
						http.Error(w, "registry unavailable", http.StatusServiceUnavailable)
						return
					}
					handler.ServeHTTP(w, r)
				})
				route.Handle("/api/token", registryHandler)
				route.Handle("/v2", registryHandler)
				route.Handle("/v2/{registryPath...}", registryHandler)
			},
			Health: "/up",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Web.Append(auth.Session[models.User]{})

			m.Web.Append(inertia.Middleware{
				Share:     share,
				ErrorPage: "Error",
			})
		},
		Views: resources.Views,

		Drivers:    []db.Driver{sqlite.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,
		Seeders:    seeders.All,

		Commands:  commands.All,
		Schedule:  commands.Schedule,
		Listeners: listeners.All,
		Jobs:      jobs.All,

		Services: laravel.BuildServices(services.New),
	}
}

func ConfigureCaddy() {
	caddylaravel.SetOptionsFactory(Options)
	caddylaravel.SetAppLifecycle(func(ctx context.Context, _ *laravel.App) (io.Closer, error) {
		return services.From(ctx).Start(ctx)
	})
}

func share(r *web.Request) (inertia.Props, error) {
	return inertia.Props{
		"name":   config.From(r).App.Name,
		"status": r.Session().Get("status"),
	}, nil
}
