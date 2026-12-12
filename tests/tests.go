package tests

import (
	"path/filepath"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/eslym/registry-auth/app/opaqueauth"
	"github.com/eslym/registry-auth/bootstrap"
)

func New(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	opaqueKey, err := opaqueauth.CreateSetup()
	if err != nil {
		t.Fatal(err)
	}
	databasePath := filepath.Join(t.TempDir(), "application.sqlite")

	with = append([]laraveltest.Option{
		laraveltest.Env(map[string]string{
			"APP_ENV":                  "testing",
			"APP_DEBUG":                "true",
			"APP_KEY":                  "base64:MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE=",
			"AUTH_OPAQUE_SERVER_SETUP": opaqueKey,
			"REGISTRY_STORAGE":         "filesystem",
			"REGISTRY_STORAGE_PATH":    t.TempDir(),
			"REGISTRY_HTTP_SECRET":     "test-registry-secret-at-least-32-bytes",
			"APP_PUBLIC_ORIGIN":        "https://registry.test",
			"DATABASE_URL":             "sqlite:" + databasePath,
			"BCRYPT_ROUNDS":            "4",
			"BROADCAST_CONNECTION":     "discard",
			"CACHE_STORE":              "memory",
			"FEATURE_STORE":            "memory",
			"INERTIA_SSR":              "false",
			"MAIL_MAILER":              "log",
			"OTEL_SDK_DISABLED":        "true",
			"QUEUE_CONNECTION":         "sync",
			"SEARCH_ENGINE":            "database",
			"SESSION_DRIVER":           "memory",
			"SMS_SENDER":               "log",
			"WORKFLOW_STORE":           "memory",
		}),
		laraveltest.RefreshDatabase,
	}, with...)

	return laraveltest.New(t, bootstrap.Options(), with...)
}
