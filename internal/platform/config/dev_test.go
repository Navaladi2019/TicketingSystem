package config_test

import (
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
)

// NAVA_ENV=dev is the one switch that admits http://localhost origins for an
// embedding client (TICK-815); anything else, or nothing, is production.
func TestLoadDevOnlyForExactlyDev(t *testing.T) {
	for value, want := range map[string]bool{"dev": true, "": false, "prod": false, "Dev": false, "development": false, "dev ": false} {
		cfg, err := config.Load(env(map[string]string{"NAVA_ENV": value}))
		if err != nil {
			t.Fatalf("NAVA_ENV=%q: %v", value, err)
		}
		if cfg.Dev != want {
			t.Errorf("NAVA_ENV=%q: Dev = %v, want %v", value, cfg.Dev, want)
		}
	}
	cfg, err := config.Load(env(nil))
	if err != nil || cfg.Dev {
		t.Errorf("NAVA_ENV unset: Dev = %v, err = %v, want false", cfg.Dev, err)
	}
}
