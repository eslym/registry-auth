package registry

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	exprpb "google.golang.org/genproto/googleapis/api/expr/v1alpha1"

	"github.com/eslym/registry-auth/app/models"
)

const (
	AnonymousPrincipalID   = "anonymous"
	AnonymousPrincipalName = "Anonymous"
	MaxExpressionBytes     = 4096
	MaxExpressionDepth     = 64
	MaxEvaluationCost      = 10
	MaxRules               = 64
	MaxGroups              = 64
	MaxAccountRules        = MaxRules * (MaxGroups + 1)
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

type ValidAuthorizationRules struct{}

func (ValidAuthorizationRules) Implicit() bool { return true }

func (ValidAuthorizationRules) Validate(_ context.Context, field validation.Field) error {
	rules, ok := field.Value.([]AuthorizationRule)
	if !ok || rules == nil || ValidateRules(rules) != nil {
		return field.Fail("The :attribute field must contain valid ordered authorization rules.")
	}
	return nil
}

type ValidAnonymousAuthorizationRules struct{}

func (ValidAnonymousAuthorizationRules) Implicit() bool { return true }

func (ValidAnonymousAuthorizationRules) Validate(_ context.Context, field validation.Field) error {
	rules, ok := field.Value.([]AuthorizationRule)
	if !ok || rules == nil || ValidateAnonymousRules(rules) != nil {
		return field.Fail("The :attribute field must contain valid anonymous pull rules.")
	}
	return nil
}

type AuthorizationResult struct {
	Matched bool     `json:"matched"`
	Actions []string `json:"actions"`
	Index   int      `json:"index"`
}

type GroupPolicy struct {
	Name  string
	Rules []AuthorizationRule
}

func EvaluateAccount(userRules []AuthorizationRule, groups []GroupPolicy, context AuthorizationContext) (AuthorizationResult, error) {
	if len(groups) > MaxGroups {
		return AuthorizationResult{}, fmt.Errorf("account group count exceeds limit")
	}
	rules := append([]AuthorizationRule{}, userRules...)
	context.Principal.Groups = make([]string, 0, len(groups))
	for _, group := range groups {
		context.Principal.Groups = append(context.Principal.Groups, group.Name)
		rules = append(rules, group.Rules...)
	}
	return evaluate(rules, context, MaxAccountRules)
}

func AccountAllows(ctx context.Context, user *models.User, resource Resource, action string) (bool, error) {
	userRules, groups, names, err := AccountAuthorizationPolicy(ctx, user.ID)
	if err != nil {
		return false, fmt.Errorf("load account authorization policy: %w", err)
	}
	result, err := EvaluateAccount(userRules, groups, AuthorizationContext{
		Principal: Principal{
			ID: fmt.Sprint(user.ID), Name: user.Name, Email: user.Email, Groups: names,
		},
		Resource:   resource,
		Credential: Credential{Kind: "web"},
	})
	if err != nil {
		return false, err
	}
	return result.Matched && containsAction(result.Actions, action), nil
}

func Evaluate(rules []AuthorizationRule, context AuthorizationContext) (AuthorizationResult, error) {
	return evaluate(rules, context, MaxRules)
}

func EvaluatePAT(userRules []AuthorizationRule, groups []GroupPolicy, mode string, restrictions []AuthorizationRule, context AuthorizationContext) (AuthorizationResult, error) {
	account, err := EvaluateAccount(userRules, groups, context)
	if err != nil {
		return AuthorizationResult{}, err
	}
	switch mode {
	case "inherit":
		return account, nil
	case "restricted":
		context.Principal.Groups = []string{}
		for _, group := range groups {
			context.Principal.Groups = append(context.Principal.Groups, group.Name)
		}
		restriction, err := Evaluate(restrictions, context)
		if err != nil {
			return AuthorizationResult{}, err
		}
		actions := []string{}
		for _, action := range account.Actions {
			if containsAction(restriction.Actions, action) {
				actions = append(actions, action)
			}
		}
		account.Actions = actions
		return account, nil
	default:
		return AuthorizationResult{}, fmt.Errorf("unknown PAT restriction mode")
	}
}

func evaluate(rules []AuthorizationRule, context AuthorizationContext, maxRules int) (AuthorizationResult, error) {
	if len(rules) > maxRules {
		return AuthorizationResult{}, fmt.Errorf("authorization rule count exceeds limit")
	}
	vars := authorizationVariables(context)
	remainingCost := uint64(MaxEvaluationCost)
	globRuntime := &repositoryGlobRuntime{}
	for i, rule := range rules {
		if err := validateActions(rule.Actions); err != nil {
			return AuthorizationResult{}, fmt.Errorf("authorization rule at position %d: %w", i+1, err)
		}
		program, err := compileAuthorizationExpressionWithGlobRuntime(rule.Expression, remainingCost, globRuntime)
		if err != nil {
			return AuthorizationResult{}, fmt.Errorf("authorization expression at position %d: %w", i+1, err)
		}
		value, details, err := program.Eval(vars)
		if globRuntime.err != nil {
			return AuthorizationResult{}, fmt.Errorf("evaluate authorization expression at position %d: %w", i+1, globRuntime.err)
		}
		if err != nil {
			return AuthorizationResult{}, fmt.Errorf("evaluate authorization expression at position %d: %w", i+1, err)
		}
		if cost := details.ActualCost(); cost != nil {
			if *cost >= remainingCost {
				remainingCost = 0
			} else {
				remainingCost -= *cost
			}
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

func ValidateAnonymousRules(rules []AuthorizationRule) error {
	if err := ValidateRules(rules); err != nil {
		return err
	}
	for i, rule := range rules {
		for _, action := range rule.Actions {
			if action != "pull" {
				return fmt.Errorf("anonymous rule %d may grant only pull", i+1)
			}
		}
	}
	return nil
}

func validateActions(actions []string) error {
	if actions == nil {
		return fmt.Errorf("authorization actions must be explicit")
	}
	for _, action := range actions {
		if action != "pull" && action != "push" && action != "delete" && action != "*" {
			return fmt.Errorf("unsupported authorization action")
		}
	}
	return nil
}

func ValidateExpression(expression string) error {
	_, err := compileAuthorizationExpression(expression, MaxEvaluationCost)
	return err
}

func compileAuthorizationExpression(expression string, costLimit uint64) (cel.Program, error) {
	return compileAuthorizationExpressionWithGlobRuntime(expression, costLimit, nil)
}

func compileAuthorizationExpressionWithGlobRuntime(expression string, costLimit uint64, globRuntime *repositoryGlobRuntime) (cel.Program, error) {
	if len(expression) == 0 || len(expression) > MaxExpressionBytes {
		return nil, fmt.Errorf("authorization expression exceeds size limits")
	}
	env, err := authorizationEnvironment(globRuntime)
	if err != nil {
		return nil, err
	}
	ast, issues := env.Compile(expression)
	if issues != nil && issues.Err() != nil {
		return nil, fmt.Errorf("authorization expression is invalid: %w", issues.Err())
	}
	if !ast.OutputType().IsExactType(cel.BoolType) {
		return nil, fmt.Errorf("authorization expression must return bool")
	}
	if err := validateLiteralGlobPatterns(ast.Expr()); err != nil {
		return nil, fmt.Errorf("authorization expression has an invalid glob: %w", err)
	}
	program, err := env.Program(ast, cel.CostTracking(repositoryGlobCost{}), cel.CostLimit(costLimit))
	if err != nil {
		return nil, fmt.Errorf("prepare authorization expression: %w", err)
	}
	return program, nil
}

func validateLiteralGlobPatterns(expression *exprpb.Expr) error {
	if expression == nil {
		return nil
	}
	switch kind := expression.GetExprKind().(type) {
	case *exprpb.Expr_CallExpr:
		call := kind.CallExpr
		if call.GetFunction() == "glob" && len(call.GetArgs()) == 2 {
			if constant := call.GetArgs()[0].GetConstExpr(); constant != nil {
				if literal, ok := constant.GetConstantKind().(*exprpb.Constant_StringValue); ok {
					if err := ValidateRepositoryGlobPattern(literal.StringValue); err != nil {
						return err
					}
				}
			}
		}
		if err := validateLiteralGlobPatterns(call.GetTarget()); err != nil {
			return err
		}
		for _, argument := range call.GetArgs() {
			if err := validateLiteralGlobPatterns(argument); err != nil {
				return err
			}
		}
	case *exprpb.Expr_SelectExpr:
		return validateLiteralGlobPatterns(kind.SelectExpr.GetOperand())
	case *exprpb.Expr_ListExpr:
		for _, element := range kind.ListExpr.GetElements() {
			if err := validateLiteralGlobPatterns(element); err != nil {
				return err
			}
		}
	case *exprpb.Expr_StructExpr:
		for _, entry := range kind.StructExpr.GetEntries() {
			if err := validateLiteralGlobPatterns(entry.GetMapKey()); err != nil {
				return err
			}
			if err := validateLiteralGlobPatterns(entry.GetValue()); err != nil {
				return err
			}
		}
	case *exprpb.Expr_ComprehensionExpr:
		comprehension := kind.ComprehensionExpr
		for _, child := range []*exprpb.Expr{
			comprehension.GetIterRange(), comprehension.GetAccuInit(),
			comprehension.GetLoopCondition(), comprehension.GetLoopStep(), comprehension.GetResult(),
		} {
			if err := validateLiteralGlobPatterns(child); err != nil {
				return err
			}
		}
	}
	return nil
}

func authorizationEnvironment(globRuntime *repositoryGlobRuntime) (*cel.Env, error) {
	return cel.NewEnv(
		cel.Variable("principal_id", cel.StringType),
		cel.Variable("principal_name", cel.StringType),
		cel.Variable("principal_email", cel.StringType),
		cel.Variable("principal_groups", cel.ListType(cel.StringType)),
		cel.Variable("resource_type", cel.StringType),
		cel.Variable("resource_name", cel.StringType),
		cel.Variable("credential_kind", cel.StringType),
		cel.Function("glob", cel.Overload(
			globFunctionOverload,
			[]*cel.Type{cel.StringType, cel.StringType},
			cel.BoolType,
			cel.BinaryBinding(func(pattern, candidate ref.Val) ref.Val {
				return repositoryGlobCELWithRuntime(globRuntime, pattern, candidate)
			}),
		)),
		cel.ParserExpressionSizeLimit(MaxExpressionBytes),
		cel.ParserRecursionLimit(MaxExpressionDepth),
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

func GroupAuthorizationRules(ctx context.Context, groupID int64) ([]AuthorizationRule, error) {
	rules, err := GroupAuthorizationRulesForGroups(ctx, []int64{groupID})
	if err != nil {
		return nil, err
	}
	return rules[groupID], nil
}

func AccountAuthorizationPolicy(ctx context.Context, userID int64) ([]AuthorizationRule, []GroupPolicy, []string, error) {
	userRules, err := UserAuthorizationRules(ctx, userID)
	if err != nil {
		return nil, nil, nil, err
	}
	memberships, err := model.Query[models.GroupMembership]().
		WhereEq("user_id", userID).OrderBy("position").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	groupIDs := make([]int64, len(memberships))
	for i, membership := range memberships {
		groupIDs[i] = membership.GroupID
	}
	groupRows, err := model.Query[models.Group]().WhereIn("id", groupIDs).Get(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	groupByID := make(map[int64]models.Group, len(groupRows))
	for _, group := range groupRows {
		groupByID[group.ID] = group
	}
	rulesByGroup, err := GroupAuthorizationRulesForGroups(ctx, groupIDs)
	if err != nil {
		return nil, nil, nil, err
	}
	groups := make([]GroupPolicy, 0, len(memberships))
	names := make([]string, 0, len(memberships))
	for _, membership := range memberships {
		group, ok := groupByID[membership.GroupID]
		if !ok {
			return nil, nil, nil, fmt.Errorf("membership references missing group %d", membership.GroupID)
		}
		groups = append(groups, GroupPolicy{Name: group.Name, Rules: rulesByGroup[group.ID]})
		names = append(names, group.Name)
	}
	return userRules, groups, names, nil
}

func GroupAuthorizationRulesForGroups(ctx context.Context, groupIDs []int64) (map[int64][]AuthorizationRule, error) {
	result := make(map[int64][]AuthorizationRule, len(groupIDs))
	for _, groupID := range groupIDs {
		result[groupID] = []AuthorizationRule{}
	}
	rows, err := model.Query[models.GroupAuthorizationRule]().
		WhereIn("group_id", groupIDs).OrderBy("group_id").OrderBy("position").OrderBy("id").Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		var actions []string
		if err := json.Unmarshal([]byte(row.Actions), &actions); err != nil {
			return nil, err
		}
		result[row.GroupID] = append(result[row.GroupID], AuthorizationRule{Expression: row.Expression, Actions: actions})
	}
	return result, nil
}
