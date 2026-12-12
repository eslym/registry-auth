package services

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/eslym/registry-auth/app/opaqueauth"
	"github.com/eslym/registry-auth/app/registry"
	laravel "go.laravel.com"
	"go.laravel.com/config"
)

type Services struct {
	RegistryConfig     registry.Config
	Registry           *registry.Lease
	InvitationLifetime time.Duration
	OpaqueServerKey    string
	PATLifetime        time.Duration
}

func New(env *config.Env, app *laravel.App) Services {
	return Services{
		InvitationLifetime: env.Value("AUTH_ENROLLMENT_LIFETIME", 24*time.Hour, time.ParseDuration),
		OpaqueServerKey:    env.String("AUTH_OPAQUE_SERVER_SETUP", ""),
		PATLifetime:        env.Value("AUTH_PAT_LIFETIME", 90*24*time.Hour, time.ParseDuration),
		RegistryConfig: registry.Config{
			Storage:       env.String("REGISTRY_STORAGE", "filesystem"),
			StoragePath:   env.String("REGISTRY_STORAGE_PATH", ""),
			HTTPSecret:    env.String("REGISTRY_HTTP_SECRET", ""),
			ExternalURL:   env.String("APP_PUBLIC_ORIGIN", ""),
			DatabaseURL:   app.Config().Database.URL,
			TokenLifetime: env.Value("REGISTRY_ACCESS_TOKEN_LIFETIME", 5*time.Minute, time.ParseDuration),
			S3Bucket:      env.String("REGISTRY_S3_BUCKET", ""),
			S3Region:      env.String("REGISTRY_S3_REGION", ""),
			S3Endpoint:    env.String("REGISTRY_S3_ENDPOINT", ""),
			S3AccessKey:   env.String("REGISTRY_S3_ACCESS_KEY", ""),
			S3SecretKey:   env.String("REGISTRY_S3_SECRET_KEY", ""),
		}.ResolvePaths(app.Config().App.BasePath),
	}
}

func (s *Services) Start(ctx context.Context) (io.Closer, error) {
	if s.OpaqueServerKey == "" {
		return nil, errors.New("AUTH_OPAQUE_SERVER_SETUP is not set")
	}
	if _, err := opaqueauth.NewServer(s.OpaqueServerKey); err != nil {
		return nil, errors.New("AUTH_OPAQUE_SERVER_SETUP is malformed or invalid")
	}
	if s.PATLifetime <= 0 || s.PATLifetime > 365*24*time.Hour {
		return nil, errors.New("AUTH_PAT_LIFETIME must be positive and no greater than one year")
	}
	lease, err := registry.Acquire(ctx, s.RegistryConfig)
	if err != nil {
		return nil, err
	}
	s.Registry = lease
	return lease, nil
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
