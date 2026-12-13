package feature_test

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/vite"

	"github.com/eslym/registry-auth/database/factories"
	"github.com/eslym/registry-auth/tests"
)

func TestRejectedPasswordChangeAuditsTheAccount(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	client.ActingAs(&user).PostJSON("/profile/password/finish", map[string]string{
		"tx": "invalid", "value": "invalid", "registration_record": "invalid",
	}).AssertUnprocessable().AssertInvalid("current_password")
	client.AssertDatabaseHas("security_audit_events", db.Values{
		"actor": "browser", "target": "", "target_type": "user", "target_id": user.ID,
		"event": "password.changed", "outcome": "rejected",
	})
}

func TestBrowserAuthenticationResponsesAreNotStored(t *testing.T) {
	client := tests.New(t)
	client.Get("/enroll").AssertHeader("Cache-Control", "no-store").AssertHeader("Referrer-Policy", "no-referrer")
	version, err := vite.From(client.Context()).ManifestHash()
	if err != nil {
		t.Fatal(err)
	}
	client.WithHeader("X-Inertia", "true").WithHeader("X-Inertia-Version", version).Get("/enroll").
		AssertHeader("Cache-Control", "no-store").
		AssertHeader("Referrer-Policy", "no-referrer")
	loginResponse := client.Post("/login/finish", url.Values{})
	if len(loginResponse.Redirects) == 0 {
		t.Fatal("expected the invalid login response to redirect back to the login form")
	}
	loginResponse.Redirects[0].
		AssertHeader("Cache-Control", "no-store").
		AssertHeader("Referrer-Policy", "no-referrer")
	client.PostJSON("/login/begin", map[string]string{"email": "admin@example.test", "value": "invalid"}).
		AssertHeader("Cache-Control", "no-store").
		AssertHeader("Referrer-Policy", "no-referrer")
	user := client.Create(factories.User)
	client.ActingAs(&user).Get("/login").
		AssertHeader("Cache-Control", "no-store").
		AssertHeader("Referrer-Policy", "no-referrer")
}

func TestFrameworkSessionUsesConfiguredAndDefaultIdleLifetimes(t *testing.T) {
	t.Run("default", func(t *testing.T) {
		testSessionIdleLifetime(t, nil, 12*time.Hour)
	})
	t.Run("configured", func(t *testing.T) {
		testSessionIdleLifetime(t, map[string]string{"APP_WEB_SESSION_IDLE": "30m"}, 30*time.Minute)
	})
}

func testSessionIdleLifetime(t *testing.T, env map[string]string, lifetime time.Duration) {
	t.Helper()
	p := newHTTPSApplicationWithEnv(t, env)
	p.clock.FreezeSecond()
	output := p.clock.Command("admin:bootstrap --email=admin@example.test").AssertSuccessful().Stdout
	// Cross the original deadline after refreshing, then idle for a full lifetime.
	advances := map[string]time.Duration{
		"BEFORE_IDLE_DEADLINE":    lifetime - time.Second,
		"AFTER_ORIGINAL_DEADLINE": 2 * time.Second,
		"AFTER_IDLE_DEADLINE":     lifetime + time.Second,
	}
	runPATScript(t, "pats-protocol.ts", p.origin, invitationToken(t, output), "session-expiry", func(step string) {
		advance, ok := advances[step]
		if !ok {
			t.Errorf("unexpected session checkpoint %q", step)
			return
		}
		p.clock.Travel(advance)
		delete(advances, step)
	})
	if len(advances) != 0 {
		t.Fatal("session expiry checkpoints incomplete")
	}
}

func TestEnrollmentInvitationsHonorConfiguredLifetimeAndDefault(t *testing.T) {
	t.Run("configured lifetime expires", func(t *testing.T) {
		testInvitationLifetime(t, "1h", time.Hour+time.Second, 422)
	})
	t.Run("default lifetime remains valid", func(t *testing.T) {
		testInvitationLifetime(t, "", 23*time.Hour, 200)
	})
	t.Run("default lifetime expires", func(t *testing.T) {
		testInvitationLifetime(t, "", 24*time.Hour+time.Second, 422)
	})
}

func testInvitationLifetime(t *testing.T, lifetime string, advance time.Duration, wantStatus int) {
	t.Helper()
	extraEnv := map[string]string{"APP_WEB_SESSION_IDLE": "48h"}
	if lifetime != "" {
		extraEnv["AUTH_ENROLLMENT_LIFETIME"] = lifetime
	}
	p := newHTTPSApplicationWithEnv(t, extraEnv)
	invitationOutput := p.clock.Command("admin:bootstrap --email=admin@example.test").AssertSuccessful().Stdout
	invitation := regexp.MustCompile(`https://[^/]+/enroll#([A-Za-z0-9_-]{43})`).FindStringSubmatch(invitationOutput)
	if len(invitation) != 2 {
		t.Fatalf("bootstrap did not issue an enrollment invitation: %q", invitationOutput)
	}

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, "bun", "tests/browser/enrollment-expiry.ts")
	command.Dir = "../.."
	command.Env = append(os.Environ(),
		"TEST_ORIGIN="+p.origin,
		"TEST_INVITATION="+invitation[1],
		"TEST_EXPECTED_STATUS="+strconv.Itoa(wantStatus),
	)
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(stdout)
	if !scanner.Scan() || scanner.Text() != "PREPARED" {
		_ = command.Process.Kill()
		t.Fatalf("prepare OPAQUE enrollment: %v\n%s", scanner.Err(), stderr.String())
	}
	p.clock.Travel(advance)
	if _, err := io.WriteString(stdin, "continue\n"); err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	for scanner.Scan() {
		output.WriteString(scanner.Text() + "\n")
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if err := command.Wait(); err != nil {
		t.Fatalf("enrollment lifetime browser check: %v\n%s%s", err, output.String(), stderr.String())
	}
	t.Log(output.String())
}

func TestConcurrentEnrollmentReplayAllowsOnlyOneCompletion(t *testing.T) {
	p := newRegistryProcess(t)
	command := exec.CommandContext(t.Context(), p.binary, "laravel", "admin:bootstrap", "--email=admin@example.test")
	command.Env = p.env
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("bootstrap: %v\n%s", err, output)
	}
	invitation := strings.TrimSpace(string(output))
	p.start()
	p.waitHealthy()

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	race := exec.CommandContext(ctx, "bun", "tests/browser/enrollment-race.ts")
	race.Dir = "../.."
	race.Env = append(os.Environ(), "TEST_ORIGIN="+p.origin, "TEST_INVITATION="+invitationToken(t, invitation))
	if output, err := race.CombinedOutput(); err != nil {
		t.Fatalf("concurrent enrollment replay: %v\n%s", err, output)
	} else {
		t.Log(string(output))
	}
}

func invitationToken(t *testing.T, output string) string {
	t.Helper()
	match := regexp.MustCompile(`https://[^/]+/enroll#([A-Za-z0-9_-]{43})`).FindStringSubmatch(output)
	if len(match) != 2 {
		t.Fatalf("bootstrap did not issue an enrollment invitation: %q", output)
	}
	return match[1]
}

func TestOPAQUECrossLanguageEnrollmentAndLogin(t *testing.T) {
	p := newRegistryProcess(t)
	command := exec.CommandContext(t.Context(), p.binary, "laravel", "admin:bootstrap", "--email=admin@example.test")
	command.Env = p.env
	output, err := command.Output()
	if err != nil {
		t.Fatal(err)
	}
	invitation := strings.TrimSpace(string(output))
	p.env = append(p.env, "APP_WEB_SESSION_IDLE=30m")
	p.start()
	p.waitHealthy()
	runBrowserAcrossReload(t, p, invitation)
	p.stop()
	for _, secret := range []string{invitation, "correct horse registry staple", "ordinary user password"} {
		if strings.Contains(p.logs(), secret) {
			t.Fatalf("operational logs exposed an enrollment invitation or password")
		}
	}
	fixtureConn := openRegistryFixture(t, p.root+"/app.sqlite")
	fixtureUpdate(t, fixtureConn, "users", "", nil, db.Values{"disabled": false})
	p.start()
	p.waitHealthy()
	test := exec.CommandContext(t.Context(), "bun", "tests/browser/protocol.ts")
	test.Dir = "../.."
	test.Env = append(os.Environ(), "TEST_ORIGIN="+p.origin, "TEST_INVITATION="+invitation)
	if output, err := test.CombinedOutput(); err != nil {
		t.Fatalf("cross-language suite: %v\n%s", err, output)
	} else {
		t.Log(string(output))
	}
}

func runBrowserAcrossReload(t *testing.T, p *registryProcess, invitation string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, "bun", "tests/browser/ui.ts")
	command.Dir = "../.."
	command.Env = append(os.Environ(), "TEST_ORIGIN="+p.origin, "TEST_INVITATION="+invitation)
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}

	var output strings.Builder
	scanner := bufio.NewScanner(stdout)
	restarted := false
	for scanner.Scan() {
		line := scanner.Text()
		switch line {
		case "SESSION_READY":
			p.stop()
			p.start()
			p.waitHealthy()
			restarted = true
		case "DELETE_USER_READY":
		case "DISABLED_READY":
			fixtureConn := openRegistryFixture(t, p.root+"/app.sqlite")
			fixtureUpdate(t, fixtureConn, "users", "", nil, db.Values{"disabled": true})
		default:
			output.WriteString(line + "\n")
			continue
		}
		if line == "SESSION_READY" || line == "DELETE_USER_READY" || line == "DISABLED_READY" {
			_, _ = io.WriteString(stdin, "continue\n")
		}
	}
	scanErr := scanner.Err()
	waitErr := command.Wait()
	if scanErr != nil || waitErr != nil || !restarted {
		t.Fatalf("Chromium browser suite: scan=%v process=%v restarted=%t\n%s%s", scanErr, waitErr, restarted, output.String(), stderr.String())
	}
	t.Log(output.String())
}

func TestBootstrapAdministratorInvitationIsLocalAndOneTime(t *testing.T) {
	p := newRegistryProcess(t)
	command := exec.CommandContext(t.Context(), p.binary, "laravel", "admin:bootstrap", "--email=admin@example.test", "--name=Registry Admin")
	command.Env = p.env
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("bootstrap: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), p.origin+"/enroll#") {
		t.Fatalf("expected fragment invitation on configured HTTPS origin: %s", output)
	}
	command = exec.CommandContext(t.Context(), p.binary, "laravel", "admin:bootstrap", "--email=other@example.test")
	command.Env = p.env
	if output, err = command.CombinedOutput(); err == nil || strings.Contains(string(output), "/enroll#") {
		t.Fatalf("bootstrap must refuse a second administrator: %v\n%s", err, output)
	}
}

func TestLocalAdministratorRecoveryAcrossProcessAndBrowserRestart(t *testing.T) {
	p := newRegistryProcess(t)
	bootstrap := exec.CommandContext(t.Context(), p.binary, "laravel", "admin:bootstrap", "--email=admin@example.test")
	bootstrap.Env = p.env
	output, err := bootstrap.Output()
	if err != nil {
		t.Fatalf("bootstrap administrator: %v", err)
	}
	initialInvitation := strings.TrimSpace(string(output))
	p.start()
	p.waitHealthy()

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	browser := exec.CommandContext(ctx, "bun", "tests/browser/local-recovery.ts")
	browser.Dir = "../.."
	browser.Env = append(os.Environ(), "TEST_ORIGIN="+p.origin, "TEST_INVITATION="+initialInvitation)
	stdin, err := browser.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := browser.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	browser.Stderr = &stderr
	if err := browser.Start(); err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(stdout)
	if !scanner.Scan() || scanner.Text() != "OLD_SESSION_READY" {
		_ = browser.Process.Kill()
		t.Fatalf("initial administrator enrollment and login: %v\n%s", scanner.Err(), stderr.String())
	}

	recoverCommand := exec.CommandContext(ctx, p.binary, "laravel", "admin:recover", "--email=admin@example.test")
	recoverCommand.Env = p.env
	recoveryOutput, err := recoverCommand.CombinedOutput()
	if err != nil {
		_ = browser.Process.Kill()
		t.Fatalf("local break-glass recovery command: %v\n%s", err, recoveryOutput)
	}
	recoveryURL := p.origin + "/enroll#" + invitationToken(t, string(recoveryOutput))
	p.stop()
	p.start()
	p.waitHealthy()
	if _, err := io.WriteString(stdin, recoveryURL+"\n"); err != nil {
		t.Fatal(err)
	}
	var browserOutput strings.Builder
	for scanner.Scan() {
		browserOutput.WriteString(scanner.Text() + "\n")
	}
	if scanErr, waitErr := scanner.Err(), browser.Wait(); scanErr != nil || waitErr != nil {
		t.Fatalf("browser recovery flow: scan=%v process=%v\n%s%s", scanErr, waitErr, browserOutput.String(), stderr.String())
	}
	for _, secret := range []string{initialInvitation, recoveryURL, "first administrator password", "recovered administrator password"} {
		if strings.Contains(p.logs(), secret) {
			t.Fatal("process logs exposed a recovery invitation or password")
		}
	}
	t.Log(browserOutput.String())
}

func TestConcurrentAdministratorBootstrapCreatesOnlyOneAdministrator(t *testing.T) {
	p := newRegistryProcess(t)
	type result struct {
		output []byte
		err    error
	}
	results := make(chan result, 2)
	for _, email := range []string{"first@example.test", "second@example.test"} {
		go func(email string) {
			command := exec.CommandContext(t.Context(), p.binary, "laravel", "admin:bootstrap", "--email="+email)
			command.Env = p.env
			output, err := command.CombinedOutput()
			results <- result{output: output, err: err}
		}(email)
	}

	succeeded := 0
	for range 2 {
		result := <-results
		if result.err == nil {
			succeeded++
		} else if strings.Contains(string(result.output), "/enroll#") {
			t.Fatalf("failed bootstrap exposed an invitation: %s", result.output)
		}
	}
	if succeeded != 1 {
		t.Fatalf("expected exactly one successful bootstrap, got %d", succeeded)
	}

	conn := openRegistryFixture(t, p.root+"/app.sqlite")
	count, err := db.Table("users").WhereEq("administrator", true).Count(conn.Context(t.Context()))
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("got %d administrators after concurrent bootstrap, want 1", count)
	}
}
