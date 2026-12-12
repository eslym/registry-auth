package registry

import (
	"context"
	"encoding/json"
	"fmt"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"github.com/eslym/registry-auth/app/models"
)

type AnonymousPolicy struct {
	Rules          []AuthorizationRule
	CatalogEnabled bool
}

func ReadAnonymousPolicy(ctx context.Context) (AnonymousPolicy, error) {
	row, err := model.Query[models.AnonymousRegistryPolicy]().WhereEq("id", 1).First(ctx)
	if db.IsNotFound(err) {
		return AnonymousPolicy{Rules: []AuthorizationRule{}}, nil
	}
	if err != nil {
		return AnonymousPolicy{}, fmt.Errorf("read anonymous registry policy: %w", err)
	}
	var rules []AuthorizationRule
	if err := json.Unmarshal([]byte(row.Rules), &rules); err != nil {
		return AnonymousPolicy{}, fmt.Errorf("decode anonymous registry policy: %w", err)
	}
	if rules == nil {
		rules = []AuthorizationRule{}
	}
	if err := ValidateAnonymousRules(rules); err != nil {
		return AnonymousPolicy{}, fmt.Errorf("invalid stored anonymous registry policy: %w", err)
	}
	return AnonymousPolicy{Rules: rules, CatalogEnabled: row.CatalogEnabled}, nil
}

func EvaluateAnonymous(rules []AuthorizationRule, resource Resource) (AuthorizationResult, error) {
	if err := ValidateAnonymousRules(rules); err != nil {
		return AuthorizationResult{}, err
	}
	return Evaluate(rules, AuthorizationContext{
		Principal:  Principal{ID: AnonymousPrincipalID, Name: AnonymousPrincipalName},
		Resource:   resource,
		Credential: Credential{Kind: "anonymous"},
	})
}

func AnonymousCatalogAllowed(enabled bool, actions []string) bool {
	return enabled && containsAction(actions, "*")
}
