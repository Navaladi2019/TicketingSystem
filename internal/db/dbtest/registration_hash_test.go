//go:build integration

package dbtest

import (
	"context"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/embedding"
)

// TICK-1263 (S23; TICK-814 review R2): embedding_client_registry.registration_hash,
// the operator route's replay record. nava_onboard writes it and reads it
// back after a unique violation; nava_app never reads it.

const (
	registrationHashMigration = "20261204130000_embedding_client_registry_registration_hash.sql"

	// registerWithHash: client $1, hash $2, as the operator route writes it.
	registerWithHash = `INSERT INTO embedding_client_registry (client_id, display_name, kind, created_by, registration_hash)
		VALUES ($1, 'Host ' || $1, 'browser', 'operator-sub', $2)`
	// replayHash is the handler's read after a 23505.
	replayHash = `SELECT registration_hash FROM embedding_client_registry WHERE client_id = $1`

	hashA = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	hashB = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
)

// Acceptance: nava_app cannot SELECT registration_hash (nor the whole row),
// and still reads the four public columns; nava_onboard inserts the hash and
// reads it back. The exact per-column grant set is TestTick810Grants.
func TestTick1263NavaAppCannotReadRegistrationHash(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedEmbedding(t, super, tenantA)
	app := asRole(t, "nava_app")
	onboard := asRole(t, "nava_onboard")

	if _, err := registerAudited(onboard, "hashed", registerWithHash, "hashed", hashA); err != nil {
		t.Fatalf("nava_onboard registers a client with its hash: %v", err)
	}
	for _, q := range []string{
		"SELECT registration_hash FROM embedding_client_registry WHERE client_id = 'hashed'",
		"SELECT client_id FROM embedding_client_registry WHERE registration_hash IS NOT NULL",
		"SELECT * FROM embedding_client_registry",
	} {
		_, err := execIn(app, tenantA, q)
		wantSQLState(t, "nava_app: "+q, err, "42501")
	}
	if n, err := execIn(app, tenantA, "SELECT client_id, display_name, kind, state FROM embedding_client_registry"); err != nil || n != 3 {
		t.Errorf("nava_app reads the registry's public columns = %d rows, %v; want 3", n, err)
	}
	if got := queryBool(t, super, "SELECT has_column_privilege('nava_app', 'public.embedding_client_registry', 'registration_hash', 'SELECT')"); got {
		t.Error("nava_app has SELECT on embedding_client_registry.registration_hash")
	}
}

// The handler's path (TICK-814): the second INSERT of a client_id fails 23505
// on the primary key; the same request reads the stored hash by client_id,
// equal for a replay, different for a conflict, NULL for a client registered
// before the column (always a conflict).
func TestTick1263ReplayRead(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedEmbedding(t, super, tenantA)
	onboard := asRole(t, "nava_onboard")
	ctx := context.Background()

	if _, err := registerAudited(onboard, "hashed", registerWithHash, "hashed", hashA); err != nil {
		t.Fatal(err)
	}
	_, err := registerAudited(onboard, "hashed", registerWithHash, "hashed", hashB)
	if code, con := pgErrDetail(err); code != "23505" || con != "embedding_client_registry_pkey" {
		t.Fatalf("second registration of hashed: %v (constraint %q), want 23505 on embedding_client_registry_pkey", err, con)
	}
	for client, want := range map[string]*string{"hashed": ptr(hashA), "shared": nil} {
		var got *string
		if err := inTenantTx(onboard, "", func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, replayHash, client).Scan(&got)
		}); err != nil {
			t.Fatalf("nava_onboard reads %s's hash: %v", client, err)
		}
		if (got == nil) != (want == nil) || (got != nil && *got != *want) {
			t.Errorf("%s's registration_hash = %v, want %v", client, deref(got), deref(want))
		}
	}
}

// The CHECK admits NULL or 64 lowercase hex characters only; no index is
// added (the column is read by primary key).
func TestTick1263HashCheckAndIndexSet(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	onboard := asRole(t, "nava_onboard")
	for name, hash := range map[string]string{
		"63 characters":  hashA[:63],
		"65 characters":  hashA + "0",
		"upper-case hex": strings.ToUpper(hashA),
		"not hex":        strings.Repeat("g", 64),
		"empty":          "",
	} {
		_, err := registerAudited(onboard, "bad-"+strings.ReplaceAll(name, " ", "-"), registerWithHash, "bad-"+strings.ReplaceAll(name, " ", "-"), hash)
		if code, con := pgErrDetail(err); code != "23514" || con != "embedding_client_registry_registration_hash_check" {
			t.Errorf("hash %s: %v (constraint %q), want 23514 on embedding_client_registry_registration_hash_check", name, err, con)
		}
	}
	if _, err := registerAudited(onboard, "no-hash", registerClient, "no-hash", embedding.KindBrowser); err != nil {
		t.Errorf("a registration with no hash: %v", err)
	}
	if got := queryString(t, super, `SELECT string_agg(indexrelid::regclass::text, ',') FROM pg_index
		WHERE indrelid = 'embedding_client_registry'::regclass`); got != "embedding_client_registry_pkey" {
		t.Errorf("registry indexes = %s, want embedding_client_registry_pkey only", got)
	}
}

// Acceptance: Up applies on a registry that already holds rows (they keep a
// NULL hash), Down drops the column and its grants, Up again restores it.
func TestTick1263UpDown(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, registrationHashMigration)); err != nil {
		t.Fatalf("migrate before %s: %v", registrationHashMigration, err)
	}
	super := superNava(t)
	// Registry rows only: seedEmbedding disables embedding_client's commit
	// check (TICK-815), which the catalogue gate in migrateAll refuses.
	registerClientAudited(t, super, "shared", embedding.KindBrowser)
	registerClientAudited(t, super, "only-b", embedding.KindIntegration)
	migrateAll(t, m)
	if got := queryString(t, super, "SELECT count(*)::text FROM embedding_client_registry WHERE registration_hash IS NULL"); got != "2" {
		t.Errorf("rows with a NULL hash after Up = %s, want 2", got)
	}

	b, err := fs.ReadFile(db.Migrations(), registrationHashMigration)
	if err != nil {
		t.Fatal(err)
	}
	up, down, ok := strings.Cut(string(b), "-- +goose Down")
	if !ok {
		t.Fatal("no Down section")
	}
	sqlDB := openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase))
	run := func(body string) {
		t.Helper()
		p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, fstest.MapFS{registrationHashMigration: {Data: []byte(body)}},
			goose.WithDisableVersioning(true), goose.WithDisableGlobalRegistry(true))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.Up(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	hasColumn := `SELECT count(*)::text FROM pg_attribute
		WHERE attrelid = 'embedding_client_registry'::regclass AND attname = 'registration_hash' AND NOT attisdropped`
	run("-- +goose Up\n" + down)
	if got := queryString(t, super, hasColumn); got != "0" {
		t.Errorf("registration_hash after Down = %s columns, want 0", got)
	}
	if got := queryString(t, super, "SELECT count(*)::text FROM embedding_client_registry"); got != "2" {
		t.Errorf("registry rows after Down = %s, want 2", got)
	}
	run(up)
	if got := queryString(t, super, hasColumn); got != "1" {
		t.Errorf("registration_hash after Up again = %s columns, want 1", got)
	}
}

// beforeRegistrationHash is m without registration_hash in nava_onboard's
// INSERT list when fsys stops before registrationHashMigration (the table
// may exist, the column does not). beforeACLTables calls it after
// beforeEmbeddingClients, which drops the table's grants entirely when the
// table is not created yet.
func beforeRegistrationHash(fsys fs.FS, m *grants.Manifest) *grants.Manifest {
	if _, err := fs.Stat(fsys, registrationHashMigration); err == nil {
		return m
	}
	const role, table, column = "nava_onboard", "embedding_client_registry", "registration_hash"
	r, ok := m.Roles[role]
	if !ok {
		return m
	}
	privs, ok := r.Tables[table]
	if !ok || !slices.Contains(privs["INSERT"], column) {
		return m
	}
	gm := *m
	gm.Roles = maps.Clone(m.Roles)
	p := maps.Clone(privs)
	p["INSERT"] = slices.DeleteFunc(slices.Clone(privs["INSERT"]), func(c string) bool { return c == column })
	r.Tables = maps.Clone(r.Tables)
	r.Tables[table] = p
	gm.Roles[role] = r
	return &gm
}

// registerAudited runs a registry INSERT for client on conn in one
// transaction with its platform_audit_log entry (TICK-1266, ADR-004-A3 A3-9):
// a registry write with no entry fails at COMMIT with 23514.
func registerAudited(conn *pgx.Conn, client, sql string, args ...any) (pgconn.CommandTag, error) {
	return platformtest.Exec(context.Background(), conn, subjects.PlatformEmbeddingClientRegistry, client, platformtest.Create, sql, args...)
}

func ptr(s string) *string { return &s }

func deref(s *string) string {
	if s == nil {
		return "NULL"
	}
	return *s
}
