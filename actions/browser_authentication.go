package actions

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/bytemare/opaque"
	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

func BootstrapAdministrator(ctx context.Context, origin, name, email string, lifetime time.Duration) (string, error) {
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || len(email) > 254 || strings.TrimSpace(name) == "" || len(name) > 120 {
		return "", errors.New("provide a valid email address and administrator name")
	}
	public, err := url.Parse(origin)
	if err != nil || public.Scheme != "https" || public.Host == "" || public.RawQuery != "" || public.Fragment != "" || public.User != nil || (public.Path != "" && public.Path != "/") {
		return "", errors.New("APP_PUBLIC_ORIGIN must be an HTTPS origin")
	}
	if lifetime <= 0 {
		return "", errors.New("invitation lifetime must be positive")
	}
	conf := opaque.DefaultConfiguration()
	private, publicKey := conf.KeyGen()
	publicKeyBytes := publicKey.Encode()
	material := &opaque.ServerKeyMaterial{
		PrivateKey:     private,
		PublicKeyBytes: publicKeyBytes,
		OPRFGlobalSeed: conf.GenerateOPRFSeed(),
		Identity:       publicKeyBytes,
	}
	encrypted, err := crypt.EncryptString(ctx, base64.RawURLEncoding.EncodeToString(material.Encode()))
	material.Flush()
	if err != nil {
		return "", errors.New("could not protect authentication setup")
	}
	token := randomCredential()
	err = db.Transaction(ctx, func(ctx context.Context) error {
		result, err := db.Exec(ctx, "INSERT OR IGNORE INTO browser_auth_setup (id, key_material) VALUES (1, ?)", encrypted)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return errors.New("initial administrator enrollment has already been initiated")
		}
		user := models.User{Name: name, Email: strings.ToLower(email), Password: "OPAQUE-only:" + randomCredential(), Administrator: true}
		if err := model.Create(ctx, &user); err != nil {
			return err
		}
		_, err = db.Exec(ctx, `INSERT INTO enrollment_invitations (verifier, user_id, expires_at) VALUES (?, ?, ?)`,
			credentialVerifier(token), user.ID, date.Now(ctx).Add(lifetime).Unix())
		if err != nil {
			return err
		}
		return AuditAuthentication(ctx, "local-operator", user.Email, "bootstrap", "success")
	})
	if err != nil {
		if auditErr := AuditAuthentication(ctx, "local-operator", strings.ToLower(email), "bootstrap", "rejected"); auditErr != nil {
			return "", auditErr
		}
		return "", err
	}
	return strings.TrimRight(origin, "/") + "/enroll#" + token, nil
}

func AuditAuthentication(ctx context.Context, actor, target, event, outcome string) error {
	_, err := db.Exec(ctx, `INSERT INTO security_audit_events (actor, target, event, outcome, occurred_at) VALUES (?, ?, ?, ?, ?)`,
		actor, target, event, outcome, date.Now(ctx).Unix())
	return err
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
