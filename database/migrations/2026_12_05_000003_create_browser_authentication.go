package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createBrowserAuthentication(ctx context.Context) error {
	if err := schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.Boolean("administrator").Default(false)
		table.Boolean("disabled").Default(false)
		table.Text("opaque_record").Nullable()
	}); err != nil {
		return err
	}
	if err := schema.Create(ctx, "browser_auth_setup", func(table *schema.Blueprint) {
		table.Integer("id").Primary()
		table.Text("key_material")
		table.Check("browser_auth_setup_singleton", "id = 1")
	}); err != nil {
		return err
	}
	if err := schema.Create(ctx, "enrollment_invitations", func(table *schema.Blueprint) {
		table.Text("verifier").Primary()
		table.ForeignID("user_id").Constrained()
		table.Integer("expires_at")
		table.Integer("consumed_at").Nullable()
	}); err != nil {
		return err
	}
	return schema.Create(ctx, "security_audit_events", func(table *schema.Blueprint) {
		table.ID()
		table.Text("actor")
		table.Text("target")
		table.Text("event")
		table.Text("outcome")
		table.Integer("occurred_at")
	})
}
