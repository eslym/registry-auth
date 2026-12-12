package bootstrap

import (
	"context"
	"io"
	"net/http"
	"time"

	caddylaravel "github.com/devhammed/caddy-laravel"
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/inertia"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/commands"
	"app/database/migrations"
	"app/database/schema"
	"app/database/seeders"
	"app/jobs"
	"app/listeners"
	appmiddleware "app/middleware"
	"app/models"
	"app/resources"
	"app/routes"
	"app/services"
)

func Options() laravel.Options {
	var trustedProxies []string

	return laravel.Options{
		Configure: func(cfg *config.Config, env *config.Env) {
			trustedProxies = env.List("APP_TRUSTED_PROXIES")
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
			m.Proxies = trustedProxies
			m.Web.Append(middleware.CacheHeaders{NoStore: true}, auth.Session[models.User]{})
			m.Web.Append(appmiddleware.AuthGeneration{})

			m.Web.Append(inertia.Middleware{
				Share:          share,
				ErrorPage:      "Error",
				EncryptHistory: true,
			})
		},
		Users: []laravel.UserProvider{laravel.Users[models.User](models.Users{})},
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
		"name":      config.From(r).App.Name,
		"status":    r.Session().Get("status"),
		"auth.user": models.CurrentUser(r),
	}, nil
}
