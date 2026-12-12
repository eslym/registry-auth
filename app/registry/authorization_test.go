package registry

import (
	"encoding/json"
	"fmt"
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

func TestAccountAuthorizationUsesUserThenOrderedGroupRulesWithoutUnion(t *testing.T) {
	context := AuthorizationContext{Principal: Principal{Groups: []string{}}, Resource: Resource{Type: "repository", Name: "team/app"}}
	groups := []GroupPolicy{
		{Name: "first", Rules: []AuthorizationRule{{Expression: "true", Actions: []string{}}}},
		{Name: "second", Rules: []AuthorizationRule{{Expression: "true", Actions: []string{"pull"}}}},
	}

	got, err := EvaluateAccount([]AuthorizationRule{{Expression: `resource_name == "elsewhere"`, Actions: []string{"push"}}}, groups, context)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Matched || len(got.Actions) != 0 {
		t.Fatalf("first matching group did not explicitly deny: %+v", got)
	}

	got, err = EvaluateAccount([]AuthorizationRule{{Expression: "true", Actions: []string{"push"}}}, groups, context)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Actions) != 1 || got.Actions[0] != "push" {
		t.Fatalf("user rule did not precede groups: %+v", got)
	}

	got, err = EvaluateAccount(nil, groups[1:], context)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Actions) != 1 || got.Actions[0] != "pull" {
		t.Fatalf("later group was not evaluated after nonmatch: %+v", got)
	}
}

func TestAccountAuthorizationSharesBudgetAcrossGroupRules(t *testing.T) {
	groups := make([]GroupPolicy, 2)
	for i := range groups {
		groups[i] = GroupPolicy{Name: fmt.Sprint(i), Rules: make([]AuthorizationRule, 6)}
		for j := range groups[i].Rules {
			groups[i].Rules[j] = AuthorizationRule{Expression: `principal_groups.exists(group, group == "missing")`, Actions: []string{"pull"}}
		}
	}
	if _, err := EvaluateAccount(nil, groups, AuthorizationContext{Principal: Principal{Groups: make([]string, 10)}}); err == nil {
		t.Fatal("group policy evaluation reset the budget between groups")
	}
}

func TestAccountAuthorizationAllowsBoundedAggregateRulesAndKeepsUserPrecedence(t *testing.T) {
	groups := make([]GroupPolicy, MaxGroups)
	for i := range groups {
		groups[i] = GroupPolicy{
			Name:  fmt.Sprint(i),
			Rules: []AuthorizationRule{{Expression: "true", Actions: []string{"pull"}}},
		}
	}
	userRules := make([]AuthorizationRule, MaxRules)
	for i := range userRules {
		userRules[i] = AuthorizationRule{Expression: "false", Actions: []string{"push"}}
	}
	userRules[0].Expression = "true"

	result, err := EvaluateAccount(userRules, groups, AuthorizationContext{})
	if err != nil {
		t.Fatalf("bounded per-principal and per-group rules should compose: %v", err)
	}
	if !result.Matched || len(result.Actions) != 1 || result.Actions[0] != "push" {
		t.Fatalf("user rules should remain first across the aggregate: %+v", result)
	}
}

func TestAccountAuthorizationRejectsTooManyGroups(t *testing.T) {
	groups := make([]GroupPolicy, MaxGroups+1)
	if _, err := EvaluateAccount(nil, groups, AuthorizationContext{}); err == nil {
		t.Fatal("expected account group count above configured bound to fail closed")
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

func TestRepositoryGlobCELPredicateUsesDocumentedWholeNameSemantics(t *testing.T) {
	vectors := []struct {
		name, pattern, candidate string
		match                    bool
	}{
		{"star stays within component", "team/*", "team/a/b", false},
		{"question matches one rune", "team/?", "team/é", true},
		{"embedded stars", "team/a*b", "team/axxxb", true},
		{"globstar zero components", "team/**/image", "team/image", true},
		{"globstar deep components", "team/**/image", "team/a/b/image", true},
		{"globstar component only", "team/**/image", "team/aimage", false},
		{"globstar does not cross dot components implicitly", "team/**/image", "team/.hidden/image", false},
		{"class range", "team/[a-c]pp", "team/bpp", true},
		{"unicode class range", "team/[雪-雲]", "team/雲", true},
		{"class negation", "team/[!a-c]pp", "team/zpp", true},
		{"class excludes slash", "team/[!a-c]*", "team/z/a", false},
		{"escaped class hyphen", `team/[a\-z]`, "team/-", true},
		{"escaped wildcard", `team/\*`, "team/*", true},
		{"escaped brace", `team/\{a,b\}`, "team/{a,b}", true},
		{"nested brace alternative", "team/{app,{api,worker}}", "team/worker", true},
		{"maximum nested brace depth", "team/{a,{b,{c,{d,e}}}}", "team/d", true},
		{"independent brace expansions", "{a,b}{c,d}{e,f}{g,h}{i,j}", "acegi", true},
		{"whole pattern required", "team/app", "team/app-extra", false},
		{"leading dot explicit", "team/*", "team/.secret", false},
		{"explicit leading dot", "team/.*", "team/.secret", true},
		{"case-sensitive", "Team/*", "team/app", false},
		{"unicode literal", "tëam/雪", "tëam/雪", true},
		{"empty candidate", "team/*", "", false},
		{"absolute candidate rejected", "*", "/app", false},
		{"repeated slash is not normalized", "team/*", "team//app", false},
	}
	for _, vector := range vectors {
		t.Run(vector.name, func(t *testing.T) {
			rules := []AuthorizationRule{{
				Expression: `glob(` + celString(vector.pattern) + `, ` + celString(vector.candidate) + `)`,
				Actions:    []string{"pull"},
			}}
			got, err := Evaluate(rules, AuthorizationContext{})
			if err != nil {
				t.Fatal(err)
			}
			if got.Matched != vector.match {
				t.Fatalf("glob(%q, %q) matched=%v, want %v", vector.pattern, vector.candidate, got.Matched, vector.match)
			}
		})
	}
}

func TestRepositoryGlobRejectsMalformedAndUnsupportedPatterns(t *testing.T) {
	for _, pattern := range []string{
		"team/[abc",
		"team/[a/]",
		"team/[.-0]",
		"team/abc\\",
		"team/{a,b",
		"team/{a}",
		"team/{1..3}",
		"team/{a,b}{c,d}{e,f}{g,h}{i,j}{k,l}",
		"team/@(app|api)",
		"/team/*",
		"team/*/",
		"team//app",
		"team/{a,{b,{c,{d,{e,{f,{g,{h}}}}}}}}",
		strings.Repeat("x", MaxGlobPatternBytes+1),
	} {
		t.Run(pattern, func(t *testing.T) {
			if err := ValidateExpression(`glob(` + celString(pattern) + `, resource_name)`); err == nil {
				t.Fatalf("expected literal pattern %q to fail policy validation", pattern)
			}
			rule := AuthorizationRule{Expression: `glob(` + celString(pattern) + `, "team/app")`, Actions: []string{"pull"}}
			if _, err := Evaluate([]AuthorizationRule{rule}, AuthorizationContext{}); err == nil {
				t.Fatalf("expected invalid glob pattern %q to fail closed", pattern)
			}
		})
	}
}

func TestRepositoryGlobEvaluationWorkIsBoundedAcrossCalls(t *testing.T) {
	expression := strings.Repeat(`glob("z*", resource_name) || `, 12) + `false`
	_, err := Evaluate([]AuthorizationRule{{
		Expression: expression,
		Actions:    []string{"pull"},
	}}, AuthorizationContext{Resource: Resource{Name: strings.Repeat("a", MaxGlobCandidateRunes)}})
	if err == nil {
		t.Fatal("expected CEL aggregate evaluation budget to include repeated glob calls")
	}
}

func TestRepositoryGlobEvaluationBudgetIsSharedAcrossOrderedRules(t *testing.T) {
	rules := make([]AuthorizationRule, 12)
	for i := range rules {
		rules[i] = AuthorizationRule{
			Expression: `glob("z*", resource_name)`,
			Actions:    []string{"pull"},
		}
	}
	_, err := Evaluate(rules, AuthorizationContext{
		Resource: Resource{Name: strings.Repeat("a", MaxGlobCandidateRunes)},
	})
	if err == nil {
		t.Fatal("expected glob cost to accumulate across ordered rules")
	}
}

func TestRepositoryGlobMatchingWorkIsBoundedWithinOneCall(t *testing.T) {
	pattern := strings.Repeat("*", 220) + "z"
	if _, err := MatchRepositoryGlob(pattern, strings.Repeat("a", MaxGlobCandidateRunes)); err == nil {
		t.Fatal("expected one expensive glob call to exhaust the matcher budget")
	}
	rule := AuthorizationRule{
		Expression: `glob(` + celString(pattern) + `, resource_name)`,
		Actions:    []string{"pull"},
	}
	_, err := Evaluate([]AuthorizationRule{rule}, AuthorizationContext{
		Resource: Resource{Name: strings.Repeat("a", MaxGlobCandidateRunes)},
	})
	if err == nil {
		t.Fatal("expected expensive CEL glob call to fail closed")
	}
}

func TestRepositoryGlobRuntimeFailuresCannotBeMasked(t *testing.T) {
	largeCandidate := strings.Repeat("a", MaxGlobCandidateRunes)
	expensivePattern := strings.Repeat("*", 220) + "z"
	cases := []struct {
		name       string
		expression string
		resource   string
	}{
		{"malformed disjunction true", `glob(resource_name, "team/app") || true`, `team/{broken`},
		{"malformed conjunction false", `glob(resource_name, "team/app") && false`, `team/{broken`},
		{"malformed negation", `!glob(resource_name, "team/app")`, `team/{broken`},
		{"malformed conditional", `true ? glob(resource_name, "team/app") : false`, `team/{broken`},
		{"malformed comprehension", `["team/{broken"].exists(pattern, glob(pattern, "team/app")) || true`, "team/app"},
		{"per-call work disjunction true", `glob(resource_name, "` + largeCandidate + `") || true`, expensivePattern},
		{"aggregate evaluation budget disjunction true", strings.Repeat(`glob("z*", resource_name) || `, 12) + `true`, largeCandidate},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			rules := []AuthorizationRule{
				{Expression: test.expression, Actions: []string{"pull"}},
				{Expression: "true", Actions: []string{"pull"}},
			}
			_, err := Evaluate(rules, AuthorizationContext{Resource: Resource{Name: test.resource}})
			if err == nil {
				t.Fatal("expected evaluated glob failure to deny the policy despite CEL masking and later rules")
			}
			if test.name == "per-call work disjunction true" && !strings.Contains(err.Error(), "glob matching work exceeds limit") {
				t.Fatalf("expected matcher work exhaustion, got %v", err)
			}
		})
	}
}

func TestRepositoryGlobRuntimeFailureInShortCircuitedBranchIsIgnored(t *testing.T) {
	rules := []AuthorizationRule{{Expression: `true || glob(resource_name, "team/app")`, Actions: []string{"pull"}}}
	got, err := Evaluate(rules, AuthorizationContext{Resource: Resource{Name: `team/{broken`}})
	if err != nil {
		t.Fatalf("uninvoked glob should not fail evaluation: %v", err)
	}
	if !got.Matched {
		t.Fatalf("valid short-circuit result should match: %+v", got)
	}
}

func celString(value string) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}
