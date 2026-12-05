package platformtest

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
)

var errBoom = errors.New("boom")

// fakeTx records what the helpers send. QueryRow answers the role probe
// (current_user, and whether platform_audit_log exists); Exec fails on the
// first statement containing failOn.
type fakeTx struct {
	pgx.Tx
	role      string
	absent    bool
	rowErr    error
	failOn    string
	commitErr error
	execs     []string
	committed bool
}

type fakeRow struct{ f *fakeTx }

func (r fakeRow) Scan(dest ...any) error {
	if r.f.rowErr != nil {
		return r.f.rowErr
	}
	*dest[0].(*string) = r.f.role
	if len(dest) > 1 {
		*dest[1].(*bool) = !r.f.absent
	}
	return nil
}

func (f *fakeTx) QueryRow(context.Context, string, ...any) pgx.Row { return fakeRow{f} }

func (f *fakeTx) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	f.execs = append(f.execs, sql)
	if f.failOn != "" && strings.Contains(sql, f.failOn) {
		return pgconn.CommandTag{}, errBoom
	}
	return pgconn.NewCommandTag("INSERT 0 1"), nil
}

func (f *fakeTx) Commit(context.Context) error {
	f.committed = true
	return f.commitErr
}

func (f *fakeTx) Rollback(context.Context) error { return nil }

type fakeDB struct {
	tx  *fakeTx
	err error
}

func (d fakeDB) Begin(context.Context) (pgx.Tx, error) {
	if d.err != nil {
		return nil, d.err
	}
	return d.tx, nil
}

const key = "0a000000-0000-4000-8000-00000000000a"

func count(execs []string, sub string) int {
	n := 0
	for _, e := range execs {
		if strings.Contains(e, sub) {
			n++
		}
	}
	return n
}

// Tenant: one entry per key between SET ROLE nava_onboard and the restore
// of the caller's role; nothing on a database without the log; every
// failure is returned, and a bad key fails before any statement.
func TestTenantUnit(t *testing.T) {
	ctx := context.Background()
	tx := &fakeTx{role: "postgres"}
	if err := Tenant(ctx, tx, Update, key, uuid.MustParse("0b000000-0000-4000-8000-00000000000b")); err != nil {
		t.Fatal(err)
	}
	if len(tx.execs) != 4 || tx.execs[0] != "SET LOCAL ROLE nava_onboard" || tx.execs[3] != `SET LOCAL ROLE "postgres"` || count(tx.execs, "ON CONFLICT ON CONSTRAINT platform_audit_log_commit_key DO NOTHING") != 2 {
		t.Fatalf("statements = %q", tx.execs)
	}
	absent := &fakeTx{role: "postgres", absent: true}
	if err := Tenant(ctx, absent, Create, key); err != nil || len(absent.execs) != 0 {
		t.Fatalf("no log: err %v, statements %q; want nil and none", err, absent.execs)
	}
	for _, tc := range []struct {
		name string
		tx   *fakeTx
		keys []any
	}{
		{"no key", &fakeTx{}, nil},
		{"not a uuid", &fakeTx{}, []any{"tenant-a"}},
		{"upper-case uuid", &fakeTx{}, []any{strings.ToUpper(key)}},
		{"role probe", &fakeTx{rowErr: errBoom}, []any{key}},
		{"set role", &fakeTx{role: "postgres", failOn: "nava_onboard"}, []any{key}},
		{"insert", &fakeTx{role: "postgres", failOn: "INSERT INTO platform_audit_log"}, []any{key}},
		{"restore", &fakeTx{role: "postgres", failOn: `"postgres"`}, []any{key}},
	} {
		if err := Tenant(ctx, tc.tx, Create, tc.keys...); err == nil {
			t.Errorf("%s: Tenant = nil, want an error", tc.name)
		}
	}
	if bad := (&fakeTx{}); Tenant(ctx, bad, Create, "x") == nil || len(bad.execs) != 0 {
		t.Errorf("a bad key ran %q", bad.execs)
	}
}

// ExecTenants runs the statement, then the entries, then commits; a failure
// anywhere is returned and nothing commits.
func TestExecTenantsUnit(t *testing.T) {
	ctx := context.Background()
	tx := &fakeTx{role: "postgres"}
	if _, err := ExecTenant(ctx, fakeDB{tx: tx}, Create, key, "INSERT INTO tenants (id, state) VALUES ($1, 'active')", key); err != nil {
		t.Fatal(err)
	}
	if !tx.committed || !strings.HasPrefix(tx.execs[0], "INSERT INTO tenants") || count(tx.execs, "platform_audit_log") != 1 {
		t.Fatalf("committed %v, statements %q", tx.committed, tx.execs)
	}
	for _, tc := range []struct {
		name string
		db   fakeDB
	}{
		{"begin", fakeDB{err: errBoom}},
		{"statement", fakeDB{tx: &fakeTx{role: "postgres", failOn: "INSERT INTO tenants"}}},
		{"entry", fakeDB{tx: &fakeTx{role: "postgres", failOn: "INSERT INTO platform_audit_log"}}},
		{"commit", fakeDB{tx: &fakeTx{role: "postgres", commitErr: errBoom}}},
	} {
		if _, err := ExecTenants(ctx, tc.db, Create, []any{key}, "INSERT INTO tenants (id, state) VALUES ($1, 'active')", key); err == nil {
			t.Errorf("%s: ExecTenants = nil, want an error", tc.name)
		}
		if tc.name != "commit" && tc.db.tx != nil && tc.db.tx.committed {
			t.Errorf("%s: committed after a failure", tc.name)
		}
	}
}

// TenantSQL is the same entry as SQL text, and refuses a key or an action it
// would have to interpolate unchecked.
func TestTenantSQLUnit(t *testing.T) {
	got := TenantSQL(StateChange, key)
	for _, want := range []string{"SET LOCAL ROLE nava_onboard; ", "'state_change', 'tenant', '" + key + "', 'operator:fixture', 'onboarding'", "ON CONFLICT ON CONSTRAINT platform_audit_log_commit_key DO NOTHING; ", "RESET ROLE;"} {
		if !strings.Contains(got, want) {
			t.Errorf("TenantSQL = %q, want it to contain %q", got, want)
		}
	}
	for _, tc := range []struct{ name, action, key string }{
		{"bad key", Create, "x'); DROP TABLE tenants; --"},
		{"bad action", "create'); --", key},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: TenantSQL did not panic", tc.name)
				}
			}()
			TenantSQL(tc.action, tc.key)
		}()
	}
}

// Append and Exec (the registry path) on the same fake: the happy path and
// each failure.
func TestAppendUnit(t *testing.T) {
	ctx := context.Background()
	tx := &fakeTx{role: "postgres"}
	if err := Append(ctx, tx, subjects.PlatformEmbeddingClientRegistry, "client-a", Create); err != nil || len(tx.execs) != 3 {
		t.Fatalf("Append = %v, statements %q", err, tx.execs)
	}
	for _, tc := range []struct {
		name string
		tx   *fakeTx
		st   subjects.PlatformType
	}{
		{"subject type", &fakeTx{}, subjects.PlatformType("record")},
		{"role probe", &fakeTx{rowErr: errBoom}, subjects.PlatformTenant},
		{"set role", &fakeTx{role: "postgres", failOn: "nava_onboard"}, subjects.PlatformTenant},
		{"insert", &fakeTx{role: "postgres", failOn: "INSERT INTO platform_audit_log"}, subjects.PlatformTenant},
		{"restore", &fakeTx{role: "postgres", failOn: `"postgres"`}, subjects.PlatformTenant},
	} {
		if err := Append(ctx, tc.tx, tc.st, key, Create); err == nil {
			t.Errorf("%s: Append = nil, want an error", tc.name)
		}
	}
	ok := &fakeTx{role: "postgres"}
	if err := RegisterClient(ctx, fakeDB{tx: ok}, "client-a", "A", "browser", "sub"); err != nil || !ok.committed {
		t.Fatalf("RegisterClient = %v, committed %v", err, ok.committed)
	}
	for _, tc := range []struct {
		name string
		db   fakeDB
	}{
		{"begin", fakeDB{err: errBoom}},
		{"entry", fakeDB{tx: &fakeTx{role: "postgres", failOn: "INSERT INTO platform_audit_log"}}},
		{"statement", fakeDB{tx: &fakeTx{role: "postgres", failOn: "INSERT INTO embedding_client_registry"}}},
	} {
		if err := RegisterClient(ctx, tc.db, "client-a", "A", "browser", "sub"); err == nil {
			t.Errorf("%s: RegisterClient = nil, want an error", tc.name)
		}
	}
}
