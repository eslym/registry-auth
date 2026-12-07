package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addPATPauseGeneration(ctx context.Context) error {
	if err := schema.Alter(ctx, "registry_personal_access_tokens", func(table *schema.Blueprint) {
		table.Integer("paused_at").Nullable()
		table.Integer("generation").Default(0)
	}); err != nil {
		return err
	}
	return schema.Alter(ctx, "registry_access_tokens", func(table *schema.Blueprint) {
		table.Integer("parent_generation").Default(0)
	})
}
