package registry

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"github.com/eslym/registry-auth/app/models"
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
	return issueToken(h.tokenDB.Context(ctx), parentID, password, requested, h.tokenLifetime)
}

func (h *Handler) IssueAnonymousToken(ctx context.Context, scopes []string) (TokenResponse, error) {
	h.requests.RLock()
	defer h.requests.RUnlock()
	if h.closed {
		return TokenResponse{}, fmt.Errorf("registry shutting down")
	}
	requested, err := parseScopes(scopes)
	if err != nil {
		return TokenResponse{}, ErrInvalidScope
	}
	policy, err := ReadAnonymousPolicy(h.tokenDB.Context(ctx))
	if err != nil {
		return TokenResponse{}, fmt.Errorf("read anonymous authorization policy: %w", err)
	}
	granted := make([]Scope, 0, len(requested))
	for _, scope := range requested {
		switch {
		case scope.Type == "registry" && scope.Name == "catalog":
			if AnonymousCatalogAllowed(policy.CatalogEnabled, scope.Actions) {
				granted = append(granted, Scope{Type: scope.Type, Name: scope.Name, Actions: []string{"*"}})
			}
		case scope.Type == "repository":
			result, err := EvaluateAnonymous(policy.Rules, Resource{Type: scope.Type, Name: scope.Name})
			if err != nil {
				return TokenResponse{}, fmt.Errorf("evaluate anonymous authorization policy: %w", err)
			}
			actions := []string{}
			if containsAction(result.Actions, "pull") && containsAction(scope.Actions, "pull") {
				actions = append(actions, "pull")
			}
			if len(actions) > 0 {
				granted = append(granted, Scope{Type: scope.Type, Name: scope.Name, Actions: actions})
			}
		}
	}
	if len(requested) > 0 && len(granted) == 0 {
		return TokenResponse{}, ErrInsufficientScope
	}
	return h.persistAnonymousToken(ctx, granted)
}

func (h *Handler) persistAnonymousToken(ctx context.Context, scopes []Scope) (TokenResponse, error) {
	now := date.Now(ctx)
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return TokenResponse{}, fmt.Errorf("generate anonymous bearer: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(secret[:])
	verifier := sha256.Sum256([]byte(token))
	expiry := now.Add(h.tokenLifetime)
	record := models.RegistryAccessToken{
		ID: verifier[:], Subject: AnonymousPrincipalID, Service: TokenService,
		ExpiresAt: expiry.Unix(), ScopeCeiling: formatScopes(scopes),
	}
	if err := model.Create(h.tokenDB.Context(ctx), &record); err != nil {
		return TokenResponse{}, fmt.Errorf("persist anonymous bearer: %w", err)
	}
	return TokenResponse{
		Token: token, AccessToken: token, ExpiresIn: int(expiry.Sub(now).Seconds()),
		IssuedAt: now.UTC().Format(time.RFC3339), Scope: formatScopes(scopes), Access: scopes,
	}, nil
}

func issueToken(ctx context.Context, parentID, password string, requested []Scope, lifetime time.Duration) (TokenResponse, error) {
	var response TokenResponse
	err := db.TransactionWithAttempts(ctx, 3, func(ctx context.Context) error {
		var err error
		response, err = issueTokenWithinTransaction(ctx, parentID, password, requested, lifetime)
		return err
	})
	return response, err
}

func issueTokenWithinTransaction(ctx context.Context, parentID, password string, requested []Scope, lifetime time.Duration) (TokenResponse, error) {
	now := date.Now(ctx)
	sum := sha256.Sum256([]byte(password))
	parent, err := model.Query[models.RegistryPersonalAccessToken]().
		WhereEq("id", parentID).WhereEq("secret_hash", sum[:]).First(ctx)
	if db.IsNotFound(err) {
		return TokenResponse{}, ErrInvalidPAT
	}
	if err != nil {
		return TokenResponse{}, fmt.Errorf("read parent credential: %w", err)
	}
	if parent.RevokedAt != nil || parent.PausedAt != nil || now.Unix() >= parent.ExpiresAt {
		return TokenResponse{}, ErrInvalidPAT
	}
	user, err := model.Query[models.User]().WhereEq("email", parent.Subject).WhereEq("disabled", false).First(ctx)
	if db.IsNotFound(err) {
		return TokenResponse{}, ErrInvalidPAT
	}
	if err != nil {
		return TokenResponse{}, fmt.Errorf("read credential owner: %w", err)
	}
	available, err := parseScopes(strings.Fields(parent.ScopeCeiling))
	if err != nil {
		return TokenResponse{}, fmt.Errorf("parse parent scope ceiling: %w", err)
	}
	granted := intersectScopes(requested, available)
	rules, groups, names, err := AccountAuthorizationPolicy(ctx, user.ID)
	if err != nil {
		return TokenResponse{}, fmt.Errorf("read account authorization policy: %w", err)
	}
	var restrictions []AuthorizationRule
	if err := json.Unmarshal([]byte(parent.RestrictionRules), &restrictions); err != nil {
		return TokenResponse{}, fmt.Errorf("read PAT restrictions: %w", err)
	}
	granted, err = filterScopesByPAT(granted, rules, groups, names, user, parent.Mode, restrictions)
	if err != nil {
		return TokenResponse{}, fmt.Errorf("evaluate account authorization policy: %w", err)
	}
	if len(requested) > 0 && len(granted) == 0 {
		return TokenResponse{}, ErrInsufficientScope
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return TokenResponse{}, fmt.Errorf("generate bearer: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(secret[:])
	verifier := sha256.Sum256([]byte(token))
	tokenExpiry := now.Add(lifetime)
	if parentExpiry := time.Unix(parent.ExpiresAt, 0); parentExpiry.Before(tokenExpiry) {
		tokenExpiry = parentExpiry
	}
	scope := formatScopes(granted)
	tokenRecord := models.RegistryAccessToken{ID: verifier[:], Subject: parent.Subject, Service: TokenService, ParentID: parentID, ParentGeneration: parent.Generation, ExpiresAt: tokenExpiry.Unix(), ScopeCeiling: scope}
	if err := model.Create(ctx, &tokenRecord); err != nil {
		return TokenResponse{}, fmt.Errorf("persist bearer: %w", err)
	}
	response := TokenResponse{Token: token, AccessToken: token, ExpiresIn: int(tokenExpiry.Sub(now).Seconds()), IssuedAt: now.UTC().Format(time.RFC3339), Scope: scope, Access: granted}
	return response, nil
}

func filterScopesByPAT(scopes []Scope, rules []AuthorizationRule, groups []GroupPolicy, names []string, user models.User, mode string, restrictions []AuthorizationRule) ([]Scope, error) {
	granted := make([]Scope, 0, len(scopes))
	for _, scope := range scopes {
		result, err := EvaluatePAT(rules, groups, mode, restrictions, AuthorizationContext{
			Principal: Principal{ID: fmt.Sprint(user.ID), Name: user.Name, Email: user.Email, Groups: names},
			Resource:  Resource{Type: scope.Type, Name: scope.Name}, Credential: Credential{Kind: "pat"},
		})
		if err != nil {
			return nil, err
		}
		actions := []string{}
		for _, action := range scope.Actions {
			if containsAction(result.Actions, action) {
				actions = append(actions, action)
			}
		}
		if len(actions) > 0 {
			granted = append(granted, Scope{Type: scope.Type, Name: scope.Name, Actions: actions})
		}
	}
	return granted, nil
}
