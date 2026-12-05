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
		userID, err := db.SelectOne[int64](ctx, `UPDATE enrollment_invitations SET consumed_at = ?
			WHERE verifier = ? AND consumed_at IS NULL AND expires_at > ? RETURNING user_id`,
			date.Now(ctx).Unix(), credentialVerifier(invitation), date.Now(ctx).Unix())
		if err != nil {
			return ErrAuthentication
		}
		result, err := db.Exec(ctx, `UPDATE users SET opaque_record = ? WHERE id = ? AND disabled = 0 AND opaque_record IS NULL`, value, userID)
		if err != nil {
			return errors.New("could not save enrollment")
		}
		count, err := result.RowsAffected()
		if err != nil || count != 1 {
			return ErrAuthentication
		}
		return AuditAuthentication(ctx, strconv.FormatInt(userID, 10), strconv.FormatInt(userID, 10), "enrollment", "success")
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
	users, err := db.Select[models.User](ctx, `SELECT * FROM users WHERE email = ? AND disabled = 0 AND opaque_record IS NOT NULL`, strings.ToLower(email))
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
		if _, err := db.Exec(ctx, `DELETE FROM opaque_login_requests WHERE expires_at <= ? OR binding = ?`, date.Now(ctx).Unix(), credentialVerifier(binding)); err != nil {
			return err
		}
		count, err := db.SelectOne[int64](ctx, "SELECT count(*) FROM opaque_login_requests")
		if err != nil || count >= 1024 {
			return errors.New("authentication busy")
		}
		_, err = db.Exec(ctx, `INSERT INTO opaque_login_requests (verifier, binding, user_id, expected_mac, expires_at) VALUES (?, ?, ?, ?, ?)`,
			credentialVerifier(tx), credentialVerifier(binding), id, encrypted, date.Now(ctx).Add(5*time.Minute).Unix())
		return err
	})
	if err != nil {
		return ProtocolMessage{}, errors.New("authentication unavailable")
	}
	return ProtocolMessage{Value: base64.RawURLEncoding.EncodeToString(ke2.Serialize()), Tx: tx}, nil
}

func FinishLogin(ctx context.Context, tx, value, binding string) (*models.User, string, error) {
	type pendingLogin struct {
		UserID      *int64
		ExpectedMac string
	}
	pending, err := db.SelectOne[pendingLogin](ctx, `DELETE FROM opaque_login_requests
		WHERE verifier = ? AND binding = ? AND expires_at > ? RETURNING user_id, expected_mac`,
		credentialVerifier(tx), credentialVerifier(binding), date.Now(ctx).Unix())
	if err != nil {
		return nil, "", rejectAuthentication(ctx, "unknown", "login")
	}
	server, err := opaqueServer(ctx)
	if err != nil {
		return nil, "", err
	}
	input, err := decodeMessage(value)
	if err != nil {
		return nil, "", rejectAuthentication(ctx, "unknown", "login")
	}
	ke3, err := server.Deserialize.KE3(input)
	if err != nil {
		return nil, "", rejectAuthentication(ctx, "unknown", "login")
	}
	encodedMac, err := crypt.DecryptString(ctx, pending.ExpectedMac)
	if err != nil {
		return nil, "", errors.New("authentication unavailable")
	}
	mac, err := decodeMessage(encodedMac)
	if err != nil {
		return nil, "", errors.New("authentication unavailable")
	}
	defer clear(mac)
	if err := server.LoginFinish(ke3, mac); err != nil || pending.UserID == nil {
		return nil, "", rejectAuthentication(ctx, "unknown", "login")
	}
	users, err := db.Select[models.User](ctx, `SELECT * FROM users WHERE id = ? AND disabled = 0`, *pending.UserID)
	if err != nil || len(users) != 1 {
		return nil, "", rejectAuthentication(ctx, "unknown", "login")
	}
	user := users[0]
	token := randomCredential()
	err = db.Transaction(ctx, func(ctx context.Context) error {
		_, err := db.Exec(ctx, `INSERT INTO web_sessions (verifier, user_id, created_at, last_seen_at) VALUES (?, ?, ?, ?)`,
			credentialVerifier(token), user.ID, date.Now(ctx).Unix(), date.Now(ctx).Unix())
		if err != nil {
			return errors.New("authentication unavailable")
		}
		return AuditAuthentication(ctx, strconv.FormatInt(user.ID, 10), strconv.FormatInt(user.ID, 10), "login", "success")
	})
	if err != nil {
		return nil, "", err
	}
	return &user, token, nil
}

func invitedUser(ctx context.Context, invitation string) (int64, error) {
	if len(invitation) != 43 {
		return 0, ErrAuthentication
	}
	userID, err := db.SelectOne[int64](ctx, `SELECT i.user_id FROM enrollment_invitations i JOIN users u ON u.id = i.user_id
		WHERE i.verifier = ? AND i.consumed_at IS NULL AND i.expires_at > ? AND u.disabled = 0 AND u.opaque_record IS NULL`,
		credentialVerifier(invitation), date.Now(ctx).Unix())
	return userID, err
}

func opaqueServer(ctx context.Context) (*opaque.Server, error) {
	encrypted, err := db.SelectOne[string](ctx, `SELECT key_material FROM browser_auth_setup WHERE id = 1`)
	if err != nil {
		return nil, errors.New("authentication unavailable; local bootstrap is required")
	}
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
