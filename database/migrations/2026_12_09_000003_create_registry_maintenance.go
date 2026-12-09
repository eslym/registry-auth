package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

func createRegistryMaintenance(ctx context.Context) error {
	if err := schema.Create(ctx, "registry_maintenance", func(table *schema.Blueprint) {
		table.ID()
		table.Boolean("blocked")
		table.Boolean("ready")
		table.String("actor")
		table.String("outcome")
		table.BigInteger("updated_at_unix")
	}); err != nil {
		return err
	}

	return db.Table("registry_maintenance").Insert(ctx, db.Values{
		"id": 1, "blocked": false, "ready": true, "actor": "system",
		"outcome": "initialized", "updated_at_unix": int64(0),
	})
}
