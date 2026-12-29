//go:build integration

package dbtest

import (
	"context"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/embedding"
)

// TICK-1898 (ADR-007-A3 A3-3, A3-5): the migration that retires every active
// integration client, and the CHECK that keeps them retired.

const (
	retireIntegrationMigration = "20261229174000_retire_integration_clients.sql"
	integrationRetiredCheck    = "embedding_client_registry_integration_retired_check"

	// registerRetired: client $1, kind $2, as a row retired earlier.
	registerRetired = `INSERT INTO embedding_client_registry (client_id, display_name, kind, state, created_by)
		VALUES ($1, 'Host ' || $1, $2, 'retired', 'operator-sub')`
	registryStates = `SELECT coalesce(string_agg(client_id || ':' || state, ' ' ORDER BY client_id), '') FROM embedding_client_registry`
	// retirements is the migration's log entries, every stored member.
	retirements = `SELECT coalesce(string_agg(concat_ws('|', subject_key, action, subject_type, actor_system, source, detail::text), E'\n' ORDER BY subject_key), '')
		FROM platform_audit_log WHERE actor_system LIKE 'migration:%'`
	otherEntries     = `SELECT coalesce(string_agg(l::text, E'\n' ORDER BY id), '') FROM platform_audit_log l WHERE actor_system NOT LIKE 'migration:%'`
	migratorPolicies = `SELECT count(*)::text FROM pg_policy WHERE 'nava_migrator'::regrole = ANY (polroles)`
	checkValidated   = `SELECT coalesce((SELECT convalidated::text FROM pg_constraint WHERE conname = $1), 'none')`
)

// registerRetiredAudited registers a client that is already retired.
func registerRetiredAudited(t *testing.T, conn *pgx.Conn, client, kind string) {
	t.Helper()
	if _, err := registerAudited(conn, client, registerRetired, client, kind); err != nil {
		t.Fatalf("register %s as retired: %v", client, err)
	}
}

// migrationRunner returns the Up and Down sections of name and a function
// that runs one body as nava_migrator, in one transaction as goose does.
func migrationRunner(t *testing.T, m *grants.Manifest, name string) (up, down string, run func(body string) error) {
	t.Helper()
	b, err := fs.ReadFile(db.Migrations(), name)
	if err != nil {
		t.Fatal(err)
	}
	up, down, ok := strings.Cut(string(b), "-- +goose Down")
	if !ok {
		t.Fatalf("%s has no Down section", name)
	}
	sqlDB := openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase))
	return up, "-- +goose Up\n" + down, func(body string) error {
		p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, fstest.MapFS{name: {Data: []byte(body)}},
			goose.WithDisableVersioning(true), goose.WithDisableGlobalRegistry(true))
		if err != nil {
			return err
		}
		_, err = p.Up(context.Background())
		return err
	}
}

// CI-N3, database half, on the full schema: an enabled, a disabled and a
// never-enabled account are retired with one entry each; a browser client, an
// account retired earlier and every older entry stay as they were; nothing of
// nava_migrator's is left. Down drops the CHECK only, and Up again writes nothing.
func TestTICK1898RetireIntegrationClients(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, retireIntegrationMigration)); err != nil {
		t.Fatalf("migrate before %s: %v", retireIntegrationMigration, err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedPipeline(t, super, tenantA)
	for _, id := range []string{"int-disabled", "int-enabled", "int-never"} {
		registerClientAudited(t, super, id, embedding.KindIntegration)
	}
	registerClientAudited(t, super, "web", embedding.KindBrowser)
	registerRetiredAudited(t, super, "int-old", embedding.KindIntegration)
	inReplica(t, super, func() { // no audit entry for the tenant's rows
		for id, state := range map[string]string{"int-enabled": "enabled", "int-disabled": "disabled", "int-old": "enabled", "web": "enabled"} {
			exec(t, super, "INSERT INTO embedding_client (tenant_id, client_id, state, created_by) VALUES ($1, $2, $3, $1)", tenantA, id, state)
		}
	})
	const (
		tenantRows = "SELECT string_agg(c::text, E'\\n' ORDER BY client_id) FROM embedding_client c"
		untouched  = "SELECT string_agg(r::text, E'\\n' ORDER BY client_id) FROM embedding_client_registry r WHERE client_id IN ('web', 'int-old')"
		before     = "int-disabled:active int-enabled:active int-never:active int-old:retired web:active"
		after      = "int-disabled:retired int-enabled:retired int-never:retired int-old:retired web:active"
	)
	keep := map[string]string{tenantRows: "", untouched: "", otherEntries: ""}
	for q := range keep {
		keep[q] = queryString(t, super, q)
	}
	up, down, run := migrationRunner(t, m, retireIntegrationMigration)

	// The temporary policies admit the migration's own entries only: any other
	// actor or action is 42501, and nothing of the transaction stays.
	for what, r := range map[string][2]string{
		"another actor":  {"client_id, 'migration:adr-007-a3'", "client_id, 'migration:other'"},
		"another action": {"gen_random_uuid(), 'state_change'", "gen_random_uuid(), 'update'"},
	} {
		body := strings.Replace(up, r[0], r[1], 1)
		if body == up {
			t.Fatalf("%s: the migration has no %q", what, r[0])
		}
		wantSQLState(t, what, run(body), "42501")
		if got := queryString(t, super, registryStates); got != before {
			t.Errorf("registry after %s = %s, want %s", what, got, before)
		}
		if got := queryString(t, super, checkValidated, integrationRetiredCheck); got != "none" {
			t.Errorf("the CHECK after %s: %s, want none", what, got)
		}
	}

	wantRetired := func(when, check string) {
		t.Helper()
		if got := queryString(t, super, registryStates); got != after {
			t.Errorf("registry %s = %s, want %s", when, got, after)
		}
		var want []string
		for _, id := range []string{"int-disabled", "int-enabled", "int-never"} {
			want = append(want, id+`|state_change|embedding_client_registry|migration:adr-007-a3|system|[{"op":"replace","path":"/state","value":"retired"}]`)
		}
		if got := queryString(t, super, retirements); got != strings.Join(want, "\n") {
			t.Errorf("the migration's entries %s =\n%s\nwant\n%s", when, got, strings.Join(want, "\n"))
		}
		for q, was := range keep {
			if got := queryString(t, super, q); got != was {
				t.Errorf("%s: %s =\n%s\nwant unchanged\n%s", when, q, got, was)
			}
		}
		if got := queryString(t, super, migratorPolicies); got != "0" {
			t.Errorf("nava_migrator policies %s = %s, want 0", when, got)
		}
		if got := queryString(t, super, checkValidated, integrationRetiredCheck); got != check {
			t.Errorf("the CHECK's convalidated %s = %s, want %s", when, got, check)
		}
	}
	migrateAll(t, m)
	wantRetired("after Up", "true")
	if err := run(down); err != nil {
		t.Fatalf("Down: %v", err)
	}
	wantRetired("after Down", "none")
	if err := run(up); err != nil {
		t.Fatalf("Up again: %v", err)
	}
	wantRetired("after Up again", "true")
}

// CI-N3: the migration succeeds on an installation with no integration
// client, and writes nothing.
func TestTICK1898RetireWithNoIntegrationClient(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, retireIntegrationMigration)); err != nil {
		t.Fatalf("migrate before %s: %v", retireIntegrationMigration, err)
	}
	super := superNava(t)
	registerClientAudited(t, super, "web", embedding.KindBrowser)
	migrateAll(t, m)
	if got := queryString(t, super, registryStates); got != "web:active" {
		t.Errorf("registry = %s, want web:active", got)
	}
	if got := queryString(t, super, retirements); got != "" {
		t.Errorf("the migration's entries = %s, want none", got)
	}
	if got := queryString(t, super, checkValidated, integrationRetiredCheck); got != "true" {
		t.Errorf("the CHECK's convalidated = %s, want true", got)
	}
}

// CI-N2: no role adds an active integration client or revives a retired one.
// Privileges are checked before the CHECK, hence the two codes.
func TestTICK1898NoRoleActivatesAnIntegrationClient(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	registerRetiredAudited(t, super, "int-old", embedding.KindIntegration)
	m := manifest(t)
	owner := connect(t, roleConfig(t, m.Owner(), m.PlatformDatabase))
	onboard, app := asRole(t, "nava_onboard"), asRole(t, "nava_app")

	const insert = `INSERT INTO embedding_client_registry (client_id, display_name, kind, created_by) VALUES ('int-new', 'x', 'integration', 'op')`
	const revive = `UPDATE embedding_client_registry SET state = 'active' WHERE client_id = 'int-old'`
	for _, c := range []struct {
		who, sql, code string
		conn           *pgx.Conn
	}{
		{"nava_onboard inserts", insert, "23514", onboard},
		{"the owner inserts", insert, "23514", owner},
		{"nava_app inserts", insert, "42501", app},
		{"nava_onboard revives", revive, "42501", onboard},
		{"nava_app revives", revive, "42501", app},
		{"the owner revives", revive, "23514", owner},
	} {
		_, err := execIn(c.conn, "", c.sql)
		code, constraint := pgErrDetail(err)
		if code != c.code || (code == "23514" && constraint != integrationRetiredCheck) {
			t.Errorf("%s an active integration client: %v (constraint %q), want %s", c.who, err, constraint, c.code)
		}
	}
	// Also with the log entry the operator route writes beside the row.
	_, err := platformtest.Exec(context.Background(), onboard, subjects.PlatformEmbeddingClientRegistry, "int-new", platformtest.Create, insert)
	if code, constraint := pgErrDetail(err); code != "23514" || constraint != integrationRetiredCheck {
		t.Errorf("nava_onboard inserts with its entry: %v (constraint %q), want 23514 on %s", err, constraint, integrationRetiredCheck)
	}
	if got := queryString(t, super, registryStates); got != "int-old:retired" {
		t.Errorf("registry = %s, want int-old:retired", got)
	}
}
