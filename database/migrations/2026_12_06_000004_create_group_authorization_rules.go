package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createGroupAuthorizationRules(ctx context.Context) error {
	return schema.Create(ctx, "group_authorization_rules", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("group_id").Constrained().CascadeOnDelete()
		table.Integer("position")
		table.Text("expression")
		table.Text("actions")
		table.Timestamps()
		table.Unique("group_id", "position")
	})
}
