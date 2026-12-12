package registry

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/distribution/distribution/v3/registry/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"github.com/eslym/registry-auth/app/models"
)

const TokenService = "registry"

type opaqueController struct {
	db      *db.DB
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
		return nil, challenge{realm: c.realm, service: TokenService, scope: scope, reason: reason}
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
	ctx := c.db.Context(r.Context())
	anonymous, anonymousErr := model.Query[models.RegistryAccessToken]().
		WhereEq("verifier", sum[:]).Limit(1).First(ctx)
	if anonymousErr == nil && anonymous.Subject == AnonymousPrincipalID && anonymous.ParentID == "" {
		return c.authorizeAnonymous(ctx, anonymous, access, fail)
	}
	if anonymousErr != nil && !db.IsNotFound(anonymousErr) {
		return fail("authorization database unavailable")
	}
	records, err := model.Query[models.RegistryAuthorizationRecord]().
		Join("registry_personal_access_tokens", "registry_personal_access_tokens.id", "=", "parent_id").
		Join("users", "users.email", "=", "registry_personal_access_tokens.subject").
		Select("registry_access_tokens.verifier", "registry_access_tokens.subject", "registry_access_tokens.service", "registry_access_tokens.expires_at",
			"registry_access_tokens.parent_generation", "registry_personal_access_tokens.generation as current_parent_generation",
			"registry_access_tokens.scope_ceiling", "registry_personal_access_tokens.scope_ceiling as parent_scope_ceiling",
			"registry_personal_access_tokens.expires_at as parent_expires_at", "registry_personal_access_tokens.revoked_at as parent_revoked_at",
			"registry_personal_access_tokens.paused_at as parent_paused_at",
			"registry_personal_access_tokens.mode as parent_mode", "registry_personal_access_tokens.restriction_rules as parent_restriction_rules",
			"users.id as user_id", "users.name as user_name").
		WhereEq("registry_access_tokens.verifier", sum[:]).WhereEq("users.disabled", false).Limit(1).Get[models.RegistryAuthorizationRecord](ctx)
	if err != nil {
		return fail("authorization database unavailable")
	}
	if len(records) == 0 {
		return fail("invalid_token")
	}
	record := records[0]
	var restrictions []AuthorizationRule
	if err := json.Unmarshal([]byte(record.ParentRestrictionRules), &restrictions); err != nil {
		return fail("invalid_token")
	}
	if record.Service != c.service {
		return fail("invalid_token")
	}
	now := date.Now(r.Context()).Unix()
	if now >= record.ExpiresAt || now >= record.ParentExpiresAt || record.ParentRevokedAt != nil ||
		record.ParentPausedAt != nil || record.ParentGeneration != record.CurrentParentGeneration {
		return fail("invalid_token")
	}
	issuedScopes, err := parseScopes(strings.Fields(record.ScopeCeiling))
	if err != nil {
		return fail("invalid_token")
	}
	currentScopes, err := parseScopes(strings.Fields(record.ParentScopeCeiling))
	if err != nil {
		return fail("invalid_token")
	}
	for _, requested := range access {
		if !hasScope(issuedScopes, requested) || !hasScope(currentScopes, requested) {
			return fail("insufficient_scope")
		}
		rules, groups, names, err := AccountAuthorizationPolicy(ctx, record.UserID)
		if err != nil {
			return fail("authorization database unavailable")
		}
		effective, err := EvaluatePAT(rules, groups, record.ParentMode, restrictions, AuthorizationContext{
			Principal:  Principal{ID: fmt.Sprint(record.UserID), Name: record.UserName, Email: record.Subject, Groups: names},
			Resource:   Resource{Type: requested.Resource.Type, Name: requested.Resource.Name},
			Credential: Credential{Kind: "pat"},
		})
		if err != nil || !effective.Matched || !containsAction(effective.Actions, requested.Action) {
			return fail("insufficient_scope")
		}
	}
	return &auth.Grant{User: auth.UserInfo{Name: record.Subject}}, nil
}

func (c *opaqueController) authorizeAnonymous(
	ctx context.Context,
	record models.RegistryAccessToken,
	access []auth.Access,
	fail func(string) (*auth.Grant, error),
) (*auth.Grant, error) {
	if record.Service != c.service || date.Now(ctx).Unix() >= record.ExpiresAt {
		return fail("invalid_token")
	}
	issuedScopes, err := parseScopes(strings.Fields(record.ScopeCeiling))
	if err != nil {
		return fail("invalid_token")
	}
	policy, err := ReadAnonymousPolicy(ctx)
	if err != nil {
		return fail("authorization database unavailable")
	}
	for _, requested := range access {
		if !hasScope(issuedScopes, requested) {
			return fail("insufficient_scope")
		}
		switch {
		case requested.Resource.Type == "registry" && requested.Resource.Name == "catalog" && requested.Action == "*":
			if !policy.CatalogEnabled {
				return fail("insufficient_scope")
			}
		case requested.Resource.Type == "repository" && requested.Action == "pull":
			result, err := EvaluateAnonymous(policy.Rules, Resource{
				Type: requested.Resource.Type, Name: requested.Resource.Name,
			})
			if err != nil || !result.Matched || !containsAction(result.Actions, "pull") {
				return fail("insufficient_scope")
			}
		default:
			return fail("insufficient_scope")
		}
	}
	return &auth.Grant{User: auth.UserInfo{Name: AnonymousPrincipalName}}, nil
}

func containsAction(actions []string, action string) bool {
	for _, allowed := range actions {
		if allowed == action || allowed == "*" {
			return true
		}
	}
	return false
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

type Scope struct {
	Type    string   `json:"type"`
	Name    string   `json:"name"`
	Actions []string `json:"actions"`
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
