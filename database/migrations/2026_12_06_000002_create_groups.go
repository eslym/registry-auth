package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createGroups(ctx context.Context) error {
	return schema.Create(ctx, "groups", func(table *schema.Blueprint) {
		table.ID()
		table.String("name").Unique()
		table.Timestamps()
	})
}
