package authorizationrules

import (
	"context"
	"fmt"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
	"app/registry"
)

type UpdateInput struct {
	AuthorizationRules []registry.AuthorizationRule `json:"rules"`
}

func (f *UpdateInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.AuthorizationRules, validAuthorizationRules{}))
}

type PreviewInput struct {
	AuthorizationRules []registry.AuthorizationRule `json:"rules"`
	ResourceType       string                       `json:"resource_type"`
	ResourceName       string                       `json:"resource_name"`
	CredentialKind     string                       `json:"credential_kind"`
}

func (f *PreviewInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.AuthorizationRules, validAuthorizationRules{}),
		rule.Field(&f.ResourceType, rule.Required, rule.Max(64)),
		rule.Field(&f.ResourceName, rule.Required, rule.Max(255)),
		rule.Field(&f.CredentialKind, rule.Required, rule.In("pat")),
	)
}

type validAuthorizationRules struct{}

func (validAuthorizationRules) Implicit() bool { return true }

func (validAuthorizationRules) Validate(_ context.Context, field validation.Field) error {
	rules, ok := field.Value.([]registry.AuthorizationRule)
	if !ok || rules == nil || registry.ValidateRules(rules) != nil {
		return field.Fail("The :attribute field must contain valid ordered authorization rules.")
	}
	return nil
}

func Edit(r *web.Request) *web.Response {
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

func Update(r *web.Request) *web.Response {
	user, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}
	actor := models.CurrentUser(r)
	if err := auth.Authorize(r, models.AdministerUsers()); err != nil {
		return web.Fail(err)
	}
	input, err := r.Validate[UpdateInput]()
	if err != nil {
		return web.Fail(err)
	}
	if err := actions.ReplaceUserAuthorizationRules(r, actor, &user, input.AuthorizationRules); err != nil {
		return web.Fail(err)
	}
	return web.Redirect(fmt.Sprintf("/users/%d/authorization-rules", user.ID))
}

func Preview(r *web.Request) *web.Response {
	user, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.AdministerUsers()); err != nil {
		return web.Fail(err)
	}
	input, err := r.Validate[PreviewInput]()
	if err != nil {
		return web.Fail(err)
	}
	result, err := registry.Evaluate(input.AuthorizationRules, registry.AuthorizationContext{
		Principal:  registry.Principal{ID: fmt.Sprint(user.ID), Name: user.Name, Email: user.Email, Groups: []string{}},
		Resource:   registry.Resource{Type: input.ResourceType, Name: input.ResourceName},
		Credential: registry.Credential{Kind: input.CredentialKind},
	})
	if err != nil {
		return web.Invalid("rules", "Policy evaluation failed; access is denied.")
	}
	return web.JSON(map[string]any{"matched": result.Matched, "actions": result.Actions, "index": result.Index})
}
