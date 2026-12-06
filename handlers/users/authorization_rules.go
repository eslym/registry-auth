package users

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

	"app/actions"
	"app/models"
	"app/registry"
)

type UpdateAuthorizationRulesInput struct {
	AuthorizationRules []registry.AuthorizationRule `json:"rules"`
}

func (f *UpdateAuthorizationRulesInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.AuthorizationRules, ValidAuthorizationRules{}))
}

type ValidAuthorizationRules struct{}

func (ValidAuthorizationRules) Implicit() bool { return true }

func (ValidAuthorizationRules) Validate(_ context.Context, field validation.Field) error {
	rules, ok := field.Value.([]registry.AuthorizationRule)
	if !ok || rules == nil || registry.ValidateRules(rules) != nil {
		return field.Fail("The :attribute field must contain valid ordered authorization rules.")
	}
	return nil
}

func EditAuthorizationRules(r *web.Request) *web.Response {
	user, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.AdministerUsers()); err != nil {
		return web.Fail(err)
	}
	rules, err := registry.UserAuthorizationRules(r, user.ID)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("AuthorizationRules/Edit", inertia.Props{
		"user":    map[string]any{"id": user.ID, "name": user.Name, "email": user.Email},
		"rules":   rules,
		"context": map[string]any{"groups": []string{}},
	})
}

func UpdateAuthorizationRules(r *web.Request) *web.Response {
	user, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}
	actor := models.CurrentUser(r)
	if err := auth.Authorize(r, models.AdministerUsers()); err != nil {
		return web.Fail(err)
	}
	input, err := r.Validate[UpdateAuthorizationRulesInput]()
	if err != nil {
		if auditErr := actions.AuditAuthentication(r, fmt.Sprint(actor.ID), fmt.Sprint(user.ID), "authorization_rules.updated", "rejected"); auditErr != nil {
			return web.Fail(auditErr)
		}
		return web.Fail(err)
	}
	err = db.Transaction(r, func(ctx context.Context) error {
		existing, err := model.Query[models.UserAuthorizationRule]().WhereEq("user_id", user.ID).Get(ctx)
		if err != nil {
			return fmt.Errorf("read existing authorization rules: %w", err)
		}
		for i := range existing {
			if err := model.Delete(ctx, &existing[i]); err != nil {
				return fmt.Errorf("replace authorization rules: %w", err)
			}
		}
		for i, rule := range input.AuthorizationRules {
			encodedActions, err := json.Marshal(rule.Actions)
			if err != nil {
				return fmt.Errorf("encode authorization actions: %w", err)
			}
			row := models.UserAuthorizationRule{
				UserID: user.ID, Position: i, Expression: rule.Expression, Actions: string(encodedActions),
			}
			if err := model.Create(ctx, &row); err != nil {
				return fmt.Errorf("save authorization rule: %w", err)
			}
		}
		return actions.AuditAuthentication(ctx, fmt.Sprint(actor.ID), fmt.Sprint(user.ID), "authorization_rules.updated", "success")
	})
	if err != nil {
		if auditErr := actions.AuditAuthentication(r, fmt.Sprint(actor.ID), fmt.Sprint(user.ID), "authorization_rules.updated", "rejected"); auditErr != nil {
			return web.Fail(fmt.Errorf("%w; record rejected policy audit: %v", err, auditErr))
		}
		return web.Fail(err)
	}
	return web.Redirect(fmt.Sprintf("/users/%d/authorization-rules", user.ID))
}
