package registry

import "testing"

func TestAnonymousAuthorizationCannotGrantMutations(t *testing.T) {
	rules := []AuthorizationRule{
		{Expression: `resource_type == "repository"`, Actions: []string{"pull", "push", "delete"}},
	}

	if err := ValidateAnonymousRules(rules); err == nil {
		t.Fatal("anonymous policy accepted mutation grants")
	}
}

func TestAnonymousAuthorizationUsesBuiltInPrincipalAndOrderedRules(t *testing.T) {
	rules := []AuthorizationRule{
		{Expression: `resource_name == "private/app"`, Actions: []string{}},
		{Expression: `resource_type == "repository" && glob("public/**", resource_name)`, Actions: []string{"pull"}},
	}
	result, err := Evaluate(rules, AuthorizationContext{
		Principal:  Principal{ID: AnonymousPrincipalID, Name: AnonymousPrincipalName},
		Resource:   Resource{Type: "repository", Name: "public/app"},
		Credential: Credential{Kind: "anonymous"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Matched || len(result.Actions) != 1 || result.Actions[0] != "pull" {
		t.Fatalf("anonymous rule did not grant its explicit pull: %+v", result)
	}

	denied, err := Evaluate(rules, AuthorizationContext{
		Principal: Principal{ID: AnonymousPrincipalID, Name: AnonymousPrincipalName},
		Resource:  Resource{Type: "repository", Name: "private/app"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !denied.Matched || len(denied.Actions) != 0 {
		t.Fatalf("ordered empty grant did not deny: %+v", denied)
	}
}
