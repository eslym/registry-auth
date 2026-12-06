package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createGroupMemberships(ctx context.Context) error {
	return schema.Create(ctx, "group_memberships", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.ForeignID("group_id").Constrained().CascadeOnDelete()
		table.Integer("position")
		table.Unique("user_id", "group_id")
		table.Unique("user_id", "position")
	})
}
