package feature_test

import (
	"testing"

	"github.com/eslym/registry-auth/tests"
)

func TestTheWelcomePageRenders(t *testing.T) {
	t.Parallel()
	client := tests.New(t)

	client.Get("/").AssertOK().AssertInertia("Welcome")
}
