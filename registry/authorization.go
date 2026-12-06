package registry

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/types"
	"go.laravel.com/model"

	"app/models"
)

const (
	MaxExpressionBytes = 4096
	MaxEvaluationCost  = 10
	MaxRules           = 64
)

type Principal struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Email  string   `json:"email"`
	Groups []string `json:"groups"`
}

type Resource struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

type Credential struct {
	Kind string `json:"kind"`
}

type AuthorizationContext struct {
	Principal  Principal
	Resource   Resource
	Credential Credential
}

type AuthorizationRule struct {
	Expression string   `json:"expression"`
	Actions    []string `json:"actions"`
}

type AuthorizationResult struct {
	Matched bool     `json:"matched"`
	Actions []string `json:"actions"`
	Index   int      `json:"index"`
}

func Evaluate(rules []AuthorizationRule, context AuthorizationContext) (AuthorizationResult, error) {
	if len(rules) > MaxRules {
		return AuthorizationResult{}, fmt.Errorf("authorization rule count exceeds limit")
	}
	env, err := authorizationEnvironment()
	if err != nil {
		return AuthorizationResult{}, err
	}
	vars := authorizationVariables(context)
	for i, rule := range rules {
		if len(rule.Expression) == 0 || len(rule.Expression) > MaxExpressionBytes {
			return AuthorizationResult{}, fmt.Errorf("authorization expression at position %d exceeds size limits", i+1)
		}
		if err := validateActions(rule.Actions); err != nil {
			return AuthorizationResult{}, fmt.Errorf("authorization rule at position %d: %w", i+1, err)
		}
		ast, issues := env.Compile(rule.Expression)
		if issues != nil && issues.Err() != nil {
			return AuthorizationResult{}, fmt.Errorf("authorization expression at position %d is invalid: %w", i+1, issues.Err())
		}
		if !ast.OutputType().IsExactType(cel.BoolType) {
			return AuthorizationResult{}, fmt.Errorf("authorization expression at position %d must return bool", i+1)
		}
		program, err := env.Program(ast, cel.CostLimit(MaxEvaluationCost))
		if err != nil {
			return AuthorizationResult{}, fmt.Errorf("prepare authorization expression: %w", err)
		}
		value, _, err := program.Eval(vars)
		if err != nil {
			return AuthorizationResult{}, fmt.Errorf("evaluate authorization expression at position %d: %w", i+1, err)
		}
		matched, ok := value.(types.Bool)
		if !ok {
			return AuthorizationResult{}, fmt.Errorf("authorization expression at position %d did not return bool", i+1)
		}
		if matched {
			return AuthorizationResult{Matched: true, Actions: append([]string{}, rule.Actions...), Index: i}, nil
		}
	}
	return AuthorizationResult{Actions: []string{}, Index: -1}, nil
}

func ValidateRules(rules []AuthorizationRule) error {
	if len(rules) > MaxRules {
		return fmt.Errorf("authorization rule count exceeds limit")
	}
	for i, rule := range rules {
		if err := ValidateExpression(rule.Expression); err != nil {
			return fmt.Errorf("rule %d: %w", i+1, err)
		}
		if err := validateActions(rule.Actions); err != nil {
			return fmt.Errorf("rule %d: %w", i+1, err)
		}
	}
	return nil
}

func validateActions(actions []string) error {
	if actions == nil {
		return fmt.Errorf("authorization actions must be explicit")
	}
	for _, action := range actions {
		if action != "pull" && action != "push" && action != "delete" {
			return fmt.Errorf("unsupported authorization action")
		}
	}
	return nil
}

func ValidateExpression(expression string) error {
	if len(expression) == 0 || len(expression) > MaxExpressionBytes {
		return fmt.Errorf("authorization expression exceeds size limits")
	}
	env, err := authorizationEnvironment()
	if err != nil {
		return err
	}
	ast, issues := env.Compile(expression)
	if issues != nil && issues.Err() != nil {
		return fmt.Errorf("authorization expression is invalid: %w", issues.Err())
	}
	if !ast.OutputType().IsExactType(cel.BoolType) {
		return fmt.Errorf("authorization expression must return bool")
	}
	_, err = env.Program(ast, cel.CostLimit(MaxEvaluationCost))
	return err
}

func authorizationEnvironment() (*cel.Env, error) {
	return cel.NewEnv(
		cel.Variable("principal_id", cel.StringType),
		cel.Variable("principal_name", cel.StringType),
		cel.Variable("principal_email", cel.StringType),
		cel.Variable("principal_groups", cel.ListType(cel.StringType)),
		cel.Variable("resource_type", cel.StringType),
		cel.Variable("resource_name", cel.StringType),
		cel.Variable("credential_kind", cel.StringType),
	)
}

func authorizationVariables(context AuthorizationContext) map[string]any {
	groups := context.Principal.Groups
	if groups == nil {
		groups = []string{}
	}
	return map[string]any{
		"principal_id":     context.Principal.ID,
		"principal_name":   context.Principal.Name,
		"principal_email":  context.Principal.Email,
		"principal_groups": groups,
		"resource_type":    context.Resource.Type,
		"resource_name":    context.Resource.Name,
		"credential_kind":  strings.TrimSpace(context.Credential.Kind),
	}
}

func UserAuthorizationRules(ctx context.Context, userID int64) ([]AuthorizationRule, error) {
	rows, err := model.Query[models.UserAuthorizationRule]().
		WhereEq("user_id", userID).OrderBy("position").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	rules := make([]AuthorizationRule, 0, len(rows))
	for _, row := range rows {
		var actions []string
		if err := json.Unmarshal([]byte(row.Actions), &actions); err != nil {
			return nil, err
		}
		rules = append(rules, AuthorizationRule{Expression: row.Expression, Actions: actions})
	}
	return rules, nil
}
