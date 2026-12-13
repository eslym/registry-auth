package actions

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"

	"github.com/eslym/registry-auth/app/models"
	"github.com/eslym/registry-auth/app/opaqueauth"
	"github.com/eslym/registry-auth/app/registry"
	"github.com/eslym/registry-auth/app/services"
)

type administratorDetails struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

func (f *administratorDetails) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(254)),
	)
}

func BootstrapAdministrator(ctx context.Context, origin, name, email string, lifetime time.Duration) (string, error) {
	details := administratorDetails{
		Name:  strings.TrimSpace(name),
		Email: strings.ToLower(strings.TrimSpace(email)),
	}
	failed, err := validation.Validate(ctx, &details)
	if err != nil {
		return "", err
	}
	if len(failed) > 0 {
		return "", errors.New("provide a valid email address and administrator name")
	}
	if err := registry.ValidatePublicOrigin(origin); err != nil {
		return "", errors.New("APP_PUBLIC_ORIGIN must be an HTTPS origin or a loopback HTTP origin")
	}
	if lifetime <= 0 {
		return "", errors.New("invitation lifetime must be positive")
	}
	if _, err := opaqueauth.NewServer(services.From(ctx).OpaqueServerKey); err != nil {
		return "", err
	}
	var invitation string
	err = db.Transaction(ctx, func(ctx context.Context) error {
		user := models.User{
			Name: details.Name, Email: details.Email,
			Password: NewOpaqueOnlyPassword(), Administrator: true,
		}
		if err := model.Create(ctx, &user); err != nil {
			return err
		}
		administrators, err := model.Query[models.User]().WhereEq("administrator", true).Count(ctx)
		if err != nil {
			return err
		}
		if administrators != 1 {
			return errors.New("initial administrator enrollment has already been initiated")
		}
		invitation, err = NewEnrollmentInvitation(ctx, user.ID, lifetime)
		if err != nil {
			return err
		}
		return AuditAuthentication(ctx, "local-operator", models.AuditUser(user.ID), "bootstrap", "success")
	})
	if err != nil {
		if auditErr := AuditAuthentication(ctx, "local-operator", strings.ToLower(email), "bootstrap", "rejected"); auditErr != nil {
			return "", auditErr
		}
		return "", err
	}
	return strings.TrimRight(origin, "/") + "/enroll#" + invitation, nil
}

func AuditAuthentication(ctx context.Context, actor, target, event, outcome string) error {
	audit := models.SecurityAuditEvent{Actor: actor, Target: target, Event: event, Outcome: outcome, OccurredAt: date.Now(ctx).Unix()}
	return model.Create(ctx, &audit)
}

func NewEnrollmentInvitation(ctx context.Context, userID int64, lifetime time.Duration) (string, error) {
	if lifetime <= 0 {
		return "", errors.New("invitation lifetime must be positive")
	}
	token := randomCredential()
	invitation := models.EnrollmentInvitation{
		ID:        credentialVerifier(token),
		UserID:    userID,
		ExpiresAt: date.Now(ctx).Add(lifetime).Unix(),
	}
	if err := model.Create(ctx, &invitation); err != nil {
		return "", err
	}
	return token, nil
}

func NewRecoveryInvitation(ctx context.Context, userID int64, lifetime time.Duration) (string, error) {
	if lifetime <= 0 {
		return "", errors.New("invitation lifetime must be positive")
	}
	token := randomCredential()
	invitation := models.EnrollmentInvitation{
		ID: credentialVerifier(token), UserID: userID,
		ExpiresAt: date.Now(ctx).Add(lifetime).Unix(), Recovery: true,
	}
	if err := model.Create(ctx, &invitation); err != nil {
		return "", err
	}
	return token, nil
}

func NewOpaqueOnlyPassword() string {
	return "OPAQUE-only:" + randomCredential()
}

func randomCredential() string {
	value := make([]byte, 32)
	if _, err := rand.Read(value); err != nil {
		panic("secure randomness unavailable")
	}
	return base64.RawURLEncoding.EncodeToString(value)
}

func credentialVerifier(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
