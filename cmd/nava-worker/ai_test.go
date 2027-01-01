package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// D-13-21: nava-worker reads the same AI configuration as nava-core, and a
// wrong one stops it before it connects to anything.
func TestRunRefusesAWrongAIConfig(t *testing.T) {
	wrong := filepath.Join(t.TempDir(), "ai.yaml")
	if err := os.WriteFile(wrong, []byte("installation_models:\n  - {name: a, address: 'ftp://do-not-show', model: m}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ path, want string }{
		"missing":     {filepath.Join(t.TempDir(), "missing"), "NAVA_AI_CONFIG_FILE"},
		"wrong entry": {wrong, "installation_models[0].address"},
	} {
		err := run(t.Context(), lookup(map[string]string{
			"NAVA_TEMPORAL_ADDRESS":       "127.0.0.1:1",
			"NAVA_DATABASE_URL":           "postgres://nava_worker@127.0.0.1:1/nava",
			"NAVA_AI_CONFIG_FILE":         c.path,
			"NAVA_TEMPORAL_TLS_CERT_FILE": "x", "NAVA_TEMPORAL_TLS_KEY_FILE": "x", "NAVA_TEMPORAL_TLS_CA_FILE": "x", "NAVA_TEMPORAL_TLS_SERVER_NAME": "x",
		}), &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), "NAVA_AI_CONFIG_FILE") || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "do-not-show") {
			t.Errorf("%s: run = %v, want an error naming the setting and %s", name, err, c.want)
		}
	}
}
