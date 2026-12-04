package config_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
)

func TestFirstPartyClients(t *testing.T) {
	t.Parallel()
	cfg, err := config.Load(env(nil))
	if err != nil || len(cfg.FirstPartyClients) != 0 {
		t.Fatalf("unset = %v, %v", cfg.FirstPartyClients, err)
	}
	cfg, err = config.Load(env(map[string]string{"NAVA_FIRST_PARTY_CLIENTS": " nava-web, nava-api "}))
	if err != nil || !reflect.DeepEqual(cfg.FirstPartyClients, []string{"nava-web", "nava-api"}) {
		t.Fatalf("list = %v, %v", cfg.FirstPartyClients, err)
	}
	for _, bad := range []string{"a,,b", "a,a", "a,", strings.Repeat("x", 256)} {
		_, err := config.Load(env(map[string]string{"NAVA_FIRST_PARTY_CLIENTS": bad}))
		if err == nil || !strings.Contains(err.Error(), "NAVA_FIRST_PARTY_CLIENTS") {
			t.Errorf("%q: err = %v", bad, err)
		}
	}
}
