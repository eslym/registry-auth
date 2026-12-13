package audit

import (
	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"github.com/eslym/registry-auth/app/models"
)

type historyEntry struct {
	ID         int64  `json:"id"`
	Actor      string `json:"actor"`
	Target     string `json:"target"`
	Event      string `json:"event"`
	Outcome    string `json:"outcome"`
	OccurredAt int64  `json:"occurred_at"`
}

func Index(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.ViewSecurityAuditHistory()); err != nil {
		return web.Fail(err)
	}

	page, err := model.Query[models.SecurityAuditEvent]().
		With("actor", "target").
		OrderByDesc("occurred_at").
		OrderByDesc("id").
		SimplePaginate(r, r.Page(50))
	if err != nil {
		return web.Fail(err)
	}

	entries := make([]historyEntry, 0, len(page.Items()))
	for _, event := range page.Items() {
		entries = append(entries, historyEntry{
			ID: event.ID, Actor: event.ActorLabel(), Target: event.TargetLabel(),
			Event: event.Event, Outcome: event.Outcome, OccurredAt: event.OccurredAt,
		})
	}
	return inertia.Render("Audit/Index", inertia.Props{
		"events":      entries,
		"previousURL": page.PreviousPageURL(),
		"nextURL":     page.NextPageURL(),
	})
}
