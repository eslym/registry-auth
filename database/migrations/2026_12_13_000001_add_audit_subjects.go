package migrations

import (
	"context"
	"strconv"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

type oldAuditEvent struct {
	ID      int64
	Actor   string
	Target  string
	Event   string
	Outcome string
}

func addAuditSubjects(ctx context.Context) error {
	if err := schema.Alter(ctx, "security_audit_events", func(table *schema.Blueprint) {
		table.NullableMorphs("actor")
		table.NullableMorphs("target")
	}); err != nil {
		return err
	}

	rows := db.Table("security_audit_events").Select("id", "actor", "target", "event", "outcome")
	for batch, err := range rows.ChunkByID[oldAuditEvent](ctx, 500, "id") {
		if err != nil {
			return err
		}
		for _, row := range batch {
			values := db.Values{}
			setAuditSubject(values, "actor", "user", row.Actor)
			switch row.Event {
			case "groups.created", "groups.updated", "groups.deleted", "group_authorization_rules.updated":
				setAuditSubject(values, "target", "group", row.Target)
			case "user.updated", "user.disabled", "user.demoted":
				ref, _, composite := strings.Cut(row.Target, " (")
				setAuditSubject(values, "target", "user", ref)
				if composite {
					delete(values, "target") // Keep the historical email alongside the stable ID.
				}
			case "bootstrap", "account.recovery.local":
				if row.Outcome == "success" {
					setAuditSubject(values, "target", "user", row.Target)
				}
			case "pat.created":
				if row.Outcome == "rejected" {
					setAuditSubject(values, "target", "user", row.Target)
				}
			case "user.created", "user.deleted", "invitation.issued", "account.recovery.invitation_issued",
				"login", "enrollment", "credential.confirmed", "password.changed", "account.recovery.completed",
				"authorization_rules.updated", "group_memberships.updated":
				setAuditSubject(values, "target", "user", row.Target)
			}
			if len(values) > 0 {
				if _, err := db.Table("security_audit_events").WhereEq("id", row.ID).Update(ctx, values); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// A historical email can belong to another account today. Only carry forward explicit IDs.
func setAuditSubject(values db.Values, column, kind, value string) {
	raw := strings.TrimPrefix(value, kind+":")
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != raw {
		return
	}
	values[column+"_type"] = kind
	values[column+"_id"] = id
	values[column] = ""
}
