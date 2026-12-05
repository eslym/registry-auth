package registry

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/distribution/distribution/v3/registry/auth"
	_ "modernc.org/sqlite"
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
	err := c.db.QueryRow(`SELECT t.subject, t.service, t.expires_at, t.scope_ceiling, p.scope_ceiling, p.expires_at, p.revoked_at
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
	if time.Now().Unix() >= expires || time.Now().Unix() >= parentExpires || revoked.Valid {
		return fail("invalid_token")
	}
	for _, requested := range access {
		if !hasScope(ceiling, requested) || !hasScope(currentCeiling, requested) {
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

func hasScope(ceiling string, a auth.Access) bool {
	for _, scope := range strings.Fields(ceiling) {
		parts := strings.SplitN(scope, ":", 3)
		if len(parts) != 3 || parts[0] != a.Resource.Type || (parts[1] != a.Resource.Name && parts[1] != "*") {
			continue
		}
		for _, action := range strings.Split(parts[2], ",") {
			if action == a.Action || action == "*" {
				return true
			}
		}
	}
	return false
}

func openOpaqueController(path, realm string) (*opaqueController, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	if err = ensureTokenSchema(db); err != nil {
		db.Close()
		return nil, err
	}
	return &opaqueController{db: db, realm: realm, service: tokenService}, nil
}

func ensureTokenSchema(db *sql.DB) error {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS registry_access_tokens (
		verifier BLOB PRIMARY KEY, subject TEXT NOT NULL, service TEXT NOT NULL, parent_id TEXT NOT NULL, expires_at INTEGER NOT NULL,
		scope_ceiling TEXT NOT NULL
	);
	CREATE TABLE IF NOT EXISTS registry_personal_access_tokens (
		id TEXT PRIMARY KEY, secret_hash BLOB NOT NULL, subject TEXT NOT NULL,
		expires_at INTEGER NOT NULL, scope_ceiling TEXT NOT NULL, revoked_at INTEGER
	)`); err != nil {
		return err
	}
	return nil
}

type tokenResponse struct {
	Token       string        `json:"token"`
	AccessToken string        `json:"access_token"`
	ExpiresIn   int           `json:"expires_in"`
	IssuedAt    string        `json:"issued_at"`
	Scope       string        `json:"scope,omitempty"`
	Access      []tokenAccess `json:"access,omitempty"`
}

type tokenAccess struct {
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
	sum := sha256.Sum256([]byte(password))
	var subject, ceiling string
	var expires int64
	var revoked sql.NullInt64
	err := h.tokenDB.QueryRow(`SELECT subject, expires_at, scope_ceiling, revoked_at
		FROM registry_personal_access_tokens WHERE id = ? AND secret_hash = ?`, username, sum[:]).Scan(&subject, &expires, &ceiling, &revoked)
	if err != nil || revoked.Valid || time.Now().Unix() >= expires {
		http.Error(w, "invalid personal access token", http.StatusUnauthorized)
		return
	}
	requested, err := parseRequestedScopes(r.URL.Query()["scope"])
	if err != nil {
		http.Error(w, "invalid scope", http.StatusBadRequest)
		return
	}
	granted := intersectScopes(requested, ceiling)
	if len(requested) > 0 && len(granted) == 0 {
		writeChallenge(w, h.realm, tokenService, strings.Join(r.URL.Query()["scope"], " "), "insufficient_scope", http.StatusUnauthorized)
		return
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		http.Error(w, "token issuance failed", http.StatusInternalServerError)
		return
	}
	token := base64.RawURLEncoding.EncodeToString(secret[:])
	verifier := sha256.Sum256([]byte(token))
	ttl := 5 * time.Minute
	if parentExpiry := time.Unix(expires, 0).Sub(time.Now()); parentExpiry < ttl {
		ttl = parentExpiry
	}
	tokenExpiry := time.Now().Add(ttl)
	scope := strings.Join(granted, " ")
	if _, err := h.tokenDB.Exec(`INSERT INTO registry_access_tokens(verifier, subject, service, parent_id, expires_at, scope_ceiling) VALUES(?,?,?,?,?,?)`,
		verifier[:], subject, tokenService, username, tokenExpiry.Unix(), scope); err != nil {
		http.Error(w, "token issuance failed", http.StatusInternalServerError)
		return
	}
	response := tokenResponse{Token: token, AccessToken: token, ExpiresIn: int(ttl.Seconds()), IssuedAt: time.Now().UTC().Format(time.RFC3339)}
	if len(granted) > 0 {
		response.Scope = scope
		response.Access = make([]tokenAccess, 0, len(granted))
		for _, item := range granted {
			parts := strings.SplitN(item, ":", 3)
			response.Access = append(response.Access, tokenAccess{Type: parts[0], Name: parts[1], Actions: strings.Split(parts[2], ",")})
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response)
}

func parseRequestedScopes(values []string) ([]string, error) {
	var scopes []string
	for _, value := range values {
		parts := strings.Split(value, ":")
		if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
			return nil, fmt.Errorf("malformed scope")
		}
		actions := strings.Split(parts[2], ",")
		for _, action := range actions {
			if action == "" || strings.ContainsAny(action, " \t\r\n") {
				return nil, fmt.Errorf("malformed action")
			}
		}
		scopes = append(scopes, value)
	}
	return scopes, nil
}

func intersectScopes(requested []string, ceiling string) []string {
	available := strings.Fields(ceiling)
	var out []string
	for _, scope := range requested {
		parts := strings.SplitN(scope, ":", 3)
		allowed := map[string]bool{}
		for _, candidate := range available {
			candidateParts := strings.SplitN(candidate, ":", 3)
			if len(candidateParts) == 3 && len(parts) == 3 && candidateParts[0] == parts[0] && (candidateParts[1] == parts[1] || candidateParts[1] == "*") {
				for _, action := range strings.Split(candidateParts[2], ",") {
					allowed[action] = true
				}
			}
		}
		var actions []string
		for _, action := range strings.Split(parts[2], ",") {
			if allowed[action] {
				actions = append(actions, action)
			}
		}
		if len(actions) > 0 {
			out = append(out, parts[0]+":"+parts[1]+":"+strings.Join(actions, ","))
		}
	}
	return out
}

func writeChallenge(w http.ResponseWriter, realm, service, scope, reason string, status int) {
	c := challenge{realm: realm, service: service, scope: scope, reason: reason}
	c.SetHeaders(nil, w)
	http.Error(w, reason, status)
}
