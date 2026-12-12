package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/distribution/distribution/v3"
	"github.com/distribution/distribution/v3/manifest/manifestlist"
	"github.com/distribution/distribution/v3/manifest/schema2"
	"github.com/distribution/distribution/v3/notifications"
	storagedriver "github.com/distribution/distribution/v3/registry/storage/driver"
	"github.com/distribution/reference"
	godigest "github.com/opencontainers/go-digest"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"github.com/eslym/registry-auth/app/models"
)

func reconcileProjection(ctx context.Context, namespace interface {
	Repository(context.Context, reference.Named) (distribution.Repository, error)
	Repositories(context.Context, []string, string) (int, error)
}, database *db.DB) error {
	now := date.Now(ctx)
	seenRepositories := make(map[string]bool)
	last := ""
	for {
		names := make([]string, 100)
		n, err := namespace.Repositories(ctx, names, last)
		var missing storagedriver.PathNotFoundError
		if err != nil && !errors.As(err, &missing) && err != io.EOF {
			return fmt.Errorf("enumerate registry repositories: %w", err)
		}
		for _, name := range names[:n] {
			seenRepositories[name] = true
			if err := reconcileRepository(ctx, namespace, name, now); err != nil {
				return err
			}
			last = name
		}
		if err == io.EOF || n == 0 || errors.As(err, &missing) {
			break
		}
	}
	for repositories, err := range model.Query[models.RegistryRepository]().ChunkByID(database.Context(ctx), 100) {
		if err != nil {
			return fmt.Errorf("read repository browsing projection: %w", err)
		}
		for _, repository := range repositories {
			if !seenRepositories[repository.Name] && repository.DeletedAt == nil && !repository.ObservedAt.After(now) {
				if err := markRepositoryDeleted(database.Context(ctx), repository.Name, now); err != nil {
					return err
				}
				if err := markRepositoryContentDeleted(database.Context(ctx), repository.Name, now); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func reconcileRepository(ctx context.Context, namespace interface {
	Repository(context.Context, reference.Named) (distribution.Repository, error)
}, name string, now time.Time) error {
	repositoryRef, err := reference.WithName(name)
	if err != nil {
		return fmt.Errorf("parse registry repository name: %w", err)
	}
	repository, err := namespace.Repository(ctx, repositoryRef)
	if err != nil {
		return fmt.Errorf("open registry repository %q: %w", name, err)
	}
	if err := observeRepository(ctx, name, now); err != nil {
		return err
	}
	manifests, err := repository.Manifests(ctx)
	if err != nil {
		return fmt.Errorf("open manifests for %q: %w", name, err)
	}
	tagService := repository.Tags(ctx)
	tags, err := tagService.All(ctx)
	var unknown distribution.ErrRepositoryUnknown
	if errors.As(err, &unknown) {
		tags, err = nil, nil
	}
	if err != nil {
		return fmt.Errorf("list tags for %q: %w", name, err)
	}
	liveTags := make(map[string]struct{}, len(tags))
	for _, tag := range tags {
		descriptor, err := tagService.Get(ctx, tag)
		if err != nil {
			return fmt.Errorf("read tag %q in %q: %w", tag, name, err)
		}
		liveTags[tag] = struct{}{}
		if err := projectTagAssignmentAt(ctx, name, tag, descriptor, now); err != nil {
			return err
		}
	}
	liveManifests := make(map[string]bool)
	enumerator, ok := manifests.(distribution.ManifestEnumerator)
	if !ok {
		return fmt.Errorf("manifest service for %q cannot enumerate stored content", name)
	}
	if err := enumerator.Enumerate(ctx, func(dgst godigest.Digest) error {
		manifest, err := manifests.Get(ctx, dgst)
		if err != nil {
			return fmt.Errorf("read manifest %s in %q: %w", dgst, name, err)
		}
		mediaType, payload, err := manifest.Payload()
		if err != nil {
			return fmt.Errorf("read manifest payload %s in %q: %w", dgst, name, err)
		}
		liveManifests[dgst.String()] = true
		if err := observeManifest(ctx, models.RegistryManifest{
			Repository: name, Digest: dgst.String(), MediaType: mediaType, Size: int64(len(payload)), ObservedAt: now,
		}); err != nil {
			return err
		}
		projected, err := model.Query[models.RegistryManifest]().
			WhereEq("repository", name).WhereEq("digest", dgst.String()).First(ctx)
		if err != nil {
			return err
		}
		if projected.DeletedAt != nil && !projected.ObservedAt.Before(now) {
			return nil
		}
		var index struct {
			Manifests []v1.Descriptor `json:"manifests"`
		}
		if err := json.Unmarshal(payload, &index); err != nil {
			return fmt.Errorf("decode manifest relationships %s in %q: %w", dgst, name, err)
		}
		if err := reconcileReferences(ctx, name, dgst.String(), index.Manifests, now); err != nil {
			return err
		}
		return nil
	}); err != nil {
		return fmt.Errorf("enumerate manifests for %q: %w", name, err)
	}
	for existingTags, err := range model.Query[models.RegistryTag]().WhereEq("repository", name).ChunkByID(ctx, 100) {
		if err != nil {
			return err
		}
		for _, tag := range existingTags {
			if _, ok := liveTags[tag.Tag]; !ok && tag.DeletedAt == nil && !tag.ObservedAt.After(now) {
				if err := markTagDeleted(ctx, name, tag.Tag, now); err != nil {
					return err
				}
			}
		}
	}
	for existingManifests, err := range model.Query[models.RegistryManifest]().WhereEq("repository", name).ChunkByID(ctx, 100) {
		if err != nil {
			return err
		}
		for _, manifest := range existingManifests {
			if !liveManifests[manifest.Digest] && manifest.DeletedAt == nil && !manifest.ObservedAt.After(now) {
				if err := markManifestDeleted(ctx, name, manifest.Digest, now); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func reconcileReferences(ctx context.Context, repository, parent string, descriptors []v1.Descriptor, now time.Time) error {
	existing, err := model.Query[models.RegistryManifestReference]().
		WhereEq("repository", repository).WhereEq("manifest_digest", parent).Get(ctx)
	if err != nil {
		return err
	}
	for _, descriptor := range descriptors {
		var osName, architecture, variant string
		if descriptor.Platform != nil {
			osName, architecture, variant = descriptor.Platform.OS, descriptor.Platform.Architecture, descriptor.Platform.Variant
		}
		next := models.RegistryManifestReference{
			Repository: repository, ManifestDigest: parent, ChildDigest: descriptor.Digest.String(),
			MediaType: descriptor.MediaType, Size: descriptor.Size, OS: osName, Architecture: architecture,
			Variant: variant, ObservedAt: now,
		}
		if err := observeReference(ctx, next); err != nil {
			return err
		}
	}
	for _, row := range existing {
		found := slices.ContainsFunc(descriptors, func(descriptor v1.Descriptor) bool {
			return descriptor.Digest.String() == row.ChildDigest
		})
		if !found && !row.ObservedAt.After(now) {
			if err := model.Delete(ctx, &row); err != nil {
				return err
			}
		}
	}
	return nil
}

func markRepositoryContentDeleted(ctx context.Context, repository string, now time.Time) error {
	for tags, err := range model.Query[models.RegistryTag]().WhereEq("repository", repository).ChunkByID(ctx, 100) {
		if err != nil {
			return err
		}
		for _, tag := range tags {
			if err := markTagDeleted(ctx, repository, tag.Tag, now); err != nil {
				return err
			}
		}
	}
	for manifests, err := range model.Query[models.RegistryManifest]().WhereEq("repository", repository).ChunkByID(ctx, 100) {
		if err != nil {
			return err
		}
		for _, manifest := range manifests {
			if err := markManifestDeleted(ctx, repository, manifest.Digest, now); err != nil {
				return err
			}
		}
	}
	return nil
}

func receiveEvents(database *db.DB, status *projectionStatus) http.Handler {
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
				status.set("failed")
				slog.ErrorContext(r.Context(), "registry browsing projection failed", "action", event.Action, "repository", event.Target.Repository, "status", "failed")
				http.Error(w, "projection unavailable", http.StatusInternalServerError)
				return
			}
		}
		w.WriteHeader(http.StatusAccepted)
	})
}

func projectTagAssignment(ctx context.Context, repository, tag string, descriptor v1.Descriptor) error {
	return projectTagAssignmentAt(ctx, repository, tag, descriptor, date.Now(ctx))
}

func projectTagAssignmentAt(ctx context.Context, repository, tag string, descriptor v1.Descriptor, now time.Time) error {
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
	if row.ObservedAt.After(now) || row.DeletedAt != nil && !row.ObservedAt.Before(now) {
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
	if row.ObservedAt.After(next.ObservedAt) || row.DeletedAt != nil && !row.ObservedAt.Before(next.ObservedAt) {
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
	if row.ObservedAt.After(now) || row.DeletedAt != nil && !row.ObservedAt.Before(now) {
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
	row.ObservedAt, row.DeletedAt = now, &now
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
	row.ObservedAt, row.DeletedAt = now, &now
	if err := model.Save(ctx, &row); err != nil {
		return err
	}
	for references, err := range model.Query[models.RegistryManifestReference]().
		WhereEq("repository", repository).WhereEq("manifest_digest", digest).ChunkByID(ctx, 100) {
		if err != nil {
			return fmt.Errorf("find relationships for deleted registry manifest projection: %w", err)
		}
		for _, reference := range references {
			if err := model.Delete(ctx, &reference); err != nil {
				return err
			}
		}
	}
	for tags, err := range model.Query[models.RegistryTag]().
		WhereEq("repository", repository).WhereEq("digest", digest).ChunkByID(ctx, 100) {
		if err != nil {
			return fmt.Errorf("find tags for deleted registry manifest projection: %w", err)
		}
		for _, tag := range tags {
			if tag.ObservedAt.After(now) {
				continue
			}
			tag.ObservedAt, tag.DeletedAt = now, &now
			if err := model.Save(ctx, &tag); err != nil {
				return err
			}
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
	row.ObservedAt, row.DeletedAt = now, &now
	return model.Save(ctx, &row)
}
