package listeners

import (
	"context"
	"fmt"

	"go.laravel.com/date"
	"go.laravel.com/model"

	"github.com/eslym/registry-auth/app/events"
	"github.com/eslym/registry-auth/app/models"
)

type reference struct {
	kind    *string
	id      *int64
	literal string
}

func user(id int64) reference {
	kind := model.MorphName[models.User]()
	return reference{kind: &kind, id: &id}
}

func group(id int64) reference {
	kind := model.MorphName[models.Group]()
	return reference{kind: &kind, id: &id}
}

func literal(value string) reference { return reference{literal: value} }

func record(ctx context.Context, actor, target reference, name string, outcome events.Outcome) error {
	entry := models.SecurityAuditEvent{
		ActorType: actor.kind, ActorID: actor.id, ActorLiteral: actor.literal,
		TargetType: target.kind, TargetID: target.id, TargetLiteral: target.literal,
		Event: name, Outcome: string(outcome), OccurredAt: date.Now(ctx).Unix(),
	}
	if err := model.Create(ctx, &entry); err != nil {
		return fmt.Errorf("record %s: %w", name, err)
	}
	return nil
}
