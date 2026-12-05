package registry

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/distribution/distribution/v3/registry/auth"
	"go.laravel.com/date"
)

const tokenService = "registry"

type opaqueController struct {
	db      *sql.DB
	realm   string
	service string
}

type challenge struct {
	realm, service, scope, reason string
}

func (c challenge) Error() string { return c.reason }
func (c challenge) SetHeaders(_ *http.Request, w http.ResponseWriter) {
	value := fmt.Sprintf(`Bearer realm=%q,service=%q`, c.realm, c.service)
	if c.scope != "" {
		value += fmt.Sprintf(`,scope=%q`, c.scope)
	}
	if c.reason == "insufficient_scope" {
		value += `,error="insufficient_scope"`
	}
	if c.reason == "invalid_token" || c.reason == "malformed_token" {
		value += `,error="invalid_token"`
	}
	w.Header().Add("WWW-Authenticate", value)
}

func (c *opaqueController) Authorized(r *http.Request, access ...auth.Access) (*auth.Grant, error) {
	scope := requestedScopes(access)
	fail := func(reason string) (*auth.Grant, error) {
		return nil, challenge{realm: c.realm, service: tokenService, scope: scope, reason: reason}
	}
	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, "Bearer ") {
		return fail("authorization token required")
	}
	raw := strings.TrimPrefix(header, "Bearer ")
	if raw == "" || strings.ContainsAny(raw, " \t\r\n") {
		return fail("malformed_token")
	}
	sum := sha256.Sum256([]byte(raw))
	var user, service, currentCeiling string
	var expires int64
	var ceiling string
	var parentExpires int64
	var revoked sql.NullInt64
	err := c.db.QueryRowContext(r.Context(), `SELECT t.subject, t.service, t.expires_at, t.scope_ceiling, p.scope_ceiling, p.expires_at, p.revoked_at
		FROM registry_access_tokens t JOIN registry_personal_access_tokens p ON p.id = t.parent_id
		WHERE t.verifier = ?`, sum[:]).Scan(&user, &service, &expires, &ceiling, &currentCeiling, &parentExpires, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return fail("invalid_token")
	}
	if err != nil {
		return fail("authorization database unavailable")
	}
	if service != c.service {
		return fail("invalid_token")
	}
	now := date.Now(r.Context()).Unix()
	if now >= expires || now >= parentExpires || revoked.Valid {
		return fail("invalid_token")
	}
	issuedScopes, err := parseScopes(strings.Fields(ceiling))
	if err != nil {
		return fail("invalid_token")
	}
	currentScopes, err := parseScopes(strings.Fields(currentCeiling))
	if err != nil {
		return fail("invalid_token")
	}
	for _, requested := range access {
		if !hasScope(issuedScopes, requested) || !hasScope(currentScopes, requested) {
			return fail("insufficient_scope")
		}
	}
	return &auth.Grant{User: auth.UserInfo{Name: user}}, nil
}

func requestedScopes(access []auth.Access) string {
	out := make([]string, 0, len(access))
	for _, a := range access {
		out = append(out, a.Resource.Type+":"+a.Resource.Name+":"+a.Action)
	}
	return strings.Join(out, " ")
}

func hasScope(ceiling []Scope, a auth.Access) bool {
	for _, scope := range ceiling {
		if scope.Type != a.Resource.Type || (scope.Name != a.Resource.Name && scope.Name != "*") {
			continue
		}
		for _, action := range scope.Actions {
			if action == a.Action || action == "*" {
				return true
			}
		}
	}
	return false
}

type tokenResponse struct {
	Token       string  `json:"token"`
	AccessToken string  `json:"access_token"`
	ExpiresIn   int     `json:"expires_in"`
	IssuedAt    string  `json:"issued_at"`
	Scope       string  `json:"scope,omitempty"`
	Access      []Scope `json:"access,omitempty"`
}

type Scope struct {
	Type    string   `json:"type"`
	Name    string   `json:"name"`
	Actions []string `json:"actions"`
}

func (h *Handler) serveToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "unsupported token grant", http.StatusBadRequest)
		return
	}
	if grantType := r.URL.Query().Get("grant_type"); grantType != "" {
		http.Error(w, "grant_type is not supported", http.StatusBadRequest)
		return
	}
	if r.URL.Query().Get("service") != tokenService {
		http.Error(w, "invalid service", http.StatusBadRequest)
		return
	}
	username, password, ok := r.BasicAuth()
	if !ok || username == "" || password == "" {
		w.Header().Set("WWW-Authenticate", `Basic realm="registry token service"`)
		http.Error(w, "personal access token required", http.StatusUnauthorized)
		return
	}
	requested, err := parseScopes(r.URL.Query()["scope"])
	if err != nil {
		http.Error(w, "invalid scope", http.StatusBadRequest)
		return
	}
	response, err := issueToken(r.Context(), h.tokenDB, username, password, requested)
	if errors.Is(err, errInsufficientScope) {
		writeChallenge(w, h.realm, tokenService, strings.Join(r.URL.Query()["scope"], " "), "insufficient_scope", http.StatusUnauthorized)
		return
	}
	if errors.Is(err, errInvalidPAT) {
		http.Error(w, "invalid personal access token", http.StatusUnauthorized)
		return
	}
	if err != nil {
		http.Error(w, "token issuance failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response)
}

func parseScopes(values []string) ([]Scope, error) {
	var scopes []Scope
	for _, value := range values {
		scope, err := parseScope(value)
		if err != nil {
			return nil, err
		}
		scopes = append(scopes, scope)
	}
	return scopes, nil
}

func intersectScopes(requested, available []Scope) []Scope {
	var out []Scope
	for _, request := range requested {
		allowed := map[string]bool{}
		for _, ceiling := range available {
			if ceiling.Type == request.Type && (ceiling.Name == request.Name || ceiling.Name == "*") {
				for _, action := range ceiling.Actions {
					allowed[action] = true
				}
			}
		}
		var actions []string
		for _, action := range request.Actions {
			if allowed[action] || allowed["*"] {
				actions = append(actions, action)
			}
		}
		if len(actions) > 0 {
			out = append(out, Scope{Type: request.Type, Name: request.Name, Actions: actions})
		}
	}
	return out
}

func formatScopes(scopes []Scope) string {
	values := make([]string, 0, len(scopes))
	for _, scope := range scopes {
		values = append(values, scope.Type+":"+scope.Name+":"+strings.Join(scope.Actions, ","))
	}
	return strings.Join(values, " ")
}

func parseScope(value string) (Scope, error) {
	parts := strings.Split(value, ":")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" || strings.ContainsAny(value, " \t\r\n") {
		return Scope{}, fmt.Errorf("malformed scope")
	}
	scope := Scope{Type: parts[0], Name: parts[1], Actions: strings.Split(parts[2], ",")}
	for _, action := range scope.Actions {
		if action == "" {
			return Scope{}, fmt.Errorf("malformed scope action")
		}
	}
	return scope, nil
}

func writeChallenge(w http.ResponseWriter, realm, service, scope, reason string, status int) {
	c := challenge{realm: realm, service: service, scope: scope, reason: reason}
	c.SetHeaders(nil, w)
	http.Error(w, reason, status)
}
