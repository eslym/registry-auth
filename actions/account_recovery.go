package actions

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

var (
	ErrRecoveryUnavailable = errors.New("account recovery is unavailable")
	ErrRecoveryNotEligible = errors.New("account is not eligible for recovery")
)

func IssueRecoveryInvitation(ctx context.Context, actor, target *models.User, lifetime time.Duration) (string, error) {
	var invitation string
	err := db.TransactionWithAttempts(ctx, 3, func(ctx context.Context) error {
		current, err := model.Find[models.User](ctx, target.ID)
		if err != nil {
			return err
		}
		if current.Disabled || current.OpaqueRecord == nil {
			return ErrRecoveryNotEligible
		}
		if _, err := model.Query[models.EnrollmentInvitation]().
			WhereEq("user_id", current.ID).WhereNull("consumed_at").
			Update(ctx, db.Values{"consumed_at": date.Now(ctx).Unix()}); err != nil {
			return err
		}
		if _, err := model.Query[models.OpaqueLoginRequest]().
			WhereEq("user_id", current.ID).Delete(ctx); err != nil {
			return err
		}
		now := date.Now(ctx).Unix()
		if _, err := model.Query[models.RegistryPersonalAccessToken]().
			WhereEq("user_id", current.ID).WhereNull("revoked_at").
			Update(ctx, db.Values{"paused_at": now}); err != nil {
			return err
		}
		if _, err := model.Query[models.RegistryPersonalAccessToken]().
			WhereEq("user_id", current.ID).Increment(ctx, "generation", 1); err != nil {
			return err
		}
		if _, err := db.Table("sessions").WhereEq("user_id", current.ID).Delete(ctx); err != nil {
			return err
		}
		changed, err := model.Query[models.User]().
			WhereEq("id", current.ID).WhereEq("auth_generation", current.AuthGeneration).
			WhereNotNull("opaque_record").
			Update(ctx, db.Values{"opaque_record": nil, "auth_generation": current.AuthGeneration + 1})
		if err != nil {
			return err
		}
		if changed != 1 {
			return ErrRecoveryNotEligible
		}
		invitation, err = NewRecoveryInvitation(ctx, current.ID, lifetime)
		if err != nil {
			return err
		}
		if err := AuditAuthentication(ctx, actor.Email, current.Email, "account.recovery.invitation_issued", "success"); err != nil {
			return err
		}
		if actor.Email == "local-operator" {
			return AuditAuthentication(ctx, actor.Email, current.Email, "account.recovery.local", "success")
		}
		return nil
	})
	if err != nil {
		outcome := "rejected"
		if errors.Is(err, ErrRecoveryNotEligible) {
			outcome = "rejected_ineligible"
		}
		if auditErr := AuditAuthentication(ctx, actor.Email, target.Email, "account.recovery.invitation_issued", outcome); auditErr != nil {
			return "", fmt.Errorf("record rejected recovery invitation: %w", auditErr)
		}
		return "", err
	}
	return invitation, nil
}

func RecoverAdministrator(ctx context.Context, email, origin string, lifetime time.Duration) (string, error) {
	user, err := model.Query[models.User]().WhereEq("email", email).
		WhereEq("administrator", true).WhereEq("disabled", false).WhereNotNull("opaque_record").First(ctx)
	if err != nil {
		if auditErr := AuditAuthentication(ctx, "local-operator", email, "account.recovery.local", "rejected"); auditErr != nil {
			return "", fmt.Errorf("record rejected local recovery: %w", auditErr)
		}
		if db.IsNotFound(err) {
			return "", ErrRecoveryNotEligible
		}
		return "", err
	}
	localOperator := &models.User{Email: "local-operator"}
	invitation, err := IssueRecoveryInvitation(ctx, localOperator, &user, lifetime)
	if err != nil {
		return "", err
	}
	return origin + "/enroll#" + invitation, nil
}
