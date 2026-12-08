package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createAnonymousRegistryPolicies(ctx context.Context) error {
	return schema.Create(ctx, "anonymous_registry_policies", func(table *schema.Blueprint) {
		table.ID()
		table.Text("rules")
		table.Boolean("catalog_enabled")
	})
}
