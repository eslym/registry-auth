package feature_test

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/factories"
	"app/models"
	"app/registry"
	"app/tests"
)

func TestAdministratorRecoveryInvitationEndsExistingAuthority(t *testing.T) {
	client := tests.New(t)
	admin := client.Create(factories.User, func(user *models.User) { user.Administrator = true })
	owner := client.Create(factories.User, func(user *models.User) { user.OpaqueRecord = new("old-opaque-record") })
	ownerID := owner.ID
	secret := sha256.Sum256([]byte("retained-pat-secret"))
	pat := models.RegistryPersonalAccessToken{
		ID: "recovery-test-pat", SecretHash: secret[:], Subject: fmt.Sprint(owner.ID),
		ExpiresAt: 2_000_000_000, ScopeCeiling: "repository:*:pull",
		UserID: &owner.ID, Name: "automation", Mode: "inherit",
	}
	if err := model.Create(client.Context(), &pat); err != nil {
		t.Fatal(err)
	}

	response := client.ActingAs(&admin).Post(fmt.Sprintf("/users/%d/recovery-invitations", owner.ID), url.Values{})
	response.AssertRedirect("/users")

	paused, err := model.Find[models.RegistryPersonalAccessToken](client.Context(), pat.ID)
	if err != nil || paused.PausedAt == nil || paused.Generation != 1 || string(paused.SecretHash) != string(secret[:]) {
		t.Fatalf("recovery did not durably pause the retained PAT and invalidate its generation: %+v, %v", paused, err)
	}
	recovered, err := model.Find[models.User](client.Context(), ownerID)
	if err != nil || recovered.OpaqueRecord != nil {
		t.Fatalf("recovery did not remove the old OPAQUE credential: %+v, %v", recovered, err)
	}
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor": admin.Email, "target": owner.Email, "event": "account.recovery.invitation_issued", "outcome": "success",
	})
	audits, err := model.Query[models.SecurityAuditEvent]().Get(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, audit := range audits {
		if strings.Contains(audit.Actor, "https://") || strings.Contains(audit.Target, "#") {
			t.Fatal("recovery invitation leaked into the security audit")
		}
	}
	for _, audit := range audits {
		if strings.Contains(audit.Actor, "retained-pat-secret") || strings.Contains(audit.Target, "retained-pat-secret") {
			t.Fatal("recovery audit exposed a PAT secret")
		}
	}
}

func TestOnlyAdministratorsCanIssueRecoveryInvitations(t *testing.T) {
	client := tests.New(t)
	actor := client.Create(factories.User)
	owner := client.Create(factories.User, func(user *models.User) { user.OpaqueRecord = new("existing-record") })

	client.ActingAs(&actor).
		Post(fmt.Sprintf("/users/%d/recovery-invitations", owner.ID), url.Values{}).
		AssertForbidden()

	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor": actor.Email, "target": owner.Email, "event": "account.recovery.invitation_issued", "outcome": "rejected_unauthorized",
	})
	current, err := model.Find[models.User](client.Context(), owner.ID)
	if err != nil || current.OpaqueRecord == nil || *current.OpaqueRecord != "existing-record" {
		t.Fatalf("unauthorized recovery changed the account credential: %+v, %v", current, err)
	}
}

func TestLocalAdministratorRecoveryCommandInvalidatesCredentials(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User, func(user *models.User) {
		user.Administrator = true
		user.OpaqueRecord = new("administrator-record")
	})

	client.Command("admin:recover --email=" + owner.Email).AssertSuccessful().AssertOutputContains("/enroll#")

	recovered, err := model.Find[models.User](client.Context(), owner.ID)
	if err != nil || recovered.OpaqueRecord != nil || recovered.AuthGeneration != 1 {
		t.Fatalf("local recovery did not invalidate the administrator's existing credential: %+v, %v", recovered, err)
	}
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor": "local-operator", "target": owner.Email, "event": "account.recovery.local", "outcome": "success",
	})
}

func TestRecoveryInvalidatesPreviouslyIssuedRegistryBearer(t *testing.T) {
	p := newHTTPSApplication(t)
	admin := p.clock.Create(factories.User, func(user *models.User) { user.Administrator = true })
	owner := p.clock.Create(factories.User, func(user *models.User) { user.OpaqueRecord = new("existing-record") })
	patSecret := []byte("recovery-preserves-this-pat-secret")
	patVerifier := sha256.Sum256(patSecret)
	pat := models.RegistryPersonalAccessToken{
		ID: "recovery-registry-pat", SecretHash: patVerifier[:], Subject: owner.Email,
		ExpiresAt: date.Now(p.clock.Context()).AddDate(1, 0, 0).Unix(), ScopeCeiling: "",
		UserID: &owner.ID, Name: "automation", Mode: "inherit",
	}
	if err := model.Create(p.clock.Context(), &pat); err != nil {
		t.Fatal(err)
	}
	bearer := "registry-bearer-issued-before-recovery"
	bearerVerifier := sha256.Sum256([]byte(bearer))
	issued := models.RegistryAccessToken{
		ID: bearerVerifier[:], Subject: owner.Email, Service: registry.TokenService,
		ParentID: pat.ID, ParentGeneration: 0,
		ExpiresAt:    date.Now(p.clock.Context()).AddDate(0, 0, 5).Unix(),
		ScopeCeiling: "",
	}
	if err := model.Create(p.clock.Context(), &issued); err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(http.MethodGet, p.origin+"/v2/", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+bearer)
	response, err := p.http.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("pre-recovery registry bearer was not accepted: %d", response.StatusCode)
	}

	p.clock.ActingAs(&admin).
		Post(fmt.Sprintf("/users/%d/recovery-invitations", owner.ID), url.Values{}).
		AssertRedirect("/users")

	request, _ = http.NewRequest(http.MethodGet, p.origin+"/v2/", nil)
	request.Header.Set("Authorization", "Bearer "+bearer)
	response, err = p.http.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("registry accepted a bearer derived before recovery: %d", response.StatusCode)
	}
	staleConfirmation := p.clock.ActingAs(&owner).WithSession(map[string]any{
		"opaque_confirmed_user":       owner.ID,
		"opaque_confirmed_at":         date.Now(p.clock.Context()).Unix(),
		"opaque_confirmed_generation": owner.AuthGeneration,
	})
	staleConfirmation.PostJSON("/personal-access-tokens", map[string]any{"name": "late-automation", "mode": "inherit"}).
		AssertForbidden()
	recoveredOwner, err := model.Find[models.User](p.clock.Context(), owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	p.clock.ActingAs(&recoveredOwner).WithSession(map[string]any{
		"opaque_confirmed_user":       recoveredOwner.ID,
		"opaque_confirmed_at":         date.Now(p.clock.Context()).Unix(),
		"opaque_confirmed_generation": recoveredOwner.AuthGeneration,
	}).Post("/personal-access-tokens/"+pat.ID+"/resume", url.Values{}).
		AssertRedirect("/personal-access-tokens")
	stored, err := model.Find[models.RegistryPersonalAccessToken](p.clock.Context(), pat.ID)
	if err != nil || stored.PausedAt != nil || stored.Generation != 1 || string(stored.SecretHash) != string(patVerifier[:]) {
		t.Fatalf("freshly authorized resume did not retain the PAT secret or its recovery generation: %+v, %v", stored, err)
	}
	request, _ = http.NewRequest(http.MethodGet, p.origin+"/v2/", nil)
	request.Header.Set("Authorization", "Bearer "+bearer)
	response, err = p.http.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("resuming the retained PAT revived a pre-recovery registry bearer: %d", response.StatusCode)
	}
}
