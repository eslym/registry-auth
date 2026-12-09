package registry

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/distribution/distribution/v3/manifest/manifestlist"
	"github.com/distribution/distribution/v3/manifest/schema2"
	"github.com/distribution/distribution/v3/notifications"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

func receiveEvents(database *db.DB) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var envelope struct {
			Events []json.RawMessage `json:"events"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&envelope); err != nil {
			http.Error(w, "invalid registry event", http.StatusBadRequest)
			return
		}
		ctx := database.Context(r.Context())
		for _, encoded := range envelope.Events {
			var event notifications.Event
			if err := json.Unmarshal(encoded, &event); err != nil {
				http.Error(w, "invalid registry event", http.StatusBadRequest)
				return
			}
			if err := projectEvent(ctx, event); err != nil {
				slog.ErrorContext(r.Context(), "registry browsing projection failed", "action", event.Action, "repository", event.Target.Repository, "error", err)
				http.Error(w, "projection unavailable", http.StatusInternalServerError)
				return
			}
		}
		w.WriteHeader(http.StatusAccepted)
	})
}

func projectTagAssignment(ctx context.Context, repository, tag string, descriptor v1.Descriptor) error {
	now := date.Now(ctx)
	if err := observeRepository(ctx, repository, now); err != nil {
		return err
	}
	if err := observeManifest(ctx, models.RegistryManifest{
		Repository: repository, Digest: descriptor.Digest.String(),
		MediaType: descriptor.MediaType, Size: descriptor.Size, ObservedAt: now,
	}); err != nil {
		return err
	}
	return observeTag(ctx, repository, tag, descriptor.Digest.String(), now)
}

func projectTagDeletion(ctx context.Context, repository, tag string) error {
	return markTagDeleted(ctx, repository, tag, date.Now(ctx))
}

func projectEvent(ctx context.Context, event notifications.Event) error {
	if event.Target.Repository == "" {
		return nil
	}
	now := event.Timestamp.UTC()
	repository := event.Target.Repository

	switch event.Action {
	case notifications.EventActionPush:
		if event.Target.Digest == "" || !isManifestMediaType(event.Target.MediaType) {
			return nil
		}
		if event.Target.Tag == "" {
			if err := observeRepository(ctx, repository, now); err != nil {
				return err
			}
			if err := observeManifest(ctx, models.RegistryManifest{
				Repository: repository,
				Digest:     event.Target.Digest.String(),
				MediaType:  event.Target.MediaType,
				Size:       event.Target.Size,
				ObservedAt: now,
			}); err != nil {
				return err
			}
		}
		for _, reference := range event.Target.References {
			platform := reference.Platform
			var osName, architecture, variant string
			if platform != nil {
				osName, architecture, variant = platform.OS, platform.Architecture, platform.Variant
			}
			if err := observeReference(ctx, models.RegistryManifestReference{
				Repository:     repository,
				ManifestDigest: event.Target.Digest.String(),
				ChildDigest:    reference.Digest.String(),
				MediaType:      reference.MediaType,
				Size:           reference.Size,
				OS:             osName,
				Architecture:   architecture,
				Variant:        variant,
				ObservedAt:     now,
			}); err != nil {
				return err
			}
		}
	case notifications.EventActionDelete:
		if err := observeRepository(ctx, repository, now); err != nil {
			return err
		}
		if event.Target.Tag != "" {
			return markTagDeleted(ctx, repository, event.Target.Tag, now)
		}
		if event.Target.Digest != "" {
			return markManifestDeleted(ctx, repository, event.Target.Digest.String(), now)
		}
		return markRepositoryDeleted(ctx, repository, now)
	}
	return nil
}

func isManifestMediaType(mediaType string) bool {
	switch mediaType {
	case schema2.MediaTypeManifest, manifestlist.MediaTypeManifestList,
		v1.MediaTypeImageManifest, v1.MediaTypeImageIndex:
		return true
	default:
		return false
	}
}

func observeRepository(ctx context.Context, name string, now time.Time) error {
	row, err := model.Query[models.RegistryRepository]().WhereEq("name", name).First(ctx)
	if db.IsNotFound(err) {
		row = models.RegistryRepository{Name: name, ObservedAt: now}
		if createErr := model.Create(ctx, &row); createErr == nil {
			return nil
		} else {
			existing, findErr := model.Query[models.RegistryRepository]().WhereEq("name", name).First(ctx)
			if findErr != nil {
				return fmt.Errorf("create registry repository projection: %w", createErr)
			}
			row = existing
		}
	}
	if err != nil {
		return fmt.Errorf("find registry repository projection: %w", err)
	}
	if row.ObservedAt.After(now) {
		return nil
	}
	row.ObservedAt, row.DeletedAt = now, nil
	return model.Save(ctx, &row)
}

func observeManifest(ctx context.Context, next models.RegistryManifest) error {
	row, err := model.Query[models.RegistryManifest]().WhereEq("repository", next.Repository).WhereEq("digest", next.Digest).First(ctx)
	if db.IsNotFound(err) {
		if createErr := model.Create(ctx, &next); createErr == nil {
			return nil
		} else {
			existing, findErr := model.Query[models.RegistryManifest]().WhereEq("repository", next.Repository).WhereEq("digest", next.Digest).First(ctx)
			if findErr != nil {
				return fmt.Errorf("create registry manifest projection: %w", createErr)
			}
			row = existing
		}
	}
	if err != nil {
		return fmt.Errorf("find registry manifest projection: %w", err)
	}
	if row.ObservedAt.After(next.ObservedAt) {
		return nil
	}
	row.MediaType, row.Size, row.ObservedAt, row.DeletedAt = next.MediaType, next.Size, next.ObservedAt, nil
	return model.Save(ctx, &row)
}

func observeTag(ctx context.Context, repository, tag, digest string, now time.Time) error {
	row, err := model.Query[models.RegistryTag]().WhereEq("repository", repository).WhereEq("tag", tag).First(ctx)
	if db.IsNotFound(err) {
		row = models.RegistryTag{Repository: repository, Tag: tag, Digest: digest, ObservedAt: now}
		if createErr := model.Create(ctx, &row); createErr == nil {
			return nil
		} else {
			existing, findErr := model.Query[models.RegistryTag]().WhereEq("repository", repository).WhereEq("tag", tag).First(ctx)
			if findErr != nil {
				return fmt.Errorf("create registry tag projection: %w", createErr)
			}
			row = existing
		}
	}
	if err != nil {
		return fmt.Errorf("find registry tag projection: %w", err)
	}
	if row.ObservedAt.After(now) {
		return nil
	}
	row.Digest, row.ObservedAt, row.DeletedAt = digest, now, nil
	return model.Save(ctx, &row)
}

func observeReference(ctx context.Context, next models.RegistryManifestReference) error {
	row, err := model.Query[models.RegistryManifestReference]().
		WhereEq("repository", next.Repository).
		WhereEq("manifest_digest", next.ManifestDigest).
		WhereEq("child_digest", next.ChildDigest).First(ctx)
	if db.IsNotFound(err) {
		if createErr := model.Create(ctx, &next); createErr == nil {
			return nil
		} else {
			existing, findErr := model.Query[models.RegistryManifestReference]().
				WhereEq("repository", next.Repository).
				WhereEq("manifest_digest", next.ManifestDigest).
				WhereEq("child_digest", next.ChildDigest).First(ctx)
			if findErr != nil {
				return fmt.Errorf("create registry manifest relationship projection: %w", createErr)
			}
			row = existing
		}
	}
	if err != nil {
		return fmt.Errorf("find registry manifest relationship projection: %w", err)
	}
	if row.ObservedAt.After(next.ObservedAt) {
		return nil
	}
	row.MediaType, row.Size, row.OS, row.Architecture, row.Variant, row.ObservedAt =
		next.MediaType, next.Size, next.OS, next.Architecture, next.Variant, next.ObservedAt
	return model.Save(ctx, &row)
}

func markTagDeleted(ctx context.Context, repository, tag string, now time.Time) error {
	row, err := model.Query[models.RegistryTag]().WhereEq("repository", repository).WhereEq("tag", tag).First(ctx)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find deleted registry tag projection: %w", err)
	}
	if row.ObservedAt.After(now) {
		return nil
	}
	row.DeletedAt = &now
	return model.Save(ctx, &row)
}

func markManifestDeleted(ctx context.Context, repository, digest string, now time.Time) error {
	row, err := model.Query[models.RegistryManifest]().WhereEq("repository", repository).WhereEq("digest", digest).First(ctx)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find deleted registry manifest projection: %w", err)
	}
	if row.ObservedAt.After(now) {
		return nil
	}
	row.DeletedAt = &now
	if err := model.Save(ctx, &row); err != nil {
		return err
	}
	tags, err := model.Query[models.RegistryTag]().WhereEq("repository", repository).WhereEq("digest", digest).Get(ctx)
	if err != nil {
		return fmt.Errorf("find tags for deleted registry manifest projection: %w", err)
	}
	for _, tag := range tags {
		tag.DeletedAt = &now
		if err := model.Save(ctx, &tag); err != nil {
			return err
		}
	}
	return nil
}

func markRepositoryDeleted(ctx context.Context, name string, now time.Time) error {
	row, err := model.Query[models.RegistryRepository]().WhereEq("name", name).First(ctx)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find deleted registry repository projection: %w", err)
	}
	if row.ObservedAt.After(now) {
		return nil
	}
	row.DeletedAt = &now
	return model.Save(ctx, &row)
}
