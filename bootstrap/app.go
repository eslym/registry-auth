package bootstrap

import (
	"context"
	"io"
	"net/http"
	"time"

	caddylaravel "github.com/eslym/registry-auth/caddy"
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/inertia"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/eslym/registry-auth/app/commands"
	"github.com/eslym/registry-auth/app/jobs"
	"github.com/eslym/registry-auth/app/listeners"
	appmiddleware "github.com/eslym/registry-auth/app/middleware"
	"github.com/eslym/registry-auth/app/models"
	"github.com/eslym/registry-auth/app/services"
	"github.com/eslym/registry-auth/database/migrations"
	"github.com/eslym/registry-auth/database/schema"
	"github.com/eslym/registry-auth/database/seeders"
	"github.com/eslym/registry-auth/resources"
	"github.com/eslym/registry-auth/routes"
)

func Options() laravel.Options {
	return laravel.Options{
		Configure: func(cfg *config.Config, env *config.Env) {
			if publicOrigin := env.String("APP_PUBLIC_ORIGIN", ""); publicOrigin != "" {
				cfg.App.URL = publicOrigin
			}
			cfg.Session.Driver = "database"
			cfg.Session.Encrypt = true
			cfg.Session.HTTPOnly = true
			cfg.Session.Secure = config.SecureAlways
			cfg.Session.Lifetime = env.Value("APP_WEB_SESSION_IDLE", 12*time.Hour, time.ParseDuration)
		},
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
				route.Handle("/v2", registryHandler)
				route.Handle("/v2/{registryPath...}", registryHandler).
					Limits(web.Limits{Body: web.NoLimit}).
					Timeout(0)
			},
			Health: "/up",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Proxies = nil
			m.Web.Append(middleware.CacheHeaders{NoStore: true}, auth.Session[models.User]{})
			m.Web.Append(appmiddleware.AuthGeneration{})

			m.Web.Append(inertia.Middleware{
				Share:          share,
				ErrorPage:      "Error",
				EncryptHistory: true,
				AllErrors:      true,
			})
		},
		Users:  []laravel.UserProvider{laravel.Users[models.User](models.Users{})},
		Morphs: []any{models.User{}, models.Group{}},
		Views:  resources.Views,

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
		"appName":   config.From(r).App.Name,
		"route":     r.Route().Name,
		"status":    r.Session().Get("status"),
		"auth.user": models.CurrentUser(r),
	}, nil
}
