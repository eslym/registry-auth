package registry

import (
	"path/filepath"
	"testing"
	"time"

	"app/database/migrations"
	"app/models"

	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/model"
)

func TestDeletedProjectionCannotBeResurrectedByAnOlderObservation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "registry.sqlite")
	database, err := db.Open(db.Config{URL: "sqlite:" + path}, sqlite.Driver)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := (db.Migrator{DB: database, Migrations: migrations.All}).Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx := database.Context(t.Context())
	deletedAt := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	staleAt := deletedAt.Add(-time.Second)

	tag := models.RegistryTag{Repository: "team/app", Tag: "stable", Digest: "sha256:old", ObservedAt: staleAt}
	if err := model.Create(ctx, &tag); err != nil {
		t.Fatal(err)
	}
	if err := markTagDeleted(ctx, tag.Repository, tag.Tag, deletedAt); err != nil {
		t.Fatal(err)
	}
	if err := observeTag(ctx, tag.Repository, tag.Tag, "sha256:old", staleAt); err != nil {
		t.Fatal(err)
	}
	if err := observeTag(ctx, tag.Repository, tag.Tag, "sha256:old", deletedAt); err != nil {
		t.Fatal(err)
	}
	gotTag, err := model.Query[models.RegistryTag]().WhereEq("repository", tag.Repository).WhereEq("tag", tag.Tag).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if gotTag.DeletedAt == nil || !gotTag.ObservedAt.Equal(deletedAt) {
		t.Fatalf("stale tag observation resurrected a deleted assignment: %+v", gotTag)
	}

	manifest := models.RegistryManifest{
		Repository: tag.Repository, Digest: tag.Digest, MediaType: "application/vnd.oci.image.manifest.v1+json",
		Size: 12, ObservedAt: staleAt,
	}
	if err := model.Create(ctx, &manifest); err != nil {
		t.Fatal(err)
	}
	tag.Digest = manifest.Digest
	tag.DeletedAt = nil
	tag.ObservedAt = staleAt
	if err := model.Save(ctx, &tag); err != nil {
		t.Fatal(err)
	}
	if err := markManifestDeleted(ctx, manifest.Repository, manifest.Digest, deletedAt); err != nil {
		t.Fatal(err)
	}
	if err := observeManifest(ctx, models.RegistryManifest{
		Repository: manifest.Repository, Digest: manifest.Digest, MediaType: manifest.MediaType,
		Size: manifest.Size, ObservedAt: staleAt,
	}); err != nil {
		t.Fatal(err)
	}
	if err := observeManifest(ctx, models.RegistryManifest{
		Repository: manifest.Repository, Digest: manifest.Digest, MediaType: manifest.MediaType,
		Size: manifest.Size, ObservedAt: deletedAt,
	}); err != nil {
		t.Fatal(err)
	}
	gotManifest, err := model.Query[models.RegistryManifest]().
		WhereEq("repository", manifest.Repository).WhereEq("digest", manifest.Digest).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if gotManifest.DeletedAt == nil || !gotManifest.ObservedAt.Equal(deletedAt) {
		t.Fatalf("stale manifest observation resurrected deleted content: %+v", gotManifest)
	}
	gotTag, err = model.Query[models.RegistryTag]().WhereEq("repository", tag.Repository).WhereEq("tag", tag.Tag).First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if gotTag.DeletedAt == nil || !gotTag.ObservedAt.Equal(deletedAt) {
		t.Fatalf("manifest deletion did not fence stale tag observations: %+v", gotTag)
	}
}
