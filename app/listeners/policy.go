package listeners

import (
	"context"

	laravel "go.laravel.com"

	"github.com/eslym/registry-auth/app/events"
	"github.com/eslym/registry-auth/app/registry"
)

var policyListeners = []laravel.Listener{
	laravel.ListenAtDispatch(func(ctx context.Context, e events.PersonalAccessTokenCreated) error {
		target := literal(e.TokenID)
		if e.TokenID == "" {
			target = user(e.ActorID)
		}
		return record(ctx, user(e.ActorID), target, "pat.created", e.Outcome)
	}),
	laravel.ListenAtDispatch(func(ctx context.Context, e events.PersonalAccessTokenRevoked) error {
		return record(ctx, user(e.ActorID), literal(e.TokenID), "pat.revoked", e.Outcome)
	}),
	laravel.ListenAtDispatch(func(ctx context.Context, e events.PersonalAccessTokenPaused) error {
		return record(ctx, user(e.ActorID), literal(e.TokenID), "pat.paused", e.Outcome)
	}),
	laravel.ListenAtDispatch(func(ctx context.Context, e events.PersonalAccessTokenResumed) error {
		return record(ctx, user(e.ActorID), literal(e.TokenID), "pat.resumed", e.Outcome)
	}),
	laravel.ListenAtDispatch(func(ctx context.Context, e events.UserAuthorizationRulesUpdated) error {
		return record(ctx, user(e.ActorID), user(e.UserID), "authorization_rules.updated", e.Outcome)
	}),
	laravel.ListenAtDispatch(func(ctx context.Context, e events.AnonymousPolicyUpdated) error {
		return record(ctx, user(e.ActorID), literal(registry.AnonymousPrincipalID), "anonymous_policy.updated", e.Outcome)
	}),
	laravel.ListenAtDispatch(func(ctx context.Context, e events.GroupCreated) error {
		target := group(e.GroupID)
		if e.GroupID == 0 {
			target = literal("groups")
		}
		return record(ctx, groupActor(e.ActorID), target, "groups.created", e.Outcome)
	}),
	laravel.ListenAtDispatch(func(ctx context.Context, e events.GroupUpdated) error {
		return record(ctx, groupActor(e.ActorID), groupTarget(e.GroupID), "groups.updated", e.Outcome)
	}),
	laravel.ListenAtDispatch(func(ctx context.Context, e events.GroupDeleted) error {
		return record(ctx, groupActor(e.ActorID), groupTarget(e.GroupID), "groups.deleted", e.Outcome)
	}),
	laravel.ListenAtDispatch(func(ctx context.Context, e events.GroupAuthorizationRulesUpdated) error {
		return record(ctx, groupActor(e.ActorID), groupTarget(e.GroupID), "group_authorization_rules.updated", e.Outcome)
	}),
	laravel.ListenAtDispatch(func(ctx context.Context, e events.GroupMembershipsUpdated) error {
		target := user(e.UserID)
		if e.UserID == 0 {
			target = literal("unknown")
		}
		return record(ctx, groupActor(e.ActorID), target, "group_memberships.updated", e.Outcome)
	}),
}

func groupActor(id int64) reference {
	if id == 0 {
		return literal("anonymous")
	}
	return user(id)
}

func groupTarget(id int64) reference {
	if id == 0 {
		return literal("unknown")
	}
	return group(id)
}
