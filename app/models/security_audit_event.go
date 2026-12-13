package models

import (
	"context"
	"fmt"

	"go.laravel.com/auth"
)

type AuditSubject interface{ auditLabel() string }

func (u *User) auditLabel() string  { return u.Email }
func (g *Group) auditLabel() string { return g.Name }

type SecurityAuditEvent struct {
	ID            int64        `json:"id"`
	ActorType     *string      `json:"actor_type"`
	ActorID       *int64       `json:"actor_id"`
	ActorLiteral  string       `json:"actor" db:"actor"`
	Actor         AuditSubject `json:"-" model:"morph_to"`
	TargetType    *string      `json:"target_type"`
	TargetID      *int64       `json:"target_id"`
	TargetLiteral string       `json:"target" db:"target"`
	Target        AuditSubject `json:"-" model:"morph_to"`
	Event         string       `json:"event"`
	Outcome       string       `json:"outcome"`
	OccurredAt    int64        `json:"occurred_at"`
}

func (SecurityAuditEvent) TableName() string { return "security_audit_events" }

func (e SecurityAuditEvent) ActorLabel() string {
	if e.ActorLiteral == "local-operator" {
		return "Local operator"
	}
	return auditLabel(e.Actor, e.ActorType, e.ActorID, e.ActorLiteral)
}

func (e SecurityAuditEvent) TargetLabel() string {
	return auditLabel(e.Target, e.TargetType, e.TargetID, e.TargetLiteral)
}

func auditLabel(subject AuditSubject, kind *string, id *int64, literal string) string {
	if subject != nil {
		return subject.auditLabel()
	}
	if kind == nil || id == nil {
		return literal
	}
	if *kind == "group" {
		return fmt.Sprintf("Group #%d", *id)
	}
	return fmt.Sprintf("User #%d", *id)
}

func ViewSecurityAuditHistory() auth.Ability[User] {
	return func(_ context.Context, user *User) error {
		return auth.Allow(user.Administrator)
	}
}
