package feature_test

import (
	"testing"

	"app/tests"
)

func TestTheWelcomePageRenders(t *testing.T) {
	t.Parallel()
	client := tests.New(t)

	client.Get("/").AssertOK().AssertInertia("Welcome")
}
