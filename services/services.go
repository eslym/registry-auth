package services

import (
	"context"
	"errors"
	"io"
	"time"

	"app/opaqueauth"
	"app/registry"
	laravel "go.laravel.com"
	"go.laravel.com/config"
)

type Services struct {
	RegistryConfig     registry.Config
	Registry           *registry.Lease
	InvitationLifetime time.Duration
	OpaqueServerKey    string
}

func New(env *config.Env, app *laravel.App) Services {
	return Services{
		InvitationLifetime: env.Value("APP_ENROLLMENT_LIFETIME", 24*time.Hour, time.ParseDuration),
		OpaqueServerKey:    env.String("APP_OPAQUE_SERVER_KEY", ""),
		RegistryConfig: registry.Config{
			Storage:     env.String("APP_REGISTRY_STORAGE", "filesystem"),
			StoragePath: env.String("APP_REGISTRY_STORAGE_PATH", ""),
			HTTPSecret:  env.String("APP_REGISTRY_HTTP_SECRET", ""),
			ExternalURL: env.String("APP_PUBLIC_ORIGIN", ""),
			DatabaseURL: app.Config().Database.URL,
			S3Bucket:    env.String("APP_REGISTRY_S3_BUCKET", ""),
			S3Region:    env.String("APP_REGISTRY_S3_REGION", ""),
			S3Endpoint:  env.String("APP_REGISTRY_S3_ENDPOINT", ""),
			S3AccessKey: env.String("APP_REGISTRY_S3_ACCESS_KEY", ""),
			S3SecretKey: env.String("APP_REGISTRY_S3_SECRET_KEY", ""),
		}}
}

func (s *Services) Start(ctx context.Context) (io.Closer, error) {
	if s.OpaqueServerKey == "" {
		return nil, errors.New("APP_OPAQUE_SERVER_KEY is not set")
	}
	if _, err := opaqueauth.NewServer(s.OpaqueServerKey); err != nil {
		return nil, errors.New("APP_OPAQUE_SERVER_KEY is malformed or invalid")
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
