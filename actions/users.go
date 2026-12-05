package actions

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

var ErrLastEnabledAdministrator = errors.New("the last enabled administrator cannot be removed")
var ErrUserAlreadyEnrolled = errors.New("this user has already established browser credentials")

func CreateUser(ctx context.Context, actor *models.User, name, email string, administrator bool, lifetime time.Duration) (models.User, string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	name = strings.TrimSpace(name)
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || name == "" || lifetime <= 0 {
		return models.User{}, "", errors.New("invalid account details")
	}
	var user models.User
	var invitation string
	err = db.Transaction(ctx, func(ctx context.Context) error {
		user = models.User{Name: name, Email: email, Password: "OPAQUE-only:" + randomCredential(), Administrator: administrator}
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

func UpdateUser(ctx context.Context, actor *models.User, user *models.User, name, email string, administrator, disabled bool) error {
	email = strings.ToLower(strings.TrimSpace(email))
	name = strings.TrimSpace(name)
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || name == "" {
		return errors.New("invalid account details")
	}

	event := "user.updated"
	if !user.Disabled && disabled {
		event = "user.disabled"
	} else if user.Administrator && !administrator {
		event = "user.demoted"
	}

	err = db.Transaction(ctx, func(ctx context.Context) error {
		if user.Email != email {
			if _, err := db.Exec(ctx, "UPDATE registry_personal_access_tokens SET subject = ? WHERE subject = ?", email, user.Email); err != nil {
				return err
			}
			if _, err := db.Exec(ctx, "UPDATE registry_access_tokens SET subject = ? WHERE subject = ?", email, user.Email); err != nil {
				return err
			}
		}
		result, err := db.Exec(ctx, `
			UPDATE users
			SET name = ?, email = ?, administrator = ?, disabled = ?, updated_at = ?
			WHERE id = ? AND (
				(? = 1 AND ? = 0) OR administrator = 0 OR disabled = 1 OR
				(SELECT COUNT(*) FROM users WHERE administrator = 1 AND disabled = 0) > 1
			)`,
			name, email, administrator, disabled, date.Now(ctx), user.ID,
			administrator, disabled,
		)
		if err != nil {
			return fmt.Errorf("update user: %w", err)
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed == 0 {
			return ErrLastEnabledAdministrator
		}
		return AuditAuthentication(ctx, actor.Email, user.Email, event, "success")
	})
	if errors.Is(err, ErrLastEnabledAdministrator) {
		if auditErr := AuditAuthentication(ctx, actor.Email, user.Email, event, "rejected_last_administrator"); auditErr != nil {
			return fmt.Errorf("record rejected user update: %w", auditErr)
		}
		return err
	}
	return err
}

func DeleteUser(ctx context.Context, actor *models.User, user *models.User) error {
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := db.Exec(ctx, "DELETE FROM enrollment_invitations WHERE user_id = ?", user.ID); err != nil {
			return err
		}
		if _, err := db.Exec(ctx, "DELETE FROM opaque_login_requests WHERE user_id = ?", user.ID); err != nil {
			return err
		}
		result, err := db.Exec(ctx, `
			DELETE FROM users
			WHERE id = ? AND (
				administrator = 0 OR disabled = 1 OR
				(SELECT COUNT(*) FROM users WHERE administrator = 1 AND disabled = 0) > 1
			)`, user.ID)
		if err != nil {
			return fmt.Errorf("delete user: %w", err)
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed == 0 {
			return ErrLastEnabledAdministrator
		}
		if _, err := db.Exec(ctx, "DELETE FROM registry_access_tokens WHERE subject = ?", user.Email); err != nil {
			return err
		}
		if _, err := db.Exec(ctx, "DELETE FROM registry_personal_access_tokens WHERE subject = ?", user.Email); err != nil {
			return err
		}
		return AuditAuthentication(ctx, actor.Email, user.Email, "user.deleted", "success")
	})
	if errors.Is(err, ErrLastEnabledAdministrator) {
		if auditErr := AuditAuthentication(ctx, actor.Email, user.Email, "user.deleted", "rejected_last_administrator"); auditErr != nil {
			return fmt.Errorf("record rejected user deletion: %w", auditErr)
		}
	}
	return err
}

func IssueEnrollmentInvitation(ctx context.Context, actor *models.User, user *models.User, lifetime time.Duration) (string, error) {
	if user.Disabled {
		if err := AuditAuthentication(ctx, actor.Email, user.Email, "invitation.issued", "rejected_disabled_account"); err != nil {
			return "", err
		}
		return "", errors.New("disabled accounts cannot be invited")
	}
	if user.OpaqueRecord != nil {
		if err := AuditAuthentication(ctx, actor.Email, user.Email, "invitation.issued", "rejected_already_enrolled"); err != nil {
			return "", err
		}
		return "", ErrUserAlreadyEnrolled
	}
	var invitation string
	err := db.Transaction(ctx, func(ctx context.Context) error {
		now := date.Now(ctx).Unix()
		if _, err := model.Query[models.EnrollmentInvitation]().
			WhereEq("user_id", user.ID).WhereNull("consumed_at").
			Update(ctx, db.Values{"consumed_at": now}); err != nil {
			return err
		}
		var err error
		invitation, err = NewEnrollmentInvitation(ctx, user.ID, lifetime)
		if err != nil {
			return err
		}
		return AuditAuthentication(ctx, actor.Email, user.Email, "invitation.issued", "success")
	})
	if err != nil {
		return "", err
	}
	return invitation, nil
}
