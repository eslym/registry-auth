package users

import (
	"context"
	"encoding/json"
	"fmt"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/eslym/registry-auth/app/events"
	"github.com/eslym/registry-auth/app/models"
	"github.com/eslym/registry-auth/app/registry"
)

type UpdateAuthorizationRulesInput struct {
	AuthorizationRules []registry.AuthorizationRule `json:"rules"`
}

func (f *UpdateAuthorizationRulesInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.AuthorizationRules, registry.ValidAuthorizationRules{}))
}

func EditAuthorizationRules(r *web.Request) *web.Response {
	user, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.AdministerUsers()); err != nil {
		return web.Fail(err)
	}
	rules, _, groupNames, err := registry.AccountAuthorizationPolicy(r, user.ID)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("AuthorizationRules/Edit", inertia.Props{
		"user":    map[string]any{"id": user.ID, "name": user.Name, "email": user.Email},
		"rules":   rules,
		"context": map[string]any{"groups": groupNames},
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
		if dispatchErr := event.Dispatch(r, events.UserAuthorizationRulesUpdated{ActorID: actor.ID, UserID: user.ID, Outcome: events.Rejected}); dispatchErr != nil {
			return web.Fail(dispatchErr)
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
		return event.Dispatch(ctx, events.UserAuthorizationRulesUpdated{ActorID: actor.ID, UserID: user.ID, Outcome: events.Success})
	})
	if err != nil {
		if dispatchErr := event.Dispatch(r, events.UserAuthorizationRulesUpdated{ActorID: actor.ID, UserID: user.ID, Outcome: events.Rejected}); dispatchErr != nil {
			return web.Fail(fmt.Errorf("%w; dispatch policy rejection: %v", err, dispatchErr))
		}
		return web.Fail(err)
	}
	return web.Redirect(fmt.Sprintf("/admin/users/%d/rules", user.ID))
}
