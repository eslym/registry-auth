package registry

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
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
	db    *sql.DB
	realm string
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
	var user string
	var expires int64
	var ceiling string
	err := c.db.QueryRow(`SELECT subject, expires_at, scope_ceiling FROM registry_access_tokens WHERE verifier = ?`, sum[:]).Scan(&user, &expires, &ceiling)
	if err != nil {
		return fail("invalid_token")
	}
	if time.Now().Unix() >= expires {
		return fail("invalid_token")
	}
	for _, requested := range access {
		if !hasScope(ceiling, requested) {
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
	want := a.Resource.Type + ":" + a.Resource.Name + ":" + a.Action
	for _, scope := range strings.Fields(ceiling) {
		if scope == want || scope == a.Resource.Type+":"+a.Resource.Name+":*" {
			return true
		}
	}
	return false
}

func openOpaqueController(path, realm string) (*opaqueController, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS registry_access_tokens (
		verifier BLOB PRIMARY KEY, subject TEXT NOT NULL, expires_at INTEGER NOT NULL,
		scope_ceiling TEXT NOT NULL
	)`); err != nil {
		db.Close()
		return nil, err
	}
	return &opaqueController{db: db, realm: realm}, nil
}

// IssueOpaqueFixture provisions an opaque credential for integration fixtures.
// Production credential issuance is intentionally not exposed as an HTTP route.
func IssueOpaqueFixture(path, subject, scope string, expires time.Time) (string, error) {
	if subject == "" || scope == "" {
		return "", errors.New("subject and scope are required")
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return "", err
	}
	raw := base64.RawURLEncoding.EncodeToString(secret[:])
	sum := sha256.Sum256([]byte(raw))
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return "", err
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS registry_access_tokens (
		verifier BLOB PRIMARY KEY, subject TEXT NOT NULL, expires_at INTEGER NOT NULL,
		scope_ceiling TEXT NOT NULL
	)`); err != nil {
		return "", err
	}
	_, err = db.Exec(`INSERT INTO registry_access_tokens(verifier, subject, expires_at, scope_ceiling) VALUES(?,?,?,?)`, sum[:], subject, expires.Unix(), scope)
	return raw, err
}
