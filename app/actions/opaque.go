package actions

import (
	"context"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/event"
	"go.laravel.com/hash"
	"go.laravel.com/model"

	"github.com/eslym/registry-auth/app/events"
	"github.com/eslym/registry-auth/app/models"
	"github.com/eslym/registry-auth/app/opaqueauth"
	"github.com/eslym/registry-auth/app/services"
)

var ErrAuthentication = errors.New("authentication failed")

type ProtocolMessage struct {
	Value string `json:"value"`
	Tx    string `json:"tx,omitempty"`
}

func EnrollmentResponse(ctx context.Context, invitation, value string) (ProtocolMessage, error) {
	userID, err := invitedUser(ctx, invitation)
	if err != nil {
		return ProtocolMessage{}, rejectAuthentication(ctx, nil, events.Enrollment)
	}
	server, err := opaqueServer(ctx)
	if err != nil {
		return ProtocolMessage{}, err
	}
	response, err := server.CreateRegistrationResponse(strconv.FormatInt(userID, 10), value)
	if err != nil {
		return ProtocolMessage{}, rejectAuthentication(ctx, &userID, events.Enrollment)
	}
	return ProtocolMessage{Value: response}, nil
}

func Enroll(ctx context.Context, invitation, value string) error {
	server, err := opaqueServer(ctx)
	if err != nil {
		return err
	}
	if err := server.ValidateRegistrationRecord(value); err != nil {
		return rejectAuthentication(ctx, nil, events.Enrollment)
	}
	err = db.Transaction(ctx, func(ctx context.Context) error {
		now := date.Now(ctx).Unix()
		record, err := model.Query[models.EnrollmentInvitation]().
			WhereEq("verifier", credentialVerifier(invitation)).
			WhereNull("consumed_at").WhereGt("expires_at", now).First(ctx)
		if err != nil {
			return ErrAuthentication
		}
		changed, err := model.Query[models.EnrollmentInvitation]().
			WhereEq("verifier", record.ID).WhereNull("consumed_at").WhereGt("expires_at", now).
			Update(ctx, db.Values{"consumed_at": now})
		if err != nil {
			return err
		}
		if changed != 1 {
			return ErrAuthentication
		}
		user, err := model.Query[models.User]().WhereEq("id", record.UserID).
			WhereEq("disabled", false).WhereNull("opaque_record").First(ctx)
		if err != nil {
			return ErrAuthentication
		}
		updated, err := model.Query[models.User]().WhereEq("id", user.ID).
			WhereEq("disabled", false).WhereNull("opaque_record").
			Update(ctx, db.Values{"opaque_record": value})
		if err != nil {
			return errors.New("could not save enrollment")
		}
		if updated != 1 {
			return ErrAuthentication
		}
		return event.Dispatch(ctx, events.EnrollmentCompleted{UserID: user.ID, Recovery: record.Recovery})
	})
	if err != nil {
		return rejectAuthentication(ctx, nil, events.Enrollment)
	}
	return nil
}

func LoginResponse(ctx context.Context, email, value, binding string) (ProtocolMessage, error) {
	return loginResponse(ctx, email, value, binding, events.Login)
}

func PasswordChangeResponse(ctx context.Context, email, value, binding string) (ProtocolMessage, error) {
	return loginResponse(ctx, email, value, binding, events.PasswordChange)
}

func CredentialConfirmationResponse(ctx context.Context, email, value, binding string) (ProtocolMessage, error) {
	return loginResponse(ctx, email, value, binding, events.CredentialConfirmation)
}

func loginResponse(ctx context.Context, email, value, binding string, purpose events.AuthenticationPurpose) (ProtocolMessage, error) {
	server, err := opaqueServer(ctx)
	if err != nil {
		return ProtocolMessage{}, err
	}
	users, err := model.Query[models.User]().WhereEq("email", strings.ToLower(email)).
		WhereEq("disabled", false).WhereNotNull("opaque_record").Get(ctx)
	if err != nil {
		return ProtocolMessage{}, errors.New("authentication unavailable")
	}
	var id *int64
	var registrationRecord *string
	var storedCredentialVerifier *string
	var authGeneration int64
	identifier := "unknown:" + strings.ToLower(email)
	if len(users) == 1 {
		user := users[0]
		id = &user.ID
		registrationRecord = user.OpaqueRecord
		verifier := credentialVerifier(*user.OpaqueRecord)
		storedCredentialVerifier = &verifier
		authGeneration = user.AuthGeneration
		identifier = strconv.FormatInt(user.ID, 10)
	}
	start, err := server.StartLogin(identifier, registrationRecord, value)
	if err != nil {
		if purpose == events.Login {
			id = nil
		}
		return ProtocolMessage{}, rejectAuthentication(ctx, id, purpose)
	}
	encrypted, err := crypt.EncryptString(ctx, start.ServerLoginState)
	if err != nil {
		return ProtocolMessage{}, errors.New("authentication unavailable")
	}
	tx := randomCredential()
	err = db.Transaction(ctx, func(ctx context.Context) error {
		now := date.Now(ctx).Unix()
		if _, err := model.Query[models.OpaqueLoginRequest]().WhereLe("expires_at", now).
			OrWhereEq("binding", credentialVerifier(binding)).Delete(ctx); err != nil {
			return err
		}
		count, err := model.Query[models.OpaqueLoginRequest]().Count(ctx)
		if err != nil || count >= 1024 {
			return errors.New("authentication busy")
		}
		pending := models.OpaqueLoginRequest{
			ID: credentialVerifier(tx), Binding: credentialVerifier(binding), UserID: id,
			CredentialVerifier: storedCredentialVerifier, AuthGeneration: authGeneration,
			ServerLoginState: encrypted, ExpiresAt: date.Now(ctx).Add(5 * time.Minute).Unix(),
		}
		return model.Create(ctx, &pending)
	})
	if err != nil {
		return ProtocolMessage{}, errors.New("authentication unavailable")
	}
	return ProtocolMessage{Value: start.LoginResponse, Tx: tx}, nil
}

func FinishLogin(ctx context.Context, tx, value, binding string) (*models.User, error) {
	user, err := finishLogin(ctx, tx, value, binding)
	if err != nil {
		return nil, rejectAuthentication(ctx, nil, events.Login)
	}
	if err := event.Dispatch(ctx, events.UserLoggedIn{UserID: user.ID}); err != nil {
		return nil, errors.New("authentication unavailable")
	}
	return user, nil
}

func ConfirmCredential(ctx context.Context, userID int64, tx, value, binding string) (*models.User, error) {
	user, err := finishLogin(ctx, tx, value, binding)
	if err != nil || user.ID != userID {
		return nil, rejectAuthentication(ctx, &userID, events.CredentialConfirmation)
	}
	return user, nil
}

func finishLogin(ctx context.Context, tx, value, binding string) (*models.User, error) {
	var pending models.OpaqueLoginRequest
	err := db.Transaction(ctx, func(ctx context.Context) error {
		now := date.Now(ctx).Unix()
		record, err := model.Query[models.OpaqueLoginRequest]().
			WhereEq("verifier", credentialVerifier(tx)).WhereEq("binding", credentialVerifier(binding)).
			WhereGt("expires_at", now).First(ctx)
		if err != nil {
			return err
		}
		deleted, err := model.Query[models.OpaqueLoginRequest]().
			WhereEq("verifier", record.ID).WhereEq("binding", credentialVerifier(binding)).
			WhereGt("expires_at", now).Delete(ctx)
		if err != nil || deleted != 1 {
			return ErrAuthentication
		}
		pending = record
		return nil
	})
	if err != nil {
		return nil, err
	}
	server, err := opaqueServer(ctx)
	if err != nil {
		return nil, err
	}
	state, err := crypt.DecryptString(ctx, pending.ServerLoginState)
	if err != nil {
		return nil, errors.New("authentication unavailable")
	}
	if _, err := server.FinishLogin(state, value); err != nil || pending.UserID == nil {
		return nil, ErrAuthentication
	}
	user, err := model.Query[models.User]().
		WhereEq("id", *pending.UserID).WhereEq("disabled", false).
		WhereEq("auth_generation", pending.AuthGeneration).WhereNotNull("opaque_record").First(ctx)
	if err != nil {
		return nil, ErrAuthentication
	}
	if pending.CredentialVerifier == nil || credentialVerifier(*user.OpaqueRecord) != *pending.CredentialVerifier {
		return nil, ErrAuthentication
	}
	return &user, nil
}

func PasswordChangeRegistrationResponse(ctx context.Context, userID int64, value string) (ProtocolMessage, error) {
	server, err := opaqueServer(ctx)
	if err != nil {
		return ProtocolMessage{}, err
	}
	id := strconv.FormatInt(userID, 10)
	response, err := server.CreateRegistrationResponse(id, value)
	if err != nil {
		return ProtocolMessage{}, rejectAuthentication(ctx, &userID, events.PasswordChange)
	}
	return ProtocolMessage{Value: response}, nil
}

func ChangePassword(ctx context.Context, userID int64, tx, value, binding, registrationRecord string) error {
	server, err := opaqueServer(ctx)
	if err == nil {
		err = server.ValidateRegistrationRecord(registrationRecord)
	}
	if err != nil {
		return rejectAuthentication(ctx, &userID, events.PasswordChange)
	}

	user, err := finishLogin(ctx, tx, value, binding)
	if err != nil || user.ID != userID {
		return rejectAuthentication(ctx, &userID, events.PasswordChange)
	}
	opaqueOnlyPassword := NewOpaqueOnlyPassword()
	passwordHash, err := hash.Make(ctx, opaqueOnlyPassword)
	if err != nil {
		if err := event.Dispatch(ctx, events.PasswordUpdate{UserID: userID, Outcome: events.Rejected}); err != nil {
			return errors.New("could not record password change outcome")
		}
		return errors.New("could not update password credentials")
	}

	err = db.Transaction(ctx, func(ctx context.Context) error {
		changed, err := model.Query[models.User]().
			WhereEq("id", userID).
			WhereEq("opaque_record", *user.OpaqueRecord).
			WhereEq("disabled", false).
			Update(ctx, db.Values{"opaque_record": registrationRecord, "password": passwordHash})
		if err != nil {
			return err
		}
		if changed != 1 {
			return ErrAuthentication
		}
		return event.Dispatch(ctx, events.PasswordUpdate{UserID: userID, Outcome: events.Success})
	})
	if err != nil {
		if err := event.Dispatch(ctx, events.PasswordUpdate{UserID: userID, Outcome: events.Rejected}); err != nil {
			return errors.New("could not record password change outcome")
		}
		return errors.New("could not update password credentials")
	}
	return nil
}

func invitedUser(ctx context.Context, invitation string) (int64, error) {
	if len(invitation) != 43 {
		return 0, ErrAuthentication
	}
	record, err := model.Query[models.EnrollmentInvitation]().
		Join("users", "users.id", "=", "user_id").
		WhereEq("verifier", credentialVerifier(invitation)).WhereNull("consumed_at").
		WhereGt("expires_at", date.Now(ctx).Unix()).WhereEq("users.disabled", false).
		WhereNull("users.opaque_record").First(ctx)
	return record.UserID, err
}

func opaqueServer(ctx context.Context) (*opaqueauth.Server, error) {
	server, err := opaqueauth.NewServer(services.From(ctx).OpaqueServerKey)
	if err != nil {
		return nil, errors.New("authentication unavailable; AUTH_OPAQUE_SERVER_SETUP must be configured")
	}
	return server, nil
}

func decodeMessage(value string) ([]byte, error) {
	if len(value) == 0 || len(value) > 2048 {
		return nil, ErrAuthentication
	}
	return base64.RawURLEncoding.Strict().DecodeString(value)
}

func rejectAuthentication(ctx context.Context, userID *int64, purpose events.AuthenticationPurpose) error {
	if err := event.Dispatch(ctx, events.BrowserAuthenticationRejected{UserID: userID, Purpose: purpose}); err != nil {
		return errors.New("could not record authentication outcome")
	}
	return ErrAuthentication
}
