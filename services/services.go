package services

import (
	"context"
	"io"
	"time"

	"app/registry"
	laravel "go.laravel.com"
	"go.laravel.com/config"
)

type Services struct {
	RegistryConfig registry.Config
	Registry       *registry.Lease
	InvitationLifetime time.Duration
	SessionIdleLifetime time.Duration
	SessionAbsoluteLifetime time.Duration
}

func New(env *config.Env, app *laravel.App) Services {
	return Services{
		InvitationLifetime: env.Value("APP_ENROLLMENT_LIFETIME", 24*time.Hour, time.ParseDuration),
		SessionIdleLifetime: env.Value("APP_WEB_SESSION_IDLE", 12*time.Hour, time.ParseDuration),
		SessionAbsoluteLifetime: env.Value("APP_WEB_SESSION_ABSOLUTE", 7*24*time.Hour, time.ParseDuration),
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
