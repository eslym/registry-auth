package models

import (
	"context"
	"strconv"

	"go.laravel.com/auth"
)

type SecurityAuditEvent struct {
	ID         int64  `json:"id"`
	Actor      string `json:"actor"`
	Target     string `json:"target"`
	Event      string `json:"event"`
	Outcome    string `json:"outcome"`
	OccurredAt int64  `json:"occurred_at"`
}

func (SecurityAuditEvent) TableName() string { return "security_audit_events" }

func AuditUser(id int64) string  { return "user:" + strconv.FormatInt(id, 10) }
func AuditGroup(id int64) string { return "group:" + strconv.FormatInt(id, 10) }

func ViewSecurityAuditHistory() auth.Ability[User] {
	return func(_ context.Context, user *User) error {
		return auth.Allow(user.Administrator)
	}
}
