//go:build integration

package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.temporal.io/server/common/config"
	"go.temporal.io/server/common/log"
	"go.temporal.io/server/common/persistence"
	"go.temporal.io/server/common/persistence/serialization"
	"go.temporal.io/server/temporal"
	"go.temporal.io/server/tools/common/schema"
	sqltool "go.temporal.io/server/tools/sql"

	"github.com/Navaladi2019/TicketingSystem/temporal-server/internal/devcerts"
)

// These tests need a throwaway PostgreSQL whose superuser is temporal:
// make temporal-server-test-integration starts one and sets
// NAVA_TEST_TEMPORAL_PG_ADDR (host:port) and TEMPORAL_DB_PASSWORD. They own the
// databases temporal and temporal_visibility, so they run one at a time.

// pgTest is the PostgreSQL the tests run against.
type pgTest struct{ addr, password string }

func newPGTest(t *testing.T) pgTest {
	t.Helper()
	pg := pgTest{os.Getenv("NAVA_TEST_TEMPORAL_PG_ADDR"), os.Getenv("TEMPORAL_DB_PASSWORD")}
	if pg.addr == "" || pg.password == "" {
		t.Fatal("NAVA_TEST_TEMPORAL_PG_ADDR and TEMPORAL_DB_PASSWORD are not set: run make temporal-server-test-integration")
	}
	setProductionEnv(t, pg.addr)
	t.Setenv("TEMPORAL_DB_PASSWORD", pg.password)
	return pg
}

func (pg pgTest) open(t *testing.T, database string) *sql.DB {
	t.Helper()
	u := url.URL{Scheme: "postgres", User: url.UserPassword("temporal", pg.password), Host: pg.addr, Path: database, RawQuery: "sslmode=disable"}
	// The server's PostgreSQL plugin registers this driver.
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// newDatabases replaces both databases with new ones that hold only the
// schema, as setup-schema.sh leaves them.
func (pg pgTest) newDatabases(t *testing.T) {
	t.Helper()
	admin := pg.open(t, "postgres")
	for name, dir := range map[string]string{"temporal": "temporal", "temporal_visibility": "visibility"} {
		for _, stmt := range []string{"DROP DATABASE IF EXISTS " + name + " WITH (FORCE)", "CREATE DATABASE " + name} {
			if _, err := admin.ExecContext(t.Context(), stmt); err != nil {
				t.Fatalf("%s: %v", stmt, err)
			}
		}
		conn, err := sqltool.NewConnection(&config.SQL{
			PluginName: "postgres12", DatabaseName: name, ConnectAddr: pg.addr, ConnectProtocol: "tcp",
			User: "temporal", Password: pg.password, MaxConns: 1,
		}, log.NewNoopLogger())
		if err != nil {
			t.Fatal(err)
		}
		err = schema.NewSetupSchemaTask(conn, &schema.SetupConfig{InitialVersion: "0.0"}, log.NewNoopLogger()).Run()
		if err == nil {
			err = schema.NewUpdateSchemaTask(conn, &schema.UpdateConfig{
				DBName: name, SchemaName: "postgresql/v12/" + dir,
			}, log.NewNoopLogger()).Run()
		}
		conn.Close()
		if err != nil {
			t.Fatalf("schema of %s: %v", name, err)
		}
	}
}

// storedShards returns the shard number of every stored cluster, so none when
// nothing was written.
func (pg pgTest) storedShards(t *testing.T) []int32 {
	t.Helper()
	rows, err := pg.open(t, "temporal").QueryContext(t.Context(), "SELECT data, data_encoding FROM cluster_metadata_info")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []int32
	for rows.Next() {
		var data []byte
		var encoding string
		if err := rows.Scan(&data, &encoding); err != nil {
			t.Fatal(err)
		}
		m, err := serialization.NewSerializer().DeserializeClusterMetadata(persistence.NewDataBlob(data, encoding))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, m.GetHistoryShardCount())
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func (pg pgTest) wantStored(t *testing.T, want ...int32) {
	t.Helper()
	if got := pg.storedShards(t); !slices.Equal(got, want) {
		t.Errorf("stored shard numbers = %v, want %v", got, want)
	}
}

// build calls newServer on cfg as run does, without starting the server.
func build(t *testing.T, env, dir string, cfg *config.Config) (temporal.Server, error) {
	t.Helper()
	done := make(chan any)
	t.Cleanup(func() { close(done) })
	dc, err := dynamicConfigClient(cfg, dir, log.NewNoopLogger(), done)
	if err != nil {
		t.Fatal(err)
	}
	return newServer(env, cfg, log.NewNoopLogger(), dc)
}

// mustServe starts the server, waits until `temporal-server health` reports
// SERVING, and stops it.
func mustServe(t *testing.T, env, dir string, cfg *config.Config) {
	t.Helper()
	s, err := build(t, env, dir, cfg)
	if err != nil {
		t.Fatalf("refused: %v", err)
	}
	if err := s.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer func() { _ = s.Stop() }()
	certs := os.Getenv("NAVA_TEMPORAL_CERT_DIR")
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	eventually(t, ctx, "health SERVING", func(context.Context) error {
		var out strings.Builder
		err := runHealth([]string{
			"-ca", filepath.Join(certs, devcerts.CAFile),
			"-cert", filepath.Join(certs, "temporal-system.pem"), "-key", filepath.Join(certs, "temporal-system.key"),
		}, &out)
		if err == nil && strings.TrimSpace(out.String()) != "SERVING" {
			err = fmt.Errorf("health printed %q", out.String())
		}
		return err
	})
}

// programRefuses builds the program, runs it and returns its output; it fails
// unless the program exits with an error on its own. A process of its own,
// because temporal.NewServer binds the membership ports before the stored
// number is known, and only the exit frees them.
func programRefuses(t *testing.T, args ...string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "temporal-server.exe")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
	var exit *exec.ExitError
	if ctx.Err() != nil || !errors.As(err, &exit) {
		t.Fatalf("the program did not refuse to start (%v, %v):\n%s", err, ctx.Err(), out)
	}
	return string(out)
}

// composeConfig is the shipped compose configuration at the test's address.
func (pg pgTest) composeConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg := mustLoad(t, "compose", composeConfigDir)
	for _, ds := range cfg.Persistence.DataStores {
		ds.SQL.ConnectAddr = pg.addr
	}
	return cfg
}

// CI-1: the shipped production configuration starts on new databases and
// stores 512.
func TestProductionStartsWith512Shards(t *testing.T) {
	pg := newPGTest(t)
	pg.newDatabases(t)
	mustServe(t, "production", shippedConfigDir, mustLoad(t, "production", shippedConfigDir))
	pg.wantStored(t, 512)
}

// CI-2: too few shards are refused before anything is written.
func TestProductionWithFourShardsWritesNothing(t *testing.T) {
	pg := newPGTest(t)
	pg.newDatabases(t)
	cfg := mustLoad(t, "production", shippedConfigDir)
	cfg.Persistence.NumHistoryShards = 4
	_, err := build(t, "production", shippedConfigDir, cfg)
	pg.wantStored(t)
	wantRefusal(t, err, "numHistoryShards is 4", "512")
}

// CI-3 and CI-4: databases created with 4 refuse 512 and stay at 4, and still
// start with 4.
func TestStoredShardNumberCannotChange(t *testing.T) {
	pg := newPGTest(t)
	pg.newDatabases(t)
	mustServe(t, "compose", composeConfigDir, pg.composeConfig(t))
	pg.wantStored(t, 4)

	out := programRefuses(t, "--config", shippedConfigDir, "--env", "production")
	pg.wantStored(t, 4)
	for _, want := range []string{"refusing to start: ", "numHistoryShards is 512", "created with 4", "can't be changed"} {
		if !strings.Contains(out, want) {
			t.Errorf("the output does not contain %q:\n%s", want, out)
		}
	}

	mustServe(t, "compose", composeConfigDir, pg.composeConfig(t))
	pg.wantStored(t, 4)
}
