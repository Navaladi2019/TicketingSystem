package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// D-13-21: a wrong AI configuration stops the start, with an error that names
// the setting and the entry and shows no address.
func TestRunRefusesAWrongAIConfig(t *testing.T) {
	const wrong = "installation_models:\n  - {name: a, address: 'ftp://do-not-show', model: m}\n"
	for name, c := range map[string]struct{ path, want string }{
		"missing":     {filepath.Join(t.TempDir(), "missing"), "NAVA_AI_CONFIG_FILE"},
		"wrong entry": {writeFile(t, wrong), "installation_models[0].address"},
	} {
		public, admin := freeAddrs(t)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second) // a run that starts ends here, with no error
		var log syncBuffer
		err := runWith(map[string]string{"NAVA_HTTP_ADDR": public, "NAVA_ADMIN_ADDR": admin, "NAVA_AI_CONFIG_FILE": c.path})(ctx, &log)
		cancel()
		if err == nil || !strings.Contains(err.Error(), "NAVA_AI_CONFIG_FILE") || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: run = %v, want an error naming the setting and %s", name, err, c.want)
			continue
		}
		if strings.Contains(err.Error()+log.String(), "do-not-show") {
			t.Errorf("%s: the error shows the address: %v", name, err)
		}
		assertClosed(t, "public", public)
	}
}
