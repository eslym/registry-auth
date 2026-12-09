package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

func createRegistryBrowsingProjection(ctx context.Context) error {
	if err := schema.Create(ctx, "registry_repositories", func(table *schema.Blueprint) {
		table.ID()
		table.String("name").Unique()
		table.Timestamp("observed_at")
		table.Timestamp("deleted_at").Nullable()
		table.Timestamps()
	}); err != nil {
		return err
	}
	if err := schema.Create(ctx, "registry_manifests", func(table *schema.Blueprint) {
		table.ID()
		table.String("repository")
		table.String("digest")
		table.String("media_type")
		table.BigInteger("size")
		table.Timestamp("authored_at").Nullable()
		table.Timestamp("observed_at")
		table.Timestamp("deleted_at").Nullable()
		table.Timestamps()
		table.Unique("repository", "digest")
		table.Index("repository", "deleted_at")
	}); err != nil {
		return err
	}
	if err := schema.Create(ctx, "registry_tags", func(table *schema.Blueprint) {
		table.ID()
		table.String("repository")
		table.String("tag")
		table.String("digest")
		table.Timestamp("observed_at")
		table.Timestamp("deleted_at").Nullable()
		table.Timestamps()
		table.Unique("repository", "tag")
		table.Index("repository", "deleted_at")
	}); err != nil {
		return err
	}
	if err := schema.Create(ctx, "registry_manifest_references", func(table *schema.Blueprint) {
		table.ID()
		table.String("repository")
		table.String("manifest_digest")
		table.String("child_digest")
		table.String("media_type")
		table.BigInteger("size")
		table.String("os")
		table.String("architecture")
		table.String("variant")
		table.Timestamp("observed_at")
		table.Timestamps()
		table.Unique("repository", "manifest_digest", "child_digest")
		table.Index("repository", "manifest_digest")
	}); err != nil {
		return err
	}
	_, err := db.Table("registry_repositories").Count(ctx)
	return err
}
