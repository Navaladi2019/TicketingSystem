package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.temporal.io/server/common/config"
	"go.temporal.io/server/common/log"

	"github.com/Navaladi2019/TicketingSystem/temporal-server/internal/devcerts"
)

const (
	shippedConfigDir = "../../config"
	composeConfigDir = "../../../deploy/compose/temporal/config"
)

// setProductionEnv sets every variable production.yaml reads.
func setProductionEnv(t *testing.T, dbAddr string) {
	t.Helper()
	certDir := t.TempDir()
	if err := devcerts.Write(certDir, time.Hour); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{
		"NAVA_TEMPORAL_CERT_DIR":                filepath.ToSlash(certDir),
		"NAVA_TEMPORAL_FRONTEND_BIND_IP":        "127.0.0.1",
		"NAVA_TEMPORAL_METRICS_ADDR":            freeAddr(t),
		"TEMPORAL_DB_PASSWORD":                  "test-only",
		"NAVA_TEMPORAL_DB_ADDR":                 dbAddr,
		"NAVA_TEMPORAL_DB_MAX_CONNS":            "20",
		"NAVA_TEMPORAL_VISIBILITY_DB_MAX_CONNS": "10",
	} {
		t.Setenv(k, v)
	}
}

func mustLoad(t *testing.T, env, dir string) *config.Config {
	t.Helper()
	cfg, err := config.LoadConfig(env, dir, "")
	if err != nil {
		t.Fatalf("load %s from %s: %v", env, dir, err)
	}
	return cfg
}

// wantRefusal fails unless err starts with "refusing to start:" and names
// every want.
func wantRefusal(t *testing.T, err error, want ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("started, want a refusal naming %q", want)
	}
	if !strings.HasPrefix(err.Error(), "refusing to start: ") {
		t.Errorf("error %q does not start with \"refusing to start: \"", err)
	}
	for _, w := range want {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("error %q does not name %q", err, w)
		}
	}
}

// The boundary of ADR-020 D4: below 512 is refused in every environment but
// exactly development and compose.
func TestTooFewShardsAreRefused(t *testing.T) {
	setProductionEnv(t, "db.invalid:5432")
	for _, tc := range []struct {
		env    string
		shards int32
		refuse string // the configured number the message names; "" starts
	}{
		{"production", 4, "4"},
		{"production", 511, "511"},
		{"production", 512, ""},
		{"production", 2048, ""},
		{"development", 1, ""},
		{"compose", 4, ""},
		{"Compose", 4, "4"},
		{"staging", 4, "4"},
	} {
		t.Run(tc.env, func(t *testing.T) {
			cfg := mustLoad(t, "production", shippedConfigDir)
			cfg.Persistence.NumHistoryShards = tc.shards
			err := checkPersistence(tc.env, cfg)
			if tc.refuse == "" {
				if err != nil {
					t.Fatalf("%d shards refused: %v", tc.shards, err)
				}
				return
			}
			wantRefusal(t, err, "numHistoryShards is "+tc.refuse, "512")
		})
	}
}

// Every shipped configuration passes both checks with its own environment.
func TestShippedConfigsPassPersistenceChecks(t *testing.T) {
	setProductionEnv(t, "db.invalid:5432")
	for _, tc := range []struct {
		env, dir string
		shards   int32
	}{
		{"production", shippedConfigDir, 512},
		{"development", shippedConfigDir, 1},
		{"compose", composeConfigDir, 4},
	} {
		t.Run(tc.env, func(t *testing.T) {
			cfg := mustLoad(t, tc.env, tc.dir)
			if cfg.Persistence.NumHistoryShards != tc.shards {
				t.Errorf("numHistoryShards = %d, want %d", cfg.Persistence.NumHistoryShards, tc.shards)
			}
			if err := checkPersistence(tc.env, cfg); err != nil {
				t.Errorf("refused: %v", err)
			}
		})
	}
}

// CI-6: production.yaml has no default for either connection limit, and a
// missing one reads as 0.
func TestProductionNeedsBothConnectionLimits(t *testing.T) {
	for _, tc := range []struct{ variable, store, other string }{
		{"NAVA_TEMPORAL_DB_MAX_CONNS", "postgres-default", "postgres-visibility"},
		{"NAVA_TEMPORAL_VISIBILITY_DB_MAX_CONNS", "postgres-visibility", "postgres-default"},
	} {
		for _, value := range []string{"unset", "0", "-1"} {
			t.Run(tc.variable+" "+value, func(t *testing.T) {
				setProductionEnv(t, "db.invalid:5432")
				if value == "unset" {
					if err := os.Unsetenv(tc.variable); err != nil { // t.Setenv restores it
						t.Fatal(err)
					}
				} else {
					t.Setenv(tc.variable, value)
				}
				err := checkPersistence("production", mustLoad(t, "production", shippedConfigDir))
				wantRefusal(t, err, "maxConns", tc.store)
				if strings.Contains(err.Error(), tc.other) {
					t.Errorf("error %q names %s, whose limit is set", err, tc.other)
				}
			})
		}
	}
}

// The limits are checked in every environment, and both checks report.
func TestPersistenceChecksReportTogether(t *testing.T) {
	setProductionEnv(t, "db.invalid:5432")
	cfg := mustLoad(t, "production", shippedConfigDir)
	cfg.Persistence.NumHistoryShards = 4
	cfg.Persistence.DataStores["postgres-default"].SQL.MaxConns = 0
	cfg.Persistence.DataStores["postgres-visibility"].SQL.MaxConns = 0
	wantRefusal(t, checkPersistence("production", cfg), "numHistoryShards is 4", "512", "postgres-default", "postgres-visibility")
	wantRefusal(t, checkPersistence("compose", cfg), "postgres-default", "postgres-visibility")
}

// newServer runs the checks before it opens a database: db.invalid is never
// dialed.
func TestNewServerRefusesBeforeTheDatabase(t *testing.T) {
	setProductionEnv(t, "db.invalid:5432")
	cfg := mustLoad(t, "production", shippedConfigDir)
	cfg.Persistence.NumHistoryShards = 4
	_, err := newServer("production", cfg, log.NewNoopLogger(), shippedDC())
	wantRefusal(t, err, "numHistoryShards is 4", "512")
}

func TestProductionNeedsADatabaseAddress(t *testing.T) {
	setProductionEnv(t, "")
	if cfg, err := config.LoadConfig("production", shippedConfigDir, ""); err == nil {
		t.Fatalf("loaded with connectAddr %q, want a refusal", cfg.Persistence.DataStores["postgres-default"].SQL.ConnectAddr)
	} else if !strings.Contains(err.Error(), "ConnectAddr") {
		t.Errorf("error %q does not name ConnectAddr", err)
	}
}

// production.yaml takes the address and the limits from the environment, for
// both stores.
func TestProductionReadsItsVariables(t *testing.T) {
	setProductionEnv(t, "pg.example:6543")
	cfg := mustLoad(t, "production", shippedConfigDir)
	for store, conns := range map[string]int{"postgres-default": 20, "postgres-visibility": 10} {
		sql := cfg.Persistence.DataStores[store].SQL
		if sql.ConnectAddr != "pg.example:6543" || sql.MaxConns != conns || sql.MaxIdleConns != conns || sql.Password != "test-only" {
			t.Errorf("%s: addr %q, maxConns %d, maxIdleConns %d; want pg.example:6543, %d, %d and the password",
				store, sql.ConnectAddr, sql.MaxConns, sql.MaxIdleConns, conns, conns)
		}
	}
}

// The shipped production configuration is compose's but for the shard number,
// the address, the limits and the dynamic-config file.
func TestProductionIsComposeButForItsOwnSettings(t *testing.T) {
	setProductionEnv(t, "pg.example:6543")
	prod, compose := mustLoad(t, "production", shippedConfigDir), mustLoad(t, "compose", composeConfigDir)
	prod.Persistence.NumHistoryShards = compose.Persistence.NumHistoryShards
	prod.DynamicConfigClient.Filepath = compose.DynamicConfigClient.Filepath
	for name, ds := range compose.Persistence.DataStores {
		p := prod.Persistence.DataStores[name].SQL
		if p == nil {
			t.Fatalf("production has no SQL store %s", name)
		}
		p.ConnectAddr, p.MaxConns, p.MaxIdleConns = ds.SQL.ConnectAddr, ds.SQL.MaxConns, ds.SQL.MaxIdleConns
	}
	if !reflect.DeepEqual(prod, compose) {
		t.Errorf("production.yaml and compose.yaml differ in more than their own settings:\n%v\n%v", prod, compose)
	}
}

func TestShippedProductionPassesSecurityConfig(t *testing.T) {
	setProductionEnv(t, "db.invalid:5432")
	cfg := mustLoad(t, "production", shippedConfigDir)
	done := make(chan any)
	t.Cleanup(func() { close(done) })
	dc, err := dynamicConfigClient(cfg, shippedConfigDir, log.NewNoopLogger(), done)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkSecurityConfig(cfg, dc); err != nil {
		t.Errorf("refused: %v", err)
	}
}

// The three dynamic-config files differ in comments only.
func TestDynamicConfigFilesAreInStep(t *testing.T) {
	settings := func(file string) string {
		t.Helper()
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		for line := range strings.Lines(string(b)) {
			line = strings.TrimRight(line, "\r\n")
			if line != "" && !strings.HasPrefix(line, "#") {
				out.WriteString(line + "\n")
			}
		}
		return out.String()
	}
	want := settings(shippedConfigDir + "/dynamicconfig/development.yaml")
	if want == "" {
		t.Fatal("development.yaml sets nothing")
	}
	for _, f := range []string{shippedConfigDir + "/dynamicconfig/production.yaml", composeConfigDir + "/dynamicconfig/compose.yaml"} {
		if got := settings(f); got != want {
			t.Errorf("%s:\n%swant development.yaml's:\n%s", f, got, want)
		}
	}
}

// CI-5, the program: --env must name a configuration in the config directory.
func TestServeNeedsAKnownEnv(t *testing.T) {
	setProductionEnv(t, "db.invalid:5432")
	const list = "choose one of: development, production"
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"no --env", nil, "--env is required; " + list},
		{"empty", []string{"--env="}, "--env is required; " + list},
		{"unknown", []string{"--env", "prod"}, `unknown --env "prod"; ` + list},
		{"other case", []string{"--env", "Production"}, `unknown --env "Production"; ` + list},
		{"a path", []string{"--env", "dynamicconfig/production"}, `unknown --env "dynamicconfig/production"; ` + list},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// No certificates, so a server that gets past --env still stops.
			t.Setenv("NAVA_TEMPORAL_CERT_DIR", filepath.ToSlash(t.TempDir()))
			err := serve(append([]string{"--config", shippedConfigDir}, tc.args...))
			if err == nil || err.Error() != tc.want {
				t.Errorf("got %v, want %q", err, tc.want)
			}
		})
	}
}

// The list is the *.yaml files directly in the directory, without base.yaml
// and zone files.
func TestEnvironmentList(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"b.yaml", "a.yaml", "base.yaml", "a_zone1.yaml", "notes.txt", "c.yml"} {
		if err := os.WriteFile(filepath.Join(dir, f), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "d.yaml"), 0o700); err != nil {
		t.Fatal(err)
	}
	for env, want := range map[string]string{
		"a": "", "b": "",
		"":        "--env is required; choose one of: a, b",
		"base":    `unknown --env "base"; choose one of: a, b`,
		"a_zone1": `unknown --env "a_zone1"; choose one of: a, b`,
		"d":       `unknown --env "d"; choose one of: a, b`,
	} {
		got := ""
		if err := checkEnv(dir, env); err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("checkEnv(%q) = %q, want %q", env, got, want)
		}
	}
	if err := checkEnv(t.TempDir(), "a"); err == nil || !strings.Contains(err.Error(), "no environment") {
		t.Errorf("an empty directory: got %v", err)
	}
	if err := checkEnv(filepath.Join(dir, "missing"), "a"); err == nil {
		t.Error("a missing directory was accepted")
	}
}
