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

func TestPATOPAQUEConfirmationAndDurabilityAcrossRestart(t *testing.T) {
	p := newRegistryProcess(t)
	command := exec.CommandContext(t.Context(), p.binary, "laravel", "admin:bootstrap", "--email=admin@example.test")
	command.Env = p.env
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("bootstrap: %v\n%s", err, output)
	}
	p.start()
	p.waitHealthy()
	runPATScript(t, "pats-protocol.ts", p.origin, invitationToken(t, string(output)), "restart", func(string) {
		p.stop()
		p.start()
		p.waitHealthy()
	})
}

func TestPATOPAQUEConfirmationAfterUnattendedWebSession(t *testing.T) {
	p := newHTTPSApplication(t)
	output := p.clock.Command("admin:bootstrap --email=admin@example.test").AssertSuccessful().Stdout
	runPATScript(t, "pats-protocol.ts", p.origin, invitationToken(t, output), "unattended", func(string) {
		p.clock.Travel(5 * time.Minute)
	})
}

func TestPATBrowserManagementAfterUnattendedWebSession(t *testing.T) {
	p := newHTTPSApplication(t)
	output := p.clock.Command("admin:bootstrap --email=admin@example.test").AssertSuccessful().Stdout
	runPATScript(t, "pats-ui.ts", p.origin, invitationToken(t, output), "ui", func(string) {
		p.clock.Travel(5 * time.Minute)
	})
}

func runPATScript(t *testing.T, script, origin, invitation, scenario string, checkpoint func(string)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, "bun", "tests/browser/"+script)
	command.Dir = "../.."
	command.Env = append(os.Environ(), "TEST_ORIGIN="+origin, "TEST_INVITATION="+invitation, "TEST_SCENARIO="+scenario)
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
	checked := false
	var output strings.Builder
	for scanner.Scan() {
		switch scanner.Text() {
		case "PAT_READY", "PAT_PAUSED", "PASSWORD_CHANGED", "BEFORE_IDLE_DEADLINE", "AFTER_ORIGINAL_DEADLINE", "AFTER_IDLE_DEADLINE":
			checkpoint(scanner.Text())
			checked = true
			if _, err := io.WriteString(stdin, "continue\n"); err != nil {
				t.Fatal(err)
			}
		default:
			output.WriteString(scanner.Text() + "\n")
		}
	}
	if err := command.Wait(); err != nil || scanner.Err() != nil || !checked {
		t.Fatalf("PAT script %s: process=%v scan=%v checkpoint=%t\n%s%s", script, err, scanner.Err(), checked, output.String(), stderr.String())
	}
	t.Log(output.String())
}
