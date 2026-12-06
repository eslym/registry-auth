package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createUserAuthorizationRules(ctx context.Context) error {
	return schema.Create(ctx, "user_authorization_rules", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.Integer("position")
		table.Text("expression")
		table.Text("actions")
		table.Timestamps()
		table.Unique("user_id", "position")
	})
}
