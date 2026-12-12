package caddy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig/httpcaddyfile"
	caddycmd "github.com/caddyserver/caddy/v2/cmd"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
	"github.com/spf13/cobra"
	laravel "go.laravel.com"
	"go.laravel.com/config"
)

type OptionsFactory func() laravel.Options

var optionsFactory OptionsFactory
var appLifecycle func(context.Context, *laravel.App) (io.Closer, error)

func SetOptionsFactory(factory OptionsFactory) { optionsFactory = factory }

// SetAppLifecycle must be called before loading any Caddy configuration.
func SetAppLifecycle(start func(context.Context, *laravel.App) (io.Closer, error)) {
	appLifecycle = start
}

func init() {
	caddy.RegisterModule(&Laravel{})
	httpcaddyfile.RegisterHandlerDirective("laravel", parseLaravel)
	httpcaddyfile.RegisterDirectiveOrder("laravel", httpcaddyfile.Before, "file_server")
	caddycmd.RegisterCommand(caddycmd.Command{
		Name: "laravel", Usage: "[command] [arguments...]", Short: "Run Laravel Go console commands",
		CobraFunc: func(cmd *cobra.Command) {
			cmd.DisableFlagParsing = true
			cmd.Args = cobra.ArbitraryArgs
			cmd.RunE = func(cmd *cobra.Command, args []string) error {
				if len(args) == 0 {
					args = []string{"list"}
				}
				originalArgs := os.Args
				defer func() { os.Args = originalArgs }()
				os.Args = append([]string{originalArgs[0]}, args...)
				if appLifecycle != nil && servesHTTP(args) {
					var handler Laravel
					if err := handler.provision(cmd.Context(), optionsFactory()); err != nil {
						return err
					}
					return errors.Join(handler.app.Run(cmd.Context()), handler.Cleanup())
				}
				laravel.Run(optionsFactory())
				return nil
			}
		},
	})
}

func servesHTTP(args []string) bool {
	if slices.Contains(args, "--help") || slices.Contains(args, "-help") || slices.Contains(args, "-h") {
		return false
	}
	for _, arg := range args {
		if !strings.HasPrefix(arg, "-") {
			return arg == "serve"
		}
		// Laravel defaults to serve when a server option precedes the command...
		name, _, _ := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if name == "host" || name == "port" {
			return true
		}
	}
	return true
}

func parseLaravel(h httpcaddyfile.Helper) (caddyhttp.MiddlewareHandler, error) {
	h.Next()
	if h.Next() {
		return nil, h.ArgErr()
	}
	return &Laravel{}, nil
}

type Laravel struct {
	app       *laravel.App
	resources io.Closer
	closeOnce sync.Once
	closeErr  error
	logger    *slog.Logger
}

func (*Laravel) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{ID: "http.handlers.laravel", New: func() caddy.Module { return &Laravel{} }}
}

func (l *Laravel) Provision(ctx caddy.Context) error {
	options := optionsFactory()
	middleware := options.Middleware
	options.Middleware = func(m *laravel.Middleware, cfg *config.Config) {
		if middleware != nil {
			middleware(m, cfg)
		}
		m.Proxies = []string{adapterIP}
	}
	options.Logger = ctx.Slogger()
	l.logger = options.Logger
	return l.provision(ctx, options)
}

func (l *Laravel) provision(ctx context.Context, options laravel.Options) error {
	app, err := laravel.New(options)
	if err != nil {
		return fmt.Errorf("unable to provision handler: %w", err)
	}
	l.app = app
	if appLifecycle != nil {
		l.resources, err = appLifecycle(app.Context(ctx), app)
		if err != nil {
			return errors.Join(fmt.Errorf("unable to provision application resources: %w", err), l.Cleanup())
		}
	}
	return nil
}

func (l *Laravel) Cleanup() error {
	l.closeOnce.Do(func() {
		if l.resources != nil {
			l.closeErr = l.resources.Close()
		}
		if l.app != nil {
			l.closeErr = errors.Join(l.closeErr, l.app.Close())
			if l.closeErr == nil && l.logger != nil {
				l.logger.Info("Laravel application closed")
			}
		}
	})
	return l.closeErr
}

// Only the embedded app trusts this synthetic peer; even real loopback requests are sanitized...
const adapterIP = "127.0.0.1"

func (l *Laravel) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	req := r.Clone(r.Context())
	for _, name := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Forwarded-Port", "X-Forwarded-Prefix"} {
		req.Header.Del(name)
	}
	if trusted, _ := caddyhttp.GetVar(r.Context(), caddyhttp.TrustedProxyVarKey).(bool); trusted {
		req.RemoteAddr = adapterIP + ":0"
		if ip, _ := caddyhttp.GetVar(r.Context(), caddyhttp.ClientIPVarKey).(string); ip != "" {
			req.Header.Set("X-Forwarded-For", ip)
		}
		for _, name := range []string{"X-Forwarded-Proto", "X-Forwarded-Host"} {
			if values := r.Header.Values(name); len(values) == 1 && !strings.Contains(values[0], ",") {
				req.Header.Set(name, values[0])
			}
		}
	}
	l.app.ServeHTTP(w, req)
	return nil
}

var (
	_ caddy.Module                = (*Laravel)(nil)
	_ caddy.Provisioner           = (*Laravel)(nil)
	_ caddy.CleanerUpper          = (*Laravel)(nil)
	_ caddyhttp.MiddlewareHandler = (*Laravel)(nil)
)
