package registry

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"go.laravel.com/web"

	registryapp "github.com/eslym/registry-auth/app/registry"
	"github.com/eslym/registry-auth/app/services"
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
		svc := services.From(r)
		if svc.Registry == nil {
			return web.Text("personal access token required\n").
				WithStatus(http.StatusUnauthorized).
				WithHeader("WWW-Authenticate", `Basic realm="registry token service"`)
		}
		if r.Header.Get("Authorization") != "" {
			return web.Text("personal access token required\n").
				WithStatus(http.StatusUnauthorized).
				WithHeader("WWW-Authenticate", `Basic realm="registry token service"`)
		}
		response, err := svc.Registry.IssueAnonymousToken(r, query["scope"])
		return tokenResponse(r, query["scope"], response, err)
	}

	svc := services.From(r)
	if svc.Registry == nil {
		return web.Text("token service unavailable\n").WithStatus(http.StatusServiceUnavailable)
	}
	response, err := svc.Registry.IssueToken(r, username, password, query["scope"])
	return tokenResponse(r, query["scope"], response, err)
}

func tokenResponse(r *web.Request, scopes []string, response registryapp.TokenResponse, err error) *web.Response {
	if errors.Is(err, registryapp.ErrInvalidScope) {
		return web.Text("invalid scope\n").WithStatus(http.StatusBadRequest)
	}
	if errors.Is(err, registryapp.ErrInsufficientScope) {
		svc := services.From(r)
		challenge := fmt.Sprintf(`Bearer realm=%q,service=%q,scope=%q,error="insufficient_scope"`,
			svc.RegistryConfig.ExternalURL+"/api/token", registryapp.TokenService, strings.Join(scopes, " "))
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
