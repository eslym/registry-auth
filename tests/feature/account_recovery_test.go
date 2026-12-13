package feature_test

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"github.com/eslym/registry-auth/app/models"
	"github.com/eslym/registry-auth/app/registry"
	"github.com/eslym/registry-auth/database/factories"
	"github.com/eslym/registry-auth/tests"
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

	response := client.ActingAs(&admin).Post(fmt.Sprintf("/admin/users/%d/recovery-invitations", owner.ID), url.Values{})
	response.AssertRedirect("/admin/users")

	paused, err := model.Find[models.RegistryPersonalAccessToken](client.Context(), pat.ID)
	if err != nil || paused.PausedAt == nil || paused.Generation != 1 || string(paused.SecretHash) != string(secret[:]) {
		t.Fatalf("recovery did not durably pause the retained PAT and invalidate its generation: %+v, %v", paused, err)
	}
	recovered, err := model.Find[models.User](client.Context(), ownerID)
	if err != nil || recovered.OpaqueRecord != nil {
		t.Fatalf("recovery did not remove the old OPAQUE credential: %+v, %v", recovered, err)
	}
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor_type": "user", "actor_id": admin.ID, "target_type": "user", "target_id": owner.ID,
		"event": "account.recovery.invitation_issued", "outcome": "success",
	})
	audits, err := model.Query[models.SecurityAuditEvent]().Get(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, audit := range audits {
		if strings.Contains(audit.ActorLiteral, "https://") || strings.Contains(audit.TargetLiteral, "#") {
			t.Fatal("recovery invitation leaked into the security audit")
		}
	}
	for _, audit := range audits {
		if strings.Contains(audit.ActorLiteral, "retained-pat-secret") || strings.Contains(audit.TargetLiteral, "retained-pat-secret") {
			t.Fatal("recovery audit exposed a PAT secret")
		}
	}
}

func TestOnlyAdministratorsCanIssueRecoveryInvitations(t *testing.T) {
	client := tests.New(t)
	actor := client.Create(factories.User)
	owner := client.Create(factories.User, func(user *models.User) { user.OpaqueRecord = new("existing-record") })

	client.ActingAs(&actor).
		Post(fmt.Sprintf("/admin/users/%d/recovery-invitations", owner.ID), url.Values{}).
		AssertForbidden()

	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor_type": "user", "actor_id": actor.ID, "target_type": "user", "target_id": owner.ID,
		"event": "account.recovery.invitation_issued", "outcome": "rejected_unauthorized",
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
		"actor": "local-operator", "target_type": "user", "target_id": owner.ID, "event": "account.recovery.local", "outcome": "success",
	})
}

func TestLocalAdministratorRecoveryRestoresDisabledOrUnenrolledAdministrator(t *testing.T) {
	for _, state := range []struct {
		name     string
		disabled bool
		record   *string
	}{
		{name: "disabled", disabled: true, record: new("old-record")},
		{name: "missing credential", record: nil},
	} {
		t.Run(state.name, func(t *testing.T) {
			client := tests.New(t)
			owner := client.Create(factories.User, func(user *models.User) {
				user.Administrator = true
				user.Disabled = state.disabled
				user.OpaqueRecord = state.record
			})

			client.Command("admin:recover --email=" + owner.Email).
				AssertSuccessful().
				AssertOutputContains("/enroll#")

			recovered, err := model.Find[models.User](client.Context(), owner.ID)
			if err != nil || recovered.Disabled || recovered.OpaqueRecord != nil || recovered.AuthGeneration != owner.AuthGeneration+1 {
				t.Fatalf("local recovery did not leave the administrator enabled for fresh enrollment: %+v, %v", recovered, err)
			}
			client.AssertDatabaseHas("security_audit_events", db.Values{
				"actor": "local-operator", "target_type": "user", "target_id": owner.ID, "event": "account.recovery.local", "outcome": "success",
			})
		})
	}
}

func TestLocalRecoveryInvitationExpiresAtEnrollmentProtocolBoundary(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User, func(user *models.User) {
		user.Administrator = true
		user.OpaqueRecord = new("old-record")
	})
	output := client.Command("admin:recover --email=" + owner.Email).AssertSuccessful().Stdout
	invitation := invitationFromCommand(t, output)

	request := map[string]string{"invitation": invitation, "value": registrationRequest}
	client.PostJSON("/enroll/begin", request).AssertOK()
	client.Travel(25 * time.Hour)
	client.PostJSON("/enroll/begin", request).AssertUnprocessable().AssertInvalid("invitation")

	recovered, err := model.Find[models.User](client.Context(), owner.ID)
	if err != nil || recovered.OpaqueRecord != nil {
		t.Fatalf("expired recovery invitation restored or changed credentials: %+v, %v", recovered, err)
	}
}

func TestLocalRecoveryCanReissueAfterInterruptedEnrollment(t *testing.T) {
	client := tests.New(t)
	owner := client.Create(factories.User, func(user *models.User) {
		user.Administrator = true
		user.OpaqueRecord = new("old-record")
	})
	first := invitationFromCommand(t, client.Command("admin:recover --email="+owner.Email).AssertSuccessful().Stdout)
	request := map[string]string{"invitation": first, "value": registrationRequest}
	client.PostJSON("/enroll/begin", request).AssertOK()
	second := invitationFromCommand(t, client.Command("admin:recover --email="+owner.Email).AssertSuccessful().Stdout)
	if first == second {
		t.Fatal("recovery reissue reused the previous invitation")
	}

	client.PostJSON("/enroll/begin", request).AssertUnprocessable().AssertInvalid("invitation")
	client.PostJSON("/enroll/begin", map[string]string{"invitation": second, "value": registrationRequest}).AssertOK()

	current, err := model.Find[models.User](client.Context(), owner.ID)
	if err != nil || current.OpaqueRecord != nil || current.AuthGeneration != owner.AuthGeneration+2 {
		t.Fatalf("reissuing an interrupted recovery did not invalidate prior credentials: %+v, %v", current, err)
	}
}

func invitationFromCommand(t *testing.T, output string) string {
	t.Helper()
	start := strings.LastIndex(output, "/enroll#")
	if start < 0 {
		t.Fatalf("recovery command did not issue an enrollment invitation: %q", output)
	}
	return strings.TrimSpace(output[start+len("/enroll#"):])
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
		Post(fmt.Sprintf("/admin/users/%d/recovery-invitations", owner.ID), url.Values{}).
		AssertRedirect("/admin/users")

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
	staleConfirmation.PostJSON("/profile/tokens", map[string]any{"name": "late-automation", "mode": "inherit"}).
		AssertForbidden()
	recoveredOwner, err := model.Find[models.User](p.clock.Context(), owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	p.clock.ActingAs(&recoveredOwner).WithSession(map[string]any{
		"opaque_confirmed_user":       recoveredOwner.ID,
		"opaque_confirmed_at":         date.Now(p.clock.Context()).Unix(),
		"opaque_confirmed_generation": recoveredOwner.AuthGeneration,
	}).Post("/profile/tokens/"+pat.ID+"/resume", url.Values{}).
		AssertRedirect("/profile/tokens")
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
