package anonymouspolicy

import (
	"context"
	"encoding/json"
	"fmt"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/eslym/registry-auth/app/actions"
	"github.com/eslym/registry-auth/app/models"
	"github.com/eslym/registry-auth/app/registry"
)

type UpdateInput struct {
	AuthorizationRules []registry.AuthorizationRule `json:"rules"`
	CatalogEnabled     *bool                        `json:"catalog_enabled"`
}

func (f *UpdateInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.AuthorizationRules, registry.ValidAnonymousAuthorizationRules{}),
		rule.Field(&f.CatalogEnabled, rule.Required),
	)
}

func Edit(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.AdministerUsers()); err != nil {
		return web.Fail(err)
	}
	policy, err := registry.ReadAnonymousPolicy(r)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("AnonymousPolicy/Edit", inertia.Props{
		"rules":          policy.Rules,
		"catalogEnabled": policy.CatalogEnabled,
	})
}

func Update(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.AdministerUsers()); err != nil {
		return web.Fail(err)
	}
	actor := models.CurrentUser(r)
	input, err := r.Validate[UpdateInput]()
	if err != nil {
		if auditErr := actions.AuditAuthentication(r, models.AuditUser(actor.ID), registry.AnonymousPrincipalID, "anonymous_policy.updated", "rejected"); auditErr != nil {
			return web.Fail(auditErr)
		}
		return web.Fail(err)
	}
	encoded, err := json.Marshal(input.AuthorizationRules)
	if err != nil {
		return web.Fail(fmt.Errorf("encode anonymous policy: %w", err))
	}

	err = db.Transaction(r, func(ctx context.Context) error {
		existing, err := model.Query[models.AnonymousRegistryPolicy]().WhereEq("id", 1).First(ctx)
		if db.IsNotFound(err) {
			row := models.AnonymousRegistryPolicy{ID: 1, Rules: string(encoded), CatalogEnabled: *input.CatalogEnabled}
			if err := model.Create(ctx, &row); err != nil {
				return fmt.Errorf("create anonymous registry policy: %w", err)
			}
		} else if err != nil {
			return fmt.Errorf("read anonymous registry policy: %w", err)
		} else if err := model.Update(ctx, &existing, db.Values{
			"rules": string(encoded), "catalog_enabled": *input.CatalogEnabled,
		}); err != nil {
			return fmt.Errorf("save anonymous registry policy: %w", err)
		}
		return actions.AuditAuthentication(ctx, models.AuditUser(actor.ID), registry.AnonymousPrincipalID, "anonymous_policy.updated", "success")
	})
	if err != nil {
		if auditErr := actions.AuditAuthentication(r, models.AuditUser(actor.ID), registry.AnonymousPrincipalID, "anonymous_policy.updated", "rejected"); auditErr != nil {
			return web.Fail(fmt.Errorf("%w; record rejected policy audit: %v", err, auditErr))
		}
		return web.Fail(err)
	}
	return web.Redirect("/admin/anonymous-access")
}

type PreviewInput struct {
	AuthorizationRules []registry.AuthorizationRule `json:"rules"`
	ResourceType       string                       `json:"resource_type"`
	ResourceName       string                       `json:"resource_name"`
	Action             string                       `json:"action"`
}

func (f *PreviewInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.AuthorizationRules, registry.ValidAnonymousAuthorizationRules{}),
		rule.Field(&f.ResourceType, rule.Required, rule.Max(64)),
		rule.Field(&f.ResourceName, rule.Required, rule.Max(255)),
		rule.Field(&f.Action, rule.Required, rule.In("pull")),
	)
}

func Preview(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.AdministerUsers()); err != nil {
		return web.Fail(err)
	}
	input, err := r.Validate[PreviewInput]()
	if err != nil {
		return web.Fail(err)
	}
	result, err := registry.EvaluateAnonymous(input.AuthorizationRules, registry.Resource{Type: input.ResourceType, Name: input.ResourceName})
	if err != nil {
		return web.Invalid("rules", "Policy evaluation failed; access is denied.")
	}
	allowed := input.ResourceType == "repository" && contains(result.Actions, input.Action)
	return web.JSON(map[string]any{
		"matched": result.Matched, "actions": result.Actions, "index": result.Index, "allowed": allowed,
	})
}

type PreviewCatalogInput struct {
	CatalogEnabled *bool `json:"catalog_enabled"`
}

func (f *PreviewCatalogInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.CatalogEnabled, rule.Required))
}

func PreviewCatalog(r *web.Request) *web.Response {
	if err := auth.Authorize(r, models.AdministerUsers()); err != nil {
		return web.Fail(err)
	}
	input, err := r.Validate[PreviewCatalogInput]()
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{
		"allowed": registry.AnonymousCatalogAllowed(*input.CatalogEnabled, []string{"*"}),
	})
}

func contains(actions []string, action string) bool {
	for _, allowed := range actions {
		if allowed == action || allowed == "*" {
			return true
		}
	}
	return false
}
