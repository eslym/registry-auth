package registry

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"go.laravel.com/web"

	registryapp "app/registry"
	"app/services"
)

func Show(r *web.Request) *web.Response {
	if r.Method != http.MethodGet {
		return web.Text("unsupported token grant\n").WithStatus(http.StatusBadRequest)
	}
	query := r.URL.Query()
	if query.Get("grant_type") != "" {
		return web.Text("grant_type is not supported\n").WithStatus(http.StatusBadRequest)
	}
	if query.Get("service") != registryapp.TokenService {
		return web.Text("invalid service\n").WithStatus(http.StatusBadRequest)
	}
	username, password, ok := r.BasicAuth()
	if !ok || username == "" || password == "" {
		return web.Text("personal access token required\n").
			WithStatus(http.StatusUnauthorized).
			WithHeader("WWW-Authenticate", `Basic realm="registry token service"`)
	}

	svc := services.From(r)
	if svc.Registry == nil {
		return web.Text("token service unavailable\n").WithStatus(http.StatusServiceUnavailable)
	}
	response, err := svc.Registry.IssueToken(r, username, password, query["scope"])
	if errors.Is(err, registryapp.ErrInvalidScope) {
		return web.Text("invalid scope\n").WithStatus(http.StatusBadRequest)
	}
	if errors.Is(err, registryapp.ErrInsufficientScope) {
		challenge := fmt.Sprintf(`Bearer realm=%q,service=%q,scope=%q,error="insufficient_scope"`,
			svc.RegistryConfig.ExternalURL+"/api/token", registryapp.TokenService, strings.Join(query["scope"], " "))
		return web.Text("insufficient_scope\n").
			WithStatus(http.StatusUnauthorized).
			WithHeader("WWW-Authenticate", challenge)
	}
	if errors.Is(err, registryapp.ErrInvalidPAT) {
		return web.Text("invalid personal access token\n").WithStatus(http.StatusUnauthorized)
	}
	if err != nil {
		return web.Text("token issuance failed\n").WithStatus(http.StatusInternalServerError)
	}
	return web.JSON(response)
}
