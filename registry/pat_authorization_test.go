package registry

import (
	"testing"
)

func TestPATRestrictionsIntersectCurrentAccountAuthority(t *testing.T) {
	account := []AuthorizationRule{{Expression: `resource_name == "team/app"`, Actions: []string{"pull"}}}
	context := AuthorizationContext{Resource: Resource{Type: "repository", Name: "team/app"}, Credential: Credential{Kind: "pat"}}
	for _, test := range []struct {
		name  string
		mode  string
		rules []AuthorizationRule
		want  []string
	}{
		{"inherit", "inherit", nil, []string{"pull"}},
		{"cannot expand", "restricted", []AuthorizationRule{{Expression: "true", Actions: []string{"pull", "push", "delete"}}}, []string{"pull"}},
		{"first match denies", "restricted", []AuthorizationRule{{Expression: "true", Actions: []string{}}, {Expression: "true", Actions: []string{"pull"}}}, []string{}},
		{"no match denies", "restricted", []AuthorizationRule{{Expression: `resource_name == "elsewhere"`, Actions: []string{"pull"}}}, []string{}},
		{"empty denies", "restricted", []AuthorizationRule{}, []string{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, err := EvaluatePAT(account, nil, test.mode, test.rules, context)
			if err != nil {
				t.Fatal(err)
			}
			if len(result.Actions) != len(test.want) {
				t.Fatalf("got actions %v, want %v", result.Actions, test.want)
			}
			for i := range test.want {
				if result.Actions[i] != test.want[i] {
					t.Fatalf("got actions %v, want %v", result.Actions, test.want)
				}
			}
			context.Resource.Name = "other/app"
			result, err = EvaluatePAT(account, nil, test.mode, test.rules, context)
			context.Resource.Name = "team/app"
			if err != nil || len(result.Actions) != 0 {
				t.Fatalf("PAT expanded account authority: %+v %v", result, err)
			}
		})
	}
	if _, err := EvaluatePAT(account, nil, "invalid", nil, context); err == nil {
		t.Fatal("unknown restriction mode must fail closed")
	}
	if _, err := EvaluatePAT(account, nil, "restricted", []AuthorizationRule{{Expression: "principal_groups[100] == 'x'", Actions: []string{"pull"}}}, context); err == nil {
		t.Fatal("evaluation error must fail closed")
	}
}
