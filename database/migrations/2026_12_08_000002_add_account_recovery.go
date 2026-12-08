package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addAccountRecovery(ctx context.Context) error {
	if err := schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.Integer("auth_generation").Default(0)
	}); err != nil {
		return err
	}
	if err := schema.Alter(ctx, "enrollment_invitations", func(table *schema.Blueprint) {
		table.Boolean("recovery").Default(false)
	}); err != nil {
		return err
	}
	return schema.Alter(ctx, "opaque_login_requests", func(table *schema.Blueprint) {
		table.Text("credential_verifier").Nullable()
		table.Integer("auth_generation").Default(0)
	})
}
