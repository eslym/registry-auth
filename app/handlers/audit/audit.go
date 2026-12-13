package audit

import (
	"context"
	"strconv"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"github.com/eslym/registry-auth/app/models"
)

func Index(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ViewSecurityAuditHistory()); err != nil {
		return web.Fail(err)
	}

	eventPage, err := model.Query[models.SecurityAuditEvent]().
		OrderByDesc("occurred_at").
		OrderByDesc("id").
		SimplePaginate(r, r.Page(50))
	if err != nil {
		return web.Fail(err)
	}

	events := eventPage.Items()
	if err := resolveLabels(r, events); err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Audit/Index", inertia.Props{
		"events":      events,
		"previousURL": eventPage.PreviousPageURL(),
		"nextURL":     eventPage.NextPageURL(),
	})
}

func resolveLabels(ctx context.Context, events []models.SecurityAuditEvent) error {
	var userIDs, groupIDs []int64
	labels := map[string]string{"local-operator": "Local operator"}
	for _, event := range events {
		for _, ref := range []string{legacyUser(event.Actor), targetReference(event)} {
			if _, seen := labels[ref]; seen {
				continue
			}
			kind, raw, ok := strings.Cut(ref, ":")
			if !ok {
				continue
			}
			id, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || id <= 0 {
				continue
			}
			switch kind {
			case "user":
				userIDs = append(userIDs, id)
				labels[ref] = "User #" + raw
			case "group":
				groupIDs = append(groupIDs, id)
				labels[ref] = "Group #" + raw
			}
		}
	}
	if len(userIDs) > 0 {
		rows, err := model.Query[models.User]().Select("id", "email").WhereIn("id", userIDs).Get[models.User](ctx)
		if err != nil {
			return err
		}
		for _, user := range rows {
			labels[models.AuditUser(user.ID)] = user.Email
		}
	}
	if len(groupIDs) > 0 {
		rows, err := model.Query[models.Group]().WhereIn("id", groupIDs).Get(ctx)
		if err != nil {
			return err
		}
		for _, group := range rows {
			labels[models.AuditGroup(group.ID)] = group.Name
		}
	}
	for i := range events {
		if label, ok := labels[legacyUser(events[i].Actor)]; ok {
			events[i].Actor = label
		}
		if label, ok := labels[targetReference(events[i])]; ok {
			events[i].Target = label
		}
	}
	return nil
}

// Older events stored bare IDs. Never infer a past account from a reusable email address.
func legacyUser(value string) string {
	if id, err := strconv.ParseInt(value, 10, 64); err == nil && id > 0 {
		return models.AuditUser(id)
	}
	return value
}

func targetReference(event models.SecurityAuditEvent) string {
	// A repository tag such as user:1 is a literal, not an account reference.
	if strings.HasPrefix(event.Event, "repository.") {
		return ""
	}
	switch event.Event {
	case "account.recovery.local", "bootstrap":
		if event.Outcome == "rejected" {
			return "" // Unresolved operator input.
		}
	case "user.updated", "user.disabled", "user.demoted":
		// Earlier user edits stored "user:<id> (<email>)".
		if ref, _, ok := strings.Cut(event.Target, " ("); ok && strings.HasPrefix(ref, "user:") {
			return ref
		}
	case "groups.created", "groups.updated", "groups.deleted", "group_authorization_rules.updated":
		if id, err := strconv.ParseInt(event.Target, 10, 64); err == nil && id > 0 {
			return models.AuditGroup(id)
		}
	case "pat.created":
		if event.Outcome == "rejected" {
			return legacyUser(event.Target)
		}
	case "login", "enrollment", "credential.confirmed", "password.changed", "account.recovery.completed",
		"authorization_rules.updated", "group_memberships.updated":
		return legacyUser(event.Target)
	}
	return event.Target
}
