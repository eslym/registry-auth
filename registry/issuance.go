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

var errInvalidPAT = errors.New("invalid personal access token")
var errInsufficientScope = errors.New("insufficient scope")

func issueToken(ctx context.Context, db *sql.DB, parentID, password string, requested []Scope) (tokenResponse, error) {
	now := date.Now(ctx)
	sum := sha256.Sum256([]byte(password))
	var subject, ceiling string
	var expires int64
	var revoked sql.NullInt64
	err := db.QueryRowContext(ctx, `SELECT subject, expires_at, scope_ceiling, revoked_at
		FROM registry_personal_access_tokens WHERE id = ? AND secret_hash = ?`, parentID, sum[:]).Scan(&subject, &expires, &ceiling, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return tokenResponse{}, errInvalidPAT
	}
	if err != nil {
		return tokenResponse{}, fmt.Errorf("read parent credential: %w", err)
	}
	if revoked.Valid || now.Unix() >= expires {
		return tokenResponse{}, errInvalidPAT
	}
	available, err := parseScopes(strings.Fields(ceiling))
	if err != nil {
		return tokenResponse{}, fmt.Errorf("parse parent scope ceiling: %w", err)
	}
	granted := intersectScopes(requested, available)
	if len(requested) > 0 && len(granted) == 0 {
		return tokenResponse{}, errInsufficientScope
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return tokenResponse{}, fmt.Errorf("generate bearer: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(secret[:])
	verifier := sha256.Sum256([]byte(token))
	tokenExpiry := now.Add(5 * time.Minute)
	if parentExpiry := time.Unix(expires, 0); parentExpiry.Before(tokenExpiry) {
		tokenExpiry = parentExpiry
	}
	scope := formatScopes(granted)
	if _, err := db.ExecContext(ctx, `INSERT INTO registry_access_tokens(verifier, subject, service, parent_id, expires_at, scope_ceiling) VALUES(?,?,?,?,?,?)`,
		verifier[:], subject, tokenService, parentID, tokenExpiry.Unix(), scope); err != nil {
		return tokenResponse{}, fmt.Errorf("persist bearer: %w", err)
	}
	response := tokenResponse{Token: token, AccessToken: token, ExpiresIn: int(tokenExpiry.Sub(now).Seconds()), IssuedAt: now.UTC().Format(time.RFC3339), Scope: scope, Access: granted}
	return response, nil
}
