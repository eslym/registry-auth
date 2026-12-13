package maintenance

import (
	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/eslym/registry-auth/app/models"
	"github.com/eslym/registry-auth/app/services"
)

type Change struct {
	Action string `json:"action"`
}

func (f *Change) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Action, rule.Required, rule.In("block", "recover", "gc")))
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
	registry := services.From(r).Registry
	if registry == nil {
		return web.Abort(503)
	}
	if form.Action == "gc" {
		err = registry.GarbageCollect(r, models.AuditUser(user.ID))
	} else {
		err = registry.SetMaintenance(r, form.Action == "block", models.AuditUser(user.ID))
	}
	if err != nil {
		return web.Fail(err)
	}
	return web.Redirect("/admin/maintenance")
}

func authorize(r *web.Request) error {
	return auth.Authorize(r, models.AdministerRegistryMaintenance())
}
