package services

import (
	"context"
	"strings"
	"testing"
)

func TestStartRejectsMissingOrMalformedOpaqueKeyWithoutEcho(t *testing.T) {
	for _, key := range []string{"", "invalid-opaque-key-material"} {
		services := Services{OpaqueServerKey: key}
		_, err := services.Start(context.Background())
		if err == nil {
			t.Fatalf("Start accepted key %q", key)
		}
		if !strings.Contains(err.Error(), "AUTH_OPAQUE_SERVER_SETUP") {
			t.Fatalf("error did not identify configuration: %v", err)
		}
		if strings.Contains(err.Error(), key) && key != "" {
			t.Fatalf("error exposed key: %v", err)
		}
	}
}
