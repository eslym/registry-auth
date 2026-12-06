package registry

import (
	"strings"
	"testing"
)

func TestAuthorizationUsesFirstMatchingRuleAndAllowsExplicitEmptyGrant(t *testing.T) {
	rules := []AuthorizationRule{
		{Expression: `resource_name == "team/secret"`, Actions: []string{}},
		{Expression: `resource_type == "repository"`, Actions: []string{"pull"}},
	}
	context := AuthorizationContext{
		Principal:  Principal{ID: "7", Name: "Taylor", Email: "taylor@example.test", Groups: []string{"release"}},
		Resource:   Resource{Type: "repository", Name: "team/secret"},
		Credential: Credential{Kind: "pat"},
	}

	got, err := Evaluate(rules, context)
	if err != nil {
		t.Fatal(err)
	}
	if got.Matched != true || len(got.Actions) != 0 {
		t.Fatalf("got %+v, want first matching explicit empty grant", got)
	}
}

func TestAuthorizationDeniesNoMatchAndRejectsInvalidOrNonBooleanRules(t *testing.T) {
	context := AuthorizationContext{Resource: Resource{Type: "repository", Name: "team/app"}}
	for _, expression := range []string{`resource_name == "elsewhere"`} {
		got, err := Evaluate([]AuthorizationRule{{Expression: expression, Actions: []string{"pull"}}}, context)
		if err != nil {
			t.Fatalf("%q: unexpected error: %v", expression, err)
		}
		if got.Matched {
			t.Errorf("%q matched unexpectedly: %+v", expression, got)
		}
	}
	if _, err := Evaluate([]AuthorizationRule{{Expression: `unknown == "x"`}}, context); err == nil {
		t.Fatal("expected undeclared variable rejection")
	}
	if _, err := Evaluate([]AuthorizationRule{{Expression: `resource_name`, Actions: []string{"pull"}}}, context); err == nil {
		t.Fatal("expected non-boolean expression rejection")
	}
}

func TestAuthorizationBoundsExpressionAndEvaluationCost(t *testing.T) {
	context := AuthorizationContext{}
	if _, err := Evaluate([]AuthorizationRule{{Expression: string(make([]byte, MaxExpressionBytes+1))}}, context); err == nil {
		t.Fatal("expected oversized expression rejection")
	}
	deeplyNested := strings.Repeat("(", MaxExpressionDepth+1) + "true" + strings.Repeat(")", MaxExpressionDepth+1)
	if err := ValidateExpression(deeplyNested); err == nil {
		t.Fatal("expected deeply nested expression rejection")
	}
	if _, err := Evaluate([]AuthorizationRule{{Expression: `1 == 1`, Actions: []string{"pull"}}}, context); err != nil {
		t.Fatalf("boolean expression should compile and evaluate: %v", err)
	}
	groups := make([]string, 100)
	if _, err := Evaluate([]AuthorizationRule{{Expression: `principal_groups.exists(group, group == "missing")`, Actions: []string{"pull"}}}, AuthorizationContext{Principal: Principal{Groups: groups}}); err == nil {
		t.Fatal("expected evaluation budget exhaustion")
	}
}

func TestAuthorizationRuntimeErrorsAndExcessRuleCountsFailClosed(t *testing.T) {
	context := AuthorizationContext{Principal: Principal{Groups: []string{}}}
	if _, err := Evaluate([]AuthorizationRule{{Expression: `principal_groups[0] == "release"`, Actions: []string{"pull"}}}, context); err == nil {
		t.Fatal("expected invalid list access to fail evaluation")
	}
	rules := make([]AuthorizationRule, MaxRules+1)
	for i := range rules {
		rules[i] = AuthorizationRule{Expression: "true", Actions: []string{"pull"}}
	}
	if _, err := Evaluate(rules, context); err == nil {
		t.Fatal("expected oversized ordered policy to fail closed")
	}
}

func TestAuthorizationRulesRequireAnExplicitActionList(t *testing.T) {
	if err := ValidateRules([]AuthorizationRule{{Expression: "true"}}); err == nil {
		t.Fatal("expected missing actions to be rejected")
	}
	if err := ValidateRules([]AuthorizationRule{{Expression: "true", Actions: []string{}}}); err != nil {
		t.Fatalf("explicit empty action list should be a valid deny grant: %v", err)
	}
}
