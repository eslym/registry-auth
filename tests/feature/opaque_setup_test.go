package feature_test

import (
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"app/tests"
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

func TestOpaqueProtocolRejectsMissingOrMalformedSetupWithoutEcho(t *testing.T) {
	for _, key := range []string{"", "not-the-key"} {
		client := tests.New(t, laraveltest.Env(map[string]string{"AUTH_OPAQUE_SERVER_SETUP": key}))
		response := client.PostJSON("/login-requests", map[string]string{
			"email": "admin@example.test",
			"value": "invalid",
		})
		response.AssertUnprocessable()
		if strings.Contains(response.Body, key) && key != "" {
			t.Fatalf("response exposed configured key: %s", response.Body)
		}
	}
}
