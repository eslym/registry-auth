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

var ErrLastEnabledAdministrator = errors.New("the last enabled administrator cannot be removed")
var ErrUserAlreadyEnrolled = errors.New("this user has already established browser credentials")
var ErrUserDisabled = errors.New("disabled accounts cannot be invited")

type UserDetails struct {
	Name          string
	Email         string
	Administrator bool
	Disabled      bool
}

func CreateUser(ctx context.Context, actor *models.User, details UserDetails, lifetime time.Duration) (models.User, string, error) {
	if lifetime <= 0 {
		return models.User{}, "", errors.New("invitation lifetime must be positive")
	}
	var user models.User
	var invitation string
	err := db.Transaction(ctx, func(ctx context.Context) error {
		user = models.User{Name: details.Name, Email: details.Email, Password: "OPAQUE-only:" + randomCredential(), Administrator: details.Administrator, Disabled: details.Disabled}
		if err := model.Create(ctx, &user); err != nil {
			return err
		}
		var err error
		invitation, err = NewEnrollmentInvitation(ctx, user.ID, lifetime)
		if err != nil {
			return err
		}
		if err := AuditAuthentication(ctx, actor.Email, user.Email, "user.created", "success"); err != nil {
			return err
		}
		return AuditAuthentication(ctx, actor.Email, user.Email, "invitation.issued", "success")
	})
	if err != nil {
		return models.User{}, "", err
	}
	return user, invitation, nil
}

func UpdateUser(ctx context.Context, actor *models.User, user *models.User, details UserDetails) error {
	previousTarget := ""
	event := ""
	err := db.TransactionWithAttempts(ctx, 3, func(ctx context.Context) error {
		current, err := model.Find[models.User](ctx, user.ID)
		if err != nil {
			return err
		}
		previousTarget = fmt.Sprintf("user:%d (%s)", current.ID, current.Email)
		event = "user.updated"
		if !current.Disabled && details.Disabled {
			event = "user.disabled"
		}
		if current.Administrator && !details.Administrator && event != "user.disabled" {
			event = "user.demoted"
		}
		removingEnabledAdmin := current.Administrator && !current.Disabled &&
			(!details.Administrator || details.Disabled)
		if removingEnabledAdmin {
			count, err := model.Query[models.User]().
				WhereEq("administrator", true).WhereEq("disabled", false).Count(ctx)
			if err != nil {
				return err
			}
			if count <= 1 {
				return ErrLastEnabledAdministrator
			}
		}
		if current.Email != details.Email {
			if _, err := model.Query[models.RegistryPersonalAccessToken]().
				WhereEq("subject", current.Email).
				Update(ctx, db.Values{"subject": details.Email}); err != nil {
				return err
			}
			if _, err := model.Query[models.RegistryAccessToken]().
				WhereEq("subject", current.Email).
				Update(ctx, db.Values{"subject": details.Email}); err != nil {
				return err
			}
		}
		if err := model.Update(ctx, &current, db.Values{
			"name": details.Name, "email": details.Email,
			"administrator": details.Administrator, "disabled": details.Disabled,
		}); err != nil {
			return fmt.Errorf("update user: %w", err)
		}
		target := fmt.Sprintf("user:%d (%s)", current.ID, details.Email)
		return AuditAuthentication(ctx, actor.Email, target, event, "success")
	})
	if errors.Is(err, ErrLastEnabledAdministrator) {
		if auditErr := AuditAuthentication(ctx, actor.Email, previousTarget, event, "rejected_last_administrator"); auditErr != nil {
			return fmt.Errorf("record rejected user update: %w", auditErr)
		}
	}
	return err
}

func DeleteUser(ctx context.Context, actor *models.User, user *models.User) error {
	err := db.TransactionWithAttempts(ctx, 3, func(ctx context.Context) error {
		current, err := model.Find[models.User](ctx, user.ID)
		if err != nil {
			return err
		}
		if current.Administrator && !current.Disabled {
			count, err := model.Query[models.User]().
				WhereEq("administrator", true).WhereEq("disabled", false).Count(ctx)
			if err != nil {
				return err
			}
			if count <= 1 {
				return ErrLastEnabledAdministrator
			}
		}
		if _, err := model.Query[models.EnrollmentInvitation]().WhereEq("user_id", current.ID).Delete(ctx); err != nil {
			return err
		}
		if _, err := model.Query[models.OpaqueLoginRequest]().WhereEq("user_id", current.ID).Delete(ctx); err != nil {
			return err
		}
		if _, err := model.Query[models.RegistryAccessToken]().WhereEq("subject", current.Email).Delete(ctx); err != nil {
			return err
		}
		if _, err := model.Query[models.RegistryPersonalAccessToken]().WhereEq("subject", current.Email).Delete(ctx); err != nil {
			return err
		}
		if err := model.Delete(ctx, &current); err != nil {
			return fmt.Errorf("delete user: %w", err)
		}
		return AuditAuthentication(ctx, actor.Email, current.Email, "user.deleted", "success")
	})
	if errors.Is(err, ErrLastEnabledAdministrator) {
		if auditErr := AuditAuthentication(ctx, actor.Email, user.Email, "user.deleted", "rejected_last_administrator"); auditErr != nil {
			return fmt.Errorf("record rejected user deletion: %w", auditErr)
		}
	}
	return err
}

func IssueEnrollmentInvitation(ctx context.Context, actor *models.User, user *models.User, lifetime time.Duration) (string, error) {
	if lifetime <= 0 {
		return "", errors.New("invitation lifetime must be positive")
	}
	var invitation string
	var target string
	err := db.TransactionWithAttempts(ctx, 3, func(ctx context.Context) error {
		current, err := model.Find[models.User](ctx, user.ID)
		if err != nil {
			return err
		}
		target = current.Email
		if current.Disabled {
			return ErrUserDisabled
		}
		if current.OpaqueRecord != nil {
			return ErrUserAlreadyEnrolled
		}
		now := date.Now(ctx).Unix()
		if _, err := model.Query[models.EnrollmentInvitation]().
			WhereEq("user_id", current.ID).WhereNull("consumed_at").
			Update(ctx, db.Values{"consumed_at": now}); err != nil {
			return err
		}
		invitation, err = NewEnrollmentInvitation(ctx, current.ID, lifetime)
		if err != nil {
			return err
		}
		return AuditAuthentication(ctx, actor.Email, current.Email, "invitation.issued", "success")
	})
	if err != nil {
		outcome := ""
		if errors.Is(err, ErrUserDisabled) {
			outcome = "rejected_disabled_account"
		}
		if errors.Is(err, ErrUserAlreadyEnrolled) {
			outcome = "rejected_already_enrolled"
		}
		if outcome != "" {
			if auditErr := AuditAuthentication(ctx, actor.Email, target, "invitation.issued", outcome); auditErr != nil {
				return "", auditErr
			}
		}
		return "", err
	}
	return invitation, nil
}
