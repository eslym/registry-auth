package actions

import (
	"context"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/bytemare/opaque"
	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

var ErrAuthentication = errors.New("authentication failed")

type ProtocolMessage struct {
	Value string `json:"value"`
	Tx    string `json:"tx,omitempty"`
}

func EnrollmentResponse(ctx context.Context, invitation, value string) (ProtocolMessage, error) {
	userID, err := invitedUser(ctx, invitation)
	if err != nil {
		return ProtocolMessage{}, rejectAuthentication(ctx, "unknown", "enrollment")
	}
	server, err := opaqueServer(ctx)
	if err != nil {
		return ProtocolMessage{}, err
	}
	input, err := decodeMessage(value)
	if err != nil {
		return ProtocolMessage{}, rejectAuthentication(ctx, strconv.FormatInt(userID, 10), "enrollment")
	}
	request, err := server.Deserialize.RegistrationRequest(input)
	if err != nil {
		return ProtocolMessage{}, rejectAuthentication(ctx, strconv.FormatInt(userID, 10), "enrollment")
	}
	response, err := server.RegistrationResponse(request, []byte(strconv.FormatInt(userID, 10)), nil)
	if err != nil {
		return ProtocolMessage{}, rejectAuthentication(ctx, strconv.FormatInt(userID, 10), "enrollment")
	}
	return ProtocolMessage{Value: base64.RawURLEncoding.EncodeToString(response.Serialize())}, nil
}

func Enroll(ctx context.Context, invitation, value string) error {
	server, err := opaqueServer(ctx)
	if err != nil {
		return err
	}
	input, err := decodeMessage(value)
	if err != nil {
		return rejectAuthentication(ctx, "unknown", "enrollment")
	}
	if _, err := server.Deserialize.RegistrationRecord(input); err != nil {
		return rejectAuthentication(ctx, "unknown", "enrollment")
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
		return AuditAuthentication(ctx, strconv.FormatInt(user.ID, 10), strconv.FormatInt(user.ID, 10), "enrollment", "success")
	})
	if err != nil {
		return rejectAuthentication(ctx, "unknown", "enrollment")
	}
	return nil
}

func LoginResponse(ctx context.Context, email, value, binding string) (ProtocolMessage, error) {
	server, err := opaqueServer(ctx)
	if err != nil {
		return ProtocolMessage{}, err
	}
	input, err := decodeMessage(value)
	if err != nil {
		return ProtocolMessage{}, rejectAuthentication(ctx, "unknown", "login")
	}
	ke1, err := server.Deserialize.KE1(input)
	if err != nil {
		return ProtocolMessage{}, rejectAuthentication(ctx, "unknown", "login")
	}
	users, err := model.Query[models.User]().WhereEq("email", strings.ToLower(email)).
		WhereEq("disabled", false).WhereNotNull("opaque_record").Get(ctx)
	if err != nil {
		return ProtocolMessage{}, errors.New("authentication unavailable")
	}
	var id *int64
	conf := opaque.DefaultConfiguration()
	record, err := conf.GetFakeRecord([]byte("unknown:" + strings.ToLower(email)))
	if err != nil {
		return ProtocolMessage{}, errors.New("authentication unavailable")
	}
	if len(users) == 1 {
		user := users[0]
		data, err := decodeMessage(*user.OpaqueRecord)
		if err != nil {
			return ProtocolMessage{}, errors.New("authentication unavailable")
		}
		registration, err := server.Deserialize.RegistrationRecord(data)
		if err != nil {
			return ProtocolMessage{}, errors.New("authentication unavailable")
		}
		id = &user.ID
		record = &opaque.ClientRecord{RegistrationRecord: registration, CredentialIdentifier: []byte(strconv.FormatInt(user.ID, 10))}
	}
	ke2, output, err := server.GenerateKE2(ke1, record)
	if err != nil {
		return ProtocolMessage{}, rejectAuthentication(ctx, "unknown", "login")
	}
	encrypted, err := crypt.EncryptString(ctx, base64.RawURLEncoding.EncodeToString(output.ClientMAC))
	clear(output.ClientMAC)
	clear(output.SessionSecret)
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
		pending := models.OpaqueLoginRequest{ID: credentialVerifier(tx), Binding: credentialVerifier(binding), UserID: id, ExpectedMAC: encrypted, ExpiresAt: date.Now(ctx).Add(5 * time.Minute).Unix()}
		return model.Create(ctx, &pending)
	})
	if err != nil {
		return ProtocolMessage{}, errors.New("authentication unavailable")
	}
	return ProtocolMessage{Value: base64.RawURLEncoding.EncodeToString(ke2.Serialize()), Tx: tx}, nil
}

func FinishLogin(ctx context.Context, tx, value, binding string) (*models.User, error) {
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
		return nil, rejectAuthentication(ctx, "unknown", "login")
	}
	server, err := opaqueServer(ctx)
	if err != nil {
		return nil, err
	}
	input, err := decodeMessage(value)
	if err != nil {
		return nil, rejectAuthentication(ctx, "unknown", "login")
	}
	ke3, err := server.Deserialize.KE3(input)
	if err != nil {
		return nil, rejectAuthentication(ctx, "unknown", "login")
	}
	encodedMac, err := crypt.DecryptString(ctx, pending.ExpectedMAC)
	if err != nil {
		return nil, errors.New("authentication unavailable")
	}
	mac, err := decodeMessage(encodedMac)
	if err != nil {
		return nil, errors.New("authentication unavailable")
	}
	defer clear(mac)
	if err := server.LoginFinish(ke3, mac); err != nil || pending.UserID == nil {
		return nil, rejectAuthentication(ctx, "unknown", "login")
	}
	user, err := model.Query[models.User]().WhereEq("id", *pending.UserID).WhereEq("disabled", false).First(ctx)
	if err != nil {
		return nil, rejectAuthentication(ctx, "unknown", "login")
	}
	if err := AuditAuthentication(ctx, strconv.FormatInt(user.ID, 10), strconv.FormatInt(user.ID, 10), "login", "success"); err != nil {
		return nil, errors.New("authentication unavailable")
	}
	return &user, nil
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

func opaqueServer(ctx context.Context) (*opaque.Server, error) {
	setup, err := model.Find[models.BrowserAuthSetup](ctx, int64(1))
	if err != nil {
		return nil, errors.New("authentication unavailable; local bootstrap is required")
	}
	encrypted := setup.KeyMaterial
	encoded, err := crypt.DecryptString(ctx, encrypted)
	if err != nil {
		return nil, errors.New("could not unlock authentication setup")
	}
	data, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return nil, errors.New("invalid authentication setup")
	}
	defer clear(data)
	conf := opaque.DefaultConfiguration()
	material, err := conf.DecodeServerKeyMaterial(data)
	if err != nil {
		return nil, errors.New("invalid authentication setup")
	}
	server, err := conf.Server()
	if err != nil {
		return nil, errors.New("invalid authentication configuration")
	}
	if err := server.SetKeyMaterial(material); err != nil {
		return nil, errors.New("invalid authentication setup")
	}
	return server, nil
}

func decodeMessage(value string) ([]byte, error) {
	if len(value) == 0 || len(value) > 2048 {
		return nil, ErrAuthentication
	}
	return base64.RawURLEncoding.Strict().DecodeString(value)
}

func rejectAuthentication(ctx context.Context, target, event string) error {
	if err := AuditAuthentication(ctx, "browser", target, event, "rejected"); err != nil {
		return errors.New("could not record authentication outcome")
	}
	return ErrAuthentication
}
