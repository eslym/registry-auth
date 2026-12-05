package feature_test

import (
	"net/http"
	"testing"

	"app/tests"
)

func TestTokenControllerValidatesRequestsWithoutRegistryDispatch(t *testing.T) {
	client := tests.New(t)

	client.Get("/api/token?service=wrong").AssertStatus(http.StatusBadRequest)
	client.Get("/api/token?service=registry").
		AssertStatus(http.StatusUnauthorized).
		AssertHeader("WWW-Authenticate", `Basic realm="registry token service"`)
	client.Post("/api/token", nil).AssertStatus(http.StatusBadRequest)
}
