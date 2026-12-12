package users

import (
	"fmt"

	"go.laravel.com/auth"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/eslym/registry-auth/app/models"
	"github.com/eslym/registry-auth/app/registry"
)

type PreviewAuthorizationRulesInput struct {
	AuthorizationRules []registry.AuthorizationRule `json:"rules"`
	ResourceType       string                       `json:"resource_type"`
	ResourceName       string                       `json:"resource_name"`
	CredentialKind     string                       `json:"credential_kind"`
}

func (f *PreviewAuthorizationRulesInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.AuthorizationRules, registry.ValidAuthorizationRules{}),
		rule.Field(&f.ResourceType, rule.Required, rule.Max(64)),
		rule.Field(&f.ResourceName, rule.Required, rule.Max(255)),
		rule.Field(&f.CredentialKind, rule.Required, rule.In("pat")),
	)
}

func PreviewAuthorizationRules(r *web.Request) *web.Response {
	user, err := model.FromRoute[models.User](r, "user")
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.AdministerUsers()); err != nil {
		return web.Fail(err)
	}
	input, err := r.Validate[PreviewAuthorizationRulesInput]()
	if err != nil {
		return web.Fail(err)
	}
	_, groups, groupNames, err := registry.AccountAuthorizationPolicy(r, user.ID)
	if err != nil {
		return web.Fail(err)
	}
	result, err := registry.EvaluateAccount(input.AuthorizationRules, groups, registry.AuthorizationContext{
		Principal:  registry.Principal{ID: fmt.Sprint(user.ID), Name: user.Name, Email: user.Email, Groups: groupNames},
		Resource:   registry.Resource{Type: input.ResourceType, Name: input.ResourceName},
		Credential: registry.Credential{Kind: input.CredentialKind},
	})
	if err != nil {
		return web.Invalid("rules", "Policy evaluation failed; access is denied.")
	}
	return web.JSON(map[string]any{"matched": result.Matched, "actions": result.Actions, "index": result.Index})
}
