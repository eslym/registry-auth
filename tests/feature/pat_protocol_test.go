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
	runPATProtocol(t, p.origin, invitationToken(t, string(output)), false, func() {
		p.stop()
		p.start()
		p.waitHealthy()
	})
}

func TestPATOPAQUEConfirmationAfterUnattendedWebSession(t *testing.T) {
	p := newHTTPSApplication(t)
	output := p.clock.Command("admin:bootstrap --email=admin@example.test").AssertSuccessful().Stdout
	runPATProtocol(t, p.origin, invitationToken(t, output), true, func() {
		p.clock.Travel(5 * time.Minute)
	})
}

func TestPATBrowserManagementAfterUnattendedWebSession(t *testing.T) {
	p := newHTTPSApplication(t)
	output := p.clock.Command("admin:bootstrap --email=admin@example.test").AssertSuccessful().Stdout
	runPATScript(t, "pats-ui.ts", p.origin, invitationToken(t, output), false, func() {
		p.clock.Travel(5 * time.Minute)
	})
}

func runPATProtocol(t *testing.T, origin, invitation string, advance bool, checkpoint func()) {
	t.Helper()
	runPATScript(t, "pats-protocol.ts", origin, invitation, advance, checkpoint)
}

func runPATScript(t *testing.T, script, origin, invitation string, advance bool, checkpoint func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, "bun", "tests/browser/"+script)
	command.Dir = "../.."
	command.Env = append(os.Environ(), "TEST_ORIGIN="+origin, "TEST_INVITATION="+invitation)
	if advance {
		command.Env = append(command.Env, "TEST_ADVANCE_CLOCK=true")
	}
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
		if scanner.Text() == "PAT_READY" {
			checkpoint()
			checked = true
			if _, err := io.WriteString(stdin, "continue\n"); err != nil {
				t.Fatal(err)
			}
		} else {
			output.WriteString(scanner.Text() + "\n")
		}
	}
	if err := command.Wait(); err != nil || scanner.Err() != nil || !checked {
		t.Fatalf("PAT script %s: process=%v scan=%v checkpoint=%t\n%s%s", script, err, scanner.Err(), checked, output.String(), stderr.String())
	}
	t.Log(output.String())
}
