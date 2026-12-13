package actions

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/model"

	"github.com/eslym/registry-auth/app/events"
	"github.com/eslym/registry-auth/app/models"
)

var (
	ErrRecoveryUnavailable = errors.New("account recovery is unavailable")
	ErrRecoveryNotEligible = errors.New("account is not eligible for recovery")
)

func IssueRecoveryInvitation(ctx context.Context, actor, target *models.User, lifetime time.Duration) (string, error) {
	return issueRecoveryInvitation(ctx, &actor.ID, target, lifetime)
}

func issueRecoveryInvitation(ctx context.Context, administratorID *int64, target *models.User, lifetime time.Duration) (string, error) {
	localRecovery := administratorID == nil
	var invitation string
	err := db.TransactionWithAttempts(ctx, 3, func(ctx context.Context) error {
		current, err := model.Find[models.User](ctx, target.ID)
		if err != nil {
			return err
		}
		if !localRecovery && (current.Disabled || current.OpaqueRecord == nil) {
			return ErrRecoveryNotEligible
		}
		if localRecovery && !current.Administrator {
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
		query := model.Query[models.User]().
			WhereEq("id", current.ID).WhereEq("auth_generation", current.AuthGeneration)
		if !localRecovery {
			query = query.WhereEq("disabled", false).WhereNotNull("opaque_record")
		} else {
			query = query.WhereEq("administrator", true)
		}
		changed, err := query.Update(ctx, db.Values{
			"opaque_record": nil, "auth_generation": current.AuthGeneration + 1,
			"disabled": false,
		})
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
		if err := event.Dispatch(ctx, events.RecoveryInvitation{AdministratorID: administratorID, UserID: current.ID, Outcome: events.Success}); err != nil {
			return err
		}
		if localRecovery {
			return event.Dispatch(ctx, events.LocalRecovery{UserID: current.ID, Outcome: events.Success})
		}
		return nil
	})
	if err != nil {
		outcome := events.Rejected
		if errors.Is(err, ErrRecoveryNotEligible) {
			outcome = events.RejectedIneligible
		}
		if err := event.Dispatch(ctx, events.RecoveryInvitation{AdministratorID: administratorID, UserID: target.ID, Outcome: outcome}); err != nil {
			return "", fmt.Errorf("record rejected recovery invitation: %w", err)
		}
		return "", err
	}
	return invitation, nil
}

func RecoverAdministrator(ctx context.Context, email, origin string, lifetime time.Duration) (string, error) {
	user, err := model.Query[models.User]().WhereEq("email", email).
		WhereEq("administrator", true).First(ctx)
	if err != nil {
		if err := event.Dispatch(ctx, events.LocalRecovery{Email: email, Outcome: events.Rejected}); err != nil {
			return "", fmt.Errorf("record rejected local recovery: %w", err)
		}
		if db.IsNotFound(err) {
			return "", ErrRecoveryNotEligible
		}
		return "", err
	}
	invitation, err := issueRecoveryInvitation(ctx, nil, &user, lifetime)
	if err != nil {
		return "", err
	}
	return origin + "/enroll#" + invitation, nil
}
