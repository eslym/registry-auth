package audit

import (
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

	return inertia.Render("Audit/Index", inertia.Props{
		"events":      eventPage.Items(),
		"previousURL": eventPage.PreviousPageURL(),
		"nextURL":     eventPage.NextPageURL(),
	})
}
