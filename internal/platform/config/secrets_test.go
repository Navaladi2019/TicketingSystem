package config_test

import (
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
)

func TestLoadSecrets(t *testing.T) {
	t.Parallel()
	env := map[string]string{}
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	if cfg, err := config.Load(lookup); err != nil || cfg.Secrets != (config.Secrets{}) {
		t.Fatalf("unset: %+v, %v; want none", cfg.Secrets, err)
	}
	env["NAVA_SECRETS_INBOUND_PUBLIC_FILE"] = "/in.pem"
	env["NAVA_SECRETS_OUTBOUND_PUBLIC_FILE"] = "/out.pem"
	env["NAVA_INBOUND_FINGERPRINT_PEPPER_FILE"] = "/pepper"
	want := config.Secrets{InboundPublicFile: "/in.pem", OutboundPublicFile: "/out.pem", FingerprintPepperFile: "/pepper"}
	if cfg, err := config.Load(lookup); err != nil || cfg.Secrets != want {
		t.Fatalf("set: %+v, %v; want %+v", cfg.Secrets, err, want)
	}
}
