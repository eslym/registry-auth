package feature_test

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestOPAQUECrossLanguageEnrollmentAndLogin(t *testing.T) {
	p := newRegistryProcess(t)
	command := exec.CommandContext(t.Context(), p.binary, "laravel", "admin:bootstrap", "--email=admin@example.test")
	command.Env = p.env
	output, err := command.Output()
	if err != nil {
		t.Fatal(err)
	}
	invitation := strings.TrimSpace(string(output))
	p.env = append(p.env, "APP_WEB_SESSION_IDLE=30m", "APP_WEB_SESSION_ABSOLUTE=2h")
	p.start()
	p.waitHealthy()
	runBrowserAcrossReload(t, p, invitation)
	db := openRegistryFixture(t, p.root+"/app.sqlite")
	fixtureExec(t, db, "UPDATE users SET disabled = 0")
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
		case "IDLE_READY":
			db := openRegistryFixture(t, p.root+"/app.sqlite")
			fixtureExec(t, db, "UPDATE web_sessions SET last_seen_at = ?", time.Now().Add(-time.Hour).Unix())
		case "ABSOLUTE_READY":
			db := openRegistryFixture(t, p.root+"/app.sqlite")
			fixtureExec(t, db, "UPDATE web_sessions SET created_at = ?", time.Now().Add(-3*time.Hour).Unix())
		case "DISABLED_READY":
			db := openRegistryFixture(t, p.root+"/app.sqlite")
			fixtureExec(t, db, "UPDATE users SET disabled = 1")
		default:
			output.WriteString(line + "\n")
			continue
		}
		if line == "SESSION_READY" || line == "IDLE_READY" || line == "ABSOLUTE_READY" || line == "DISABLED_READY" {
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
