package registry

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/date"
)

var ErrInvalidPAT = errors.New("invalid personal access token")
var ErrInsufficientScope = errors.New("insufficient scope")
var ErrInvalidScope = errors.New("invalid scope")

type TokenResponse struct {
	Token       string  `json:"token"`
	AccessToken string  `json:"access_token"`
	ExpiresIn   int     `json:"expires_in"`
	IssuedAt    string  `json:"issued_at"`
	Scope       string  `json:"scope,omitempty"`
	Access      []Scope `json:"access,omitempty"`
}

func (h *Handler) IssueToken(ctx context.Context, parentID, password string, scopes []string) (TokenResponse, error) {
	h.requests.RLock()
	defer h.requests.RUnlock()
	if h.closed {
		return TokenResponse{}, fmt.Errorf("registry shutting down")
	}
	requested, err := parseScopes(scopes)
	if err != nil {
		return TokenResponse{}, ErrInvalidScope
	}
	return issueToken(ctx, h.tokenDB, parentID, password, requested)
}

func issueToken(ctx context.Context, db *sql.DB, parentID, password string, requested []Scope) (TokenResponse, error) {
	now := date.Now(ctx)
	sum := sha256.Sum256([]byte(password))
	var subject, ceiling string
	var expires int64
	var revoked sql.NullInt64
	err := db.QueryRowContext(ctx, `SELECT subject, expires_at, scope_ceiling, revoked_at
		FROM registry_personal_access_tokens WHERE id = ? AND secret_hash = ?`, parentID, sum[:]).Scan(&subject, &expires, &ceiling, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return TokenResponse{}, ErrInvalidPAT
	}
	if err != nil {
		return TokenResponse{}, fmt.Errorf("read parent credential: %w", err)
	}
	if revoked.Valid || now.Unix() >= expires {
		return TokenResponse{}, ErrInvalidPAT
	}
	available, err := parseScopes(strings.Fields(ceiling))
	if err != nil {
		return TokenResponse{}, fmt.Errorf("parse parent scope ceiling: %w", err)
	}
	granted := intersectScopes(requested, available)
	if len(requested) > 0 && len(granted) == 0 {
		return TokenResponse{}, ErrInsufficientScope
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return TokenResponse{}, fmt.Errorf("generate bearer: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(secret[:])
	verifier := sha256.Sum256([]byte(token))
	tokenExpiry := now.Add(5 * time.Minute)
	if parentExpiry := time.Unix(expires, 0); parentExpiry.Before(tokenExpiry) {
		tokenExpiry = parentExpiry
	}
	scope := formatScopes(granted)
	if _, err := db.ExecContext(ctx, `INSERT INTO registry_access_tokens(verifier, subject, service, parent_id, expires_at, scope_ceiling) VALUES(?,?,?,?,?,?)`,
		verifier[:], subject, TokenService, parentID, tokenExpiry.Unix(), scope); err != nil {
		return TokenResponse{}, fmt.Errorf("persist bearer: %w", err)
	}
	response := TokenResponse{Token: token, AccessToken: token, ExpiresIn: int(tokenExpiry.Sub(now).Seconds()), IssuedAt: now.UTC().Format(time.RFC3339), Scope: scope, Access: granted}
	return response, nil
}
