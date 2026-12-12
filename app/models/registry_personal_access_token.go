package models

import (
	"context"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/date"
)

type RegistryPersonalAccessToken struct {
	ID               string `json:"id"`
	SecretHash       []byte `json:"-" db:"secret_hash"`
	Subject          string `json:"subject"`
	ExpiresAt        int64  `json:"expires_at"`
	ScopeCeiling     string `json:"scope_ceiling"`
	RevokedAt        *int64 `json:"revoked_at"`
	PausedAt         *int64 `json:"paused_at"`
	Generation       int64  `json:"-" db:",default"`
	UserID           *int64 `json:"-"`
	Name             string `json:"name" db:",default"`
	Mode             string `json:"mode" db:",default"`
	RestrictionRules string `json:"-" db:",default"`
}

func ManagePersonalAccessToken(token *RegistryPersonalAccessToken) auth.Ability[User] {
	return func(_ context.Context, user *User) error {
		if token.UserID == nil || *token.UserID != user.ID {
			return auth.DenyAsNotFound()
		}
		return auth.Allow(!user.Disabled)
	}
}

func CreatePersonalAccessToken(confirmedUser, confirmedAt, confirmedGeneration int64) auth.Ability[User] {
	return func(ctx context.Context, user *User) error {
		now := date.Now(ctx).Unix()
		if user.Disabled || user.ID != confirmedUser || user.AuthGeneration != confirmedGeneration ||
			confirmedAt <= 0 || confirmedAt > now || now-confirmedAt >= int64((5*time.Minute).Seconds()) {
			return auth.Deny("Confirm your password before creating a personal access token.")
		}
		return nil
	}
}

func (RegistryPersonalAccessToken) TableName() string {
	return "registry_personal_access_tokens"
}
