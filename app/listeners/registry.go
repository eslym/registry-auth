package listeners

import (
	"context"

	laravel "go.laravel.com"

	"github.com/eslym/registry-auth/app/events"
)

var registryListeners = []laravel.Listener{
	laravel.ListenAtDispatch(func(ctx context.Context, e events.RepositoryTagDeletion) error {
		return record(ctx, user(e.UserID), literal(e.Repository+":"+e.Tag), "repository.tag.deleted", e.Outcome)
	}),
	laravel.ListenAtDispatch(func(ctx context.Context, e events.RepositoryManifestDeletion) error {
		return record(ctx, user(e.UserID), literal(e.Repository+"@"+e.Digest), "repository.manifest.deleted", e.Outcome)
	}),
	laravel.ListenAtDispatch(func(ctx context.Context, e events.RegistryMaintenanceTransition) error {
		name := "maintenance.recovered"
		if e.Outcome == events.Failure {
			name = "maintenance.failed"
		} else if e.Blocked {
			name = "maintenance.blocked"
		}
		return record(ctx, user(e.UserID), literal("registry"), name, e.Outcome)
	}),
	laravel.ListenAtDispatch(func(ctx context.Context, e events.RegistryGarbageCollection) error {
		return record(ctx, user(e.UserID), literal("registry"), "maintenance.garbage_collected", e.Outcome)
	}),
}
