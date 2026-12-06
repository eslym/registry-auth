package opaqueauth

import (
	"strings"
	"testing"
)

func TestServerSetupCreatesUsableOpaqueServer(t *testing.T) {
	setup, err := CreateSetup()
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(setup)
	if err != nil {
		t.Fatal(err)
	}
	if server.GetPublicKey() == "" {
		t.Fatal("expected a server public key")
	}
}

func TestMalformedSetupErrorDoesNotExposeValue(t *testing.T) {
	setup := "not-a-valid-secret-setup"
	_, err := NewServer(setup)
	if err == nil {
		t.Fatal("expected malformed setup to be rejected")
	}
	if strings.Contains(err.Error(), setup) {
		t.Fatalf("error exposed setup value: %v", err)
	}
}

func TestSerenityGeneratedSetupUsesDifferentSerialization(t *testing.T) {
	const setup = "W4359qJ4MpDFXAJtQBDBiGzoc7hg5SLB1g_n3SJoXGluvixtAqZqYW9ApwohBY1-B0p05xdNLJnldQBaELwCJb5tYE7igzyW03XBSqh5QhE346l8p3BG_DrnPL_fnK4Dbu7NsVlV_t_iGEFW8_4rcOgLsfuZiz6EarVPTbfFWGY"
	if _, err := NewServer(setup); err == nil {
		t.Fatal("expected pinned Serenity setup encoding not to decode as Go key material")
	}
}
