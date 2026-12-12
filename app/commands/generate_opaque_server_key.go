package commands

import (
	"context"
	"errors"

	"go.laravel.com/console"

	"github.com/eslym/registry-auth/app/opaqueauth"
	"github.com/eslym/registry-auth/app/services"
)

var errOpaqueKeyAlreadyConfigured = errors.New("AUTH_OPAQUE_SERVER_SETUP is already configured")

type GenerateOpaqueServerKey struct{}

func (*GenerateOpaqueServerKey) Name() string {
	return "opaque:key-generate"
}

func (*GenerateOpaqueServerKey) Description() string {
	return "Generate the OPAQUE server key for initial configuration"
}

func (*GenerateOpaqueServerKey) Run(ctx context.Context, c *console.Console) error {
	if services.From(ctx).OpaqueServerKey != "" {
		return errOpaqueKeyAlreadyConfigured
	}

	key, err := opaqueauth.CreateSetup()
	if err != nil {
		return err
	}
	c.Line(key)
	c.Warn("Store this key securely and keep it unchanged; changing it invalidates existing enrollments.")

	return nil
}
