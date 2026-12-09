package maintenance

import (
	"context"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/models"
	"app/services"
)

type Change struct {
	Action string `json:"action"`
}

func (f *Change) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Action, rule.Required, rule.In("block", "recover")))
}

func Index(r *web.Request) *web.Response {
	if err := authorize(r); err != nil {
		return web.Fail(err)
	}
	state, err := model.Find[models.RegistryMaintenance](r, 1)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Admin/Maintenance/Index", inertia.Props{
		"blocked": state.Blocked, "ready": state.Ready, "actor": state.Actor,
		"outcome": state.Outcome, "updated_at_unix": state.UpdatedAtUnix,
	})
}

func Status(r *web.Request) *web.Response {
	if err := authorize(r); err != nil {
		return web.Fail(err)
	}
	state, err := model.Find[models.RegistryMaintenance](r, 1)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(state)
}

func Update(r *web.Request) *web.Response {
	if err := authorize(r); err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[Change]()
	if err != nil {
		return web.Fail(err)
	}
	user := models.CurrentUser(r)
	blocked := form.Action == "block"
	registry := services.From(r).Registry
	if registry == nil {
		return web.Abort(503)
	}
	if err := registry.SetMaintenance(r, blocked, user.Email); err != nil {
		return web.Fail(err)
	}
	return web.Redirect("/admin/maintenance")
}

func authorize(r *web.Request) error {
	return auth.Authorize(r, func(_ context.Context, user *models.User) error {
		return auth.Allow(user.Administrator)
	})
}
