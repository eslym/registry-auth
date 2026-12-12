package feature_test

import (
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"github.com/eslym/registry-auth/tests"
)

func TestOpaqueSetupGenerationIsExplicitAndRefusesConfiguredKey(t *testing.T) {
	client := tests.New(t)
	client.Command("opaque:key-generate").
		AssertFailed().
		AssertErrorOutputContains("AUTH_OPAQUE_SERVER_SETUP is already configured")

	client = tests.New(t, laraveltest.Env(map[string]string{"AUTH_OPAQUE_SERVER_SETUP": ""}))
	result := client.Command("opaque:key-generate").AssertSuccessful()
	key := strings.TrimSpace(result.Stdout)
	if key == "" || strings.Contains(key, "\n") {
		t.Fatalf("expected one generated setup value, got %q", result.Stdout)
	}
}

// First messages from Serenity's startRegistration and startLogin with password "test".
const registrationRequest = "DH3t7noj_E579kuhsdsioiFSlQsteXIuz0BErQO6ohc"

func TestOpaqueProtocolRejectsMissingOrMalformedSetupWithoutEcho(t *testing.T) {
	request := map[string]string{
		"email": "admin@example.test",
		"value": "GhlY7EtEEvHgW_BU4nN7OEelWFwdT5nHzFAdg36NUFjRgvFKPvkz76ihAMnkiGzxMOy_fmZFuWYxCWe0N2SconAYSEToN01clIRb5X1Xm7DmnMpzDqQynr3nm8OQBgFB",
	}
	tests.New(t).PostJSON("/login/begin", request).AssertOK()

	for _, key := range []string{"", "not-the-key"} {
		client := tests.New(t, laraveltest.Env(map[string]string{"AUTH_OPAQUE_SERVER_SETUP": key}))
		response := client.PostJSON("/login/begin", request)
		response.AssertUnprocessable()
		if strings.Contains(response.Body, key) && key != "" {
			t.Fatalf("response exposed configured key: %s", response.Body)
		}
	}
}
