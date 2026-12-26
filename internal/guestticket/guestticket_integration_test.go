//go:build integration

// Find against a real PostgreSQL, migrated with the real migrations and read
// as nava_app under row-level security, on a pool in the server's protocol
// mode. scripts/ci/test-integration.sh sets NAVA_TEST_PG_URL and runs the
// packages that share its cluster one at a time.

package guestticket

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/catalog"
	"github.com/Navaladi2019/TicketingSystem/internal/db/migrate"
	"github.com/Navaladi2019/TicketingSystem/internal/db/roles"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy/tenancytest"
)

type env struct {
	super      *pgx.Conn     // the platform database as superuser, for seeding
	app        *pgxpool.Pool // nava_app
	bypassRLS  *pgxpool.Pool // the superuser, whom row-level security does not hold
	statements *tenancytest.Guard
}

// migrated recreates the manifest's roles and databases and runs the real
// migrations.
func migrated(t *testing.T) env {
	t.Helper()
	ctx := context.Background()
	url := os.Getenv("NAVA_TEST_PG_URL")
	if url == "" {
		t.Fatal("NAVA_TEST_PG_URL is not set; run make test-integration")
	}
	cfg := func(database, user string) *pgxpool.Config {
		c, err := pgxpool.ParseConfig(url)
		if err != nil {
			t.Fatal(err)
		}
		if database != "" {
			c.ConnConfig.Database = database
		}
		if user != "" {
			c.ConnConfig.User, c.ConnConfig.Password = user, "test-pw-"+user
		}
		c.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
		return c
	}
	connect := func(c *pgxpool.Config) *pgx.Conn {
		conn, err := pgx.ConnectConfig(ctx, c.ConnConfig)
		if err != nil {
			t.Fatal(err)
		}
		return conn
	}
	m, am, err := audited.Load(db.Grants(), db.AuditedTables())
	if err != nil {
		t.Fatal(err)
	}
	admin := connect(cfg("", ""))
	for _, d := range m.DatabaseNames() {
		mustExec(t, admin, "DROP DATABASE IF EXISTS "+pgx.Identifier{d}.Sanitize()+" WITH (FORCE)")
	}
	for _, r := range m.RoleNames() {
		mustExec(t, admin, "DROP ROLE IF EXISTS "+pgx.Identifier{r}.Sanitize())
	}
	_ = admin.Close(ctx)
	log := slog.New(slog.DiscardHandler)
	password := func(role string) (string, bool) { return "test-pw-" + role, true }
	if _, err := roles.Run(ctx, cfg("", "").ConnConfig, m, password, log); err != nil {
		t.Fatalf("db-roles: %v", err)
	}
	g, err := catalog.ParseGlobalTables(db.GlobalTables())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrate.Run(ctx, cfg(m.PlatformDatabase, m.Owner()).ConnConfig, db.Migrations(), m, am, g, log, migrate.Options{LockRetrySeconds: 1}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	e := env{super: connect(cfg(m.PlatformDatabase, "")), statements: &tenancytest.Guard{}}
	t.Cleanup(func() { _ = e.super.Close(context.Background()) })
	pool := func(c *pgxpool.Config) *pgxpool.Pool {
		c.ConnConfig.Tracer = e.statements
		p, err := pgxpool.NewWithConfig(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		return p
	}
	e.app, e.bypassRLS = pool(cfg(m.PlatformDatabase, "nava_app")), pool(cfg(m.PlatformDatabase, ""))
	// The seeds skip the audit entries and foreign keys of a real write: what
	// these tests are about is one read.
	mustExec(t, e.super, "SET session_replication_role = replica")
	return e
}

func mustExec(t *testing.T, conn *pgx.Conn, sql string, args ...any) {
	t.Helper()
	if _, err := conn.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// world is one tenant with three ticket types, a guest and a staff member.
type world struct {
	env
	tenant, guest, staff uuid.UUID
	types                map[string]uuid.UUID
}

const (
	incident  = "incident"
	complaint = "complaint"
	hardware  = "hardware"
)

func exposed() []string { return []string{complaint, hardware, incident} }

// reopenable: closed can go back to open. final: closed has no way out but to
// itself, and "dead" has none at all.
func reopenable() []metadata.Transition {
	return []metadata.Transition{{From: "open", To: "closed"}, {From: "closed", To: "open"}}
}

func final() []metadata.Transition {
	return []metadata.Transition{{From: "open", To: "closed"}, {From: "closed", To: "closed"}}
}

func (e env) world(t *testing.T) world {
	t.Helper()
	w := world{env: e, tenant: uuid.New(), guest: uuid.New(), staff: uuid.New(), types: map[string]uuid.UUID{}}
	for i, key := range exposed() {
		w.types[key] = uuid.New()
		w.addType(t, w.tenant, key, []string{"CMP", "HRD", "INC"}[i])
		w.publish(t, w.tenant, key, 1, final())
	}
	return w
}

func (w world) addType(t *testing.T, tenant uuid.UUID, key, prefix string) {
	t.Helper()
	mustExec(t, w.super, `INSERT INTO entity_definitions (tenant_id, id, key, name, number_prefix, current_version)
		VALUES ($1, $2, $3, $3, $4, 1)`, tenant, w.types[key], key, prefix)
}

// publish writes the version and makes it the current one.
func (w world) publish(t *testing.T, tenant uuid.UUID, key string, version int, transitions []metadata.Transition) {
	t.Helper()
	states, err := json.Marshal(metadata.StateModel{Initial: "open", States: []string{"open", "closed", "dead"}, Transitions: transitions})
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, w.super, `INSERT INTO entity_definition_versions
		(tenant_id, id, definition_id, version, schema, schema_sha256, fixed_columns, states, compat, published_by)
		VALUES ($1, $2, $3, $4, '{}', sha256('{}'), '{}', $5::text::jsonb, CASE WHEN $4 = 1 THEN 'initial' ELSE 'compatible' END, $6)`,
		tenant, uuid.New(), w.types[key], version, string(states), w.staff)
	mustExec(t, w.super, `UPDATE entity_definitions SET current_version = $3 WHERE tenant_id = $1 AND id = $2`, tenant, w.types[key], version)
}

// ticket is one record to seed. creator and requester default to the guest,
// state to closed, and days to 1.
type ticket struct {
	key                string
	creator, requester uuid.UUID
	state              string
	days               int
}

func (w world) raise(t *testing.T, k ticket) Ticket {
	t.Helper()
	if k.creator == uuid.Nil {
		k.creator = w.guest
	}
	if k.requester == uuid.Nil {
		k.requester = w.guest
	}
	if k.state == "" {
		k.state = "closed"
	}
	if k.days == 0 {
		k.days = 1
	}
	out := Ticket{EntityType: k.key, ID: uuid.New(), Version: 7}
	out.Number = "T-" + out.ID.String()[:8]
	mustExec(t, w.super, `INSERT INTO records
		(tenant_id, id, entity_definition_id, version, schema_version, number, state, requester_id, created_by, created_at, updated_at)
		VALUES ($1, $2, $3, $4, 1, $5, $6, $7, $8, now() - interval '90 days', now() - $9 * interval '24 hours')`,
		w.tenant, out.ID, w.types[k.key], out.Version, out.Number, k.state, k.requester, k.creator, k.days)
	return out
}

func (w world) setRequester(t *testing.T, k Ticket, requester uuid.UUID) {
	t.Helper()
	mustExec(t, w.super, `UPDATE records SET requester_id = $3 WHERE tenant_id = $1 AND id = $2`, w.tenant, k.ID, requester)
}

// find calls Find in a transaction of tenant on pool.
func find(t *testing.T, pool *pgxpool.Pool, tenant, guest uuid.UUID, types []string) (got Ticket, live bool, err error) {
	t.Helper()
	if txErr := tenancy.InTenantTx(context.Background(), pool, tenant, func(tx pgx.Tx) error {
		got, live, err = Find(context.Background(), tx, guest, types)
		return nil
	}); txErr != nil && err == nil {
		t.Fatal(txErr)
	}
	return got, live, err
}

func (w world) wantFound(t *testing.T, want Ticket) {
	t.Helper()
	if got, live, err := find(t, w.app, w.tenant, w.guest, exposed()); err != nil || !live || got != want {
		t.Errorf("Find = %+v, live %v, %v; want %+v, live", got, live, err, want)
	}
}

func (w world) wantNone(t *testing.T, types []string) {
	t.Helper()
	if got, live, err := find(t, w.app, w.tenant, w.guest, types); err != nil || live || got != (Ticket{}) {
		t.Errorf("Find = %+v, live %v, %v; want nothing and no error", got, live, err)
	}
}

// One migrated database serves every case; each has a tenant of its own.
func TestFind(t *testing.T) {
	e := migrated(t)
	for name, run := range map[string]func(*testing.T, env){
		"live":         testLive,
		"which ticket": testWhichTicket,
		"two tenants":  testTwoTenants,
		"cost":         testCost,
		"plan":         testPlan,
		"fails closed": testFailsClosed,
	} {
		t.Run(name, func(t *testing.T) { run(t, e) })
	}
	if v := e.statements.Violations(); len(v) != 0 {
		t.Errorf("statements outside a tenant transaction: %v", v)
	}
}

// ADR-017-E2 E2-4, CI-X23's rule.
func testLive(t *testing.T, e env) {
	for name, c := range map[string]struct {
		versions [][]metadata.Transition // version 1 first; the last is current
		state    string
		days     int
		live     bool
	}{
		"final, 29 days":                {[][]metadata.Transition{final()}, "dead", 29, true},
		"final, 31 days":                {[][]metadata.Transition{final()}, "dead", 31, false},
		"a way out, 31 days":            {[][]metadata.Transition{reopenable()}, "closed", 31, true},
		"only to itself, 31 days":       {[][]metadata.Transition{final()}, "closed", 31, false},
		"only to itself, 29 days":       {[][]metadata.Transition{final()}, "closed", 29, true},
		"way out gone in version 2":     {[][]metadata.Transition{reopenable(), final()}, "closed", 31, false},
		"way out added in version 2":    {[][]metadata.Transition{final(), reopenable()}, "closed", 31, true},
		"a type with no transitions":    {[][]metadata.Transition{nil}, "open", 31, false},
		"no transitions, but a new one": {[][]metadata.Transition{nil}, "open", 29, true},
	} {
		t.Run(name, func(t *testing.T) {
			w := e.world(t)
			for i, transitions := range c.versions {
				w.publish(t, w.tenant, incident, i+2, transitions)
			}
			k := w.raise(t, ticket{key: incident, state: c.state, days: c.days})
			if c.live {
				w.wantFound(t, k)
			} else {
				w.wantNone(t, exposed())
			}
		})
	}
}

// ADR-017-E4 E4-3.
func testWhichTicket(t *testing.T, e env) {
	t.Run("requester changed and changed back", func(t *testing.T) {
		w := e.world(t)
		k := w.raise(t, ticket{key: incident})
		w.wantFound(t, k)
		w.setRequester(t, k, w.staff)
		w.wantNone(t, exposed())
		w.setRequester(t, k, w.guest)
		w.wantFound(t, k)
	})
	t.Run("staff raised it for the guest", func(t *testing.T) {
		w := e.world(t)
		w.raise(t, ticket{key: incident, creator: w.staff})
		w.wantNone(t, exposed())
	})
	t.Run("type not exposed", func(t *testing.T) {
		w := e.world(t)
		k := w.raise(t, ticket{key: incident})
		w.wantNone(t, []string{complaint, hardware, "no_such_type"})
		w.wantFound(t, k)
	})
	for name, second := range map[string]string{"same type": incident, "another exposed type": complaint} {
		t.Run("also requester of a staff ticket, "+name, func(t *testing.T) {
			w := e.world(t)
			own := w.raise(t, ticket{key: incident, days: 5})
			w.raise(t, ticket{key: second, creator: w.staff, state: "open"})
			w.wantFound(t, own)
			// The staff ticket does not keep the guest's code alive either.
			mustExec(t, w.super, `UPDATE records SET updated_at = now() - interval '31 days' WHERE tenant_id = $1 AND id = $2`, w.tenant, own.ID)
			w.wantNone(t, exposed())
		})
	}
}

// Tenant B holds the same type ids, type keys and guest id as A, but no
// ticket. As nava_app row-level security and the tenant filters both hold; as
// the superuser only the filters do, so a table without one fails here.
func testTwoTenants(t *testing.T, e env) {
	w := e.world(t)
	k := w.raise(t, ticket{key: incident})
	b := uuid.New()
	for i, key := range exposed() {
		w.addType(t, b, key, []string{"CMP", "HRD", "INC"}[i])
		w.publish(t, b, key, 1, reopenable())
	}
	for name, pool := range map[string]*pgxpool.Pool{"nava_app": e.app, "filters alone": e.bypassRLS} {
		if got, live, err := find(t, pool, b, w.guest, exposed()); err != nil || live || got != (Ticket{}) {
			t.Errorf("%s: B finds %+v, live %v, %v; want nothing", name, got, live, err)
		}
		if got, live, err := find(t, pool, w.tenant, w.guest, exposed()); err != nil || !live || got != k {
			t.Errorf("%s: A finds %+v, live %v, %v; want its own %+v", name, got, live, err, k)
		}
	}
}

func testCost(t *testing.T, e env) {
	w := e.world(t)
	w.raise(t, ticket{key: incident})
	for _, c := range []struct {
		types      []string
		live       bool
		statements int
	}{{exposed(), true, 1}, {nil, false, 0}, {[]string{}, false, 0}} {
		ctx, sent := tenancytest.Record(context.Background())
		if err := tenancy.InTenantTx(context.Background(), w.app, w.tenant, func(tx pgx.Tx) error {
			_, live, err := Find(ctx, tx, w.guest, c.types)
			if live != c.live {
				t.Errorf("%v: live %v, want %v", c.types, live, c.live)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if n := sent.Statements(); n != c.statements {
			t.Errorf("%v: %d statements, want %d: %+v", c.types, n, c.statements, sent.Trips())
		}
	}
}

// Every read of records is on records_list_requester, with the tenant, the
// type and the requester fixed by the index condition.
func testPlan(t *testing.T, e env) {
	w := e.world(t)
	own := w.raise(t, ticket{key: incident})
	for _, key := range exposed() {
		// 4,000 tickets a type, 4 of them raised by staff for the guest.
		mustExec(t, w.super, `INSERT INTO records
			(tenant_id, id, entity_definition_id, version, schema_version, number, state, requester_id, created_by, updated_at)
			SELECT $1, gen_random_uuid(), $2, 1, 1, 'P-' || g, 'open', CASE WHEN g % 1000 = 0 THEN $3::uuid ELSE gen_random_uuid() END,
			       $4, now() - g * interval '1 minute'
			FROM generate_series(1, 4000) g`, w.tenant, w.types[key], w.guest, w.staff)
	}
	mustExec(t, w.super, "ANALYZE records, entity_definitions, entity_definition_versions")
	w.wantFound(t, own)
	explain := func(tx pgx.Tx, options string) string {
		rows, err := tx.Query(context.Background(), "EXPLAIN ("+options+") "+findSQL, w.tenant, w.guest, exposed())
		if err != nil {
			t.Fatal(err)
		}
		lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(lines, "\n")
	}
	if err := tenancy.InTenantTx(context.Background(), w.app, w.tenant, func(tx pgx.Tx) error {
		if _, err := tx.Exec(context.Background(), "SET LOCAL enable_seqscan = off"); err != nil {
			return err
		}
		t.Logf("plan:\n%s", explain(tx, "ANALYZE, BUFFERS, TIMING OFF, SUMMARY OFF"))
		var plan []struct{ Plan planNode }
		if err := json.Unmarshal([]byte(explain(tx, "FORMAT JSON")), &plan); err != nil {
			return err
		}
		scans := 0
		for _, n := range plan[0].Plan.all() {
			if n.Relation != "records" && !strings.HasPrefix(n.Index, "records_") {
				continue
			}
			if n.Type == "Bitmap Heap Scan" {
				continue // its Bitmap Index Scan is a node of its own
			}
			scans++
			if n.Index != "records_list_requester" {
				t.Errorf("records is read through %q by a %s", n.Index, n.Type)
			}
			for _, column := range []string{"tenant_id =", "entity_definition_id =", "requester_id ="} {
				if !strings.Contains(n.Cond, column) {
					t.Errorf("index condition %q does not fix %s", n.Cond, column)
				}
			}
		}
		if scans != 1 {
			t.Errorf("%d reads of records in the plan, want 1", scans)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

type planNode struct {
	Type     string     `json:"Node Type"`
	Relation string     `json:"Relation Name"`
	Index    string     `json:"Index Name"`
	Cond     string     `json:"Index Cond"`
	Plans    []planNode `json:"Plans"`
}

func (n planNode) all() []planNode {
	out := []planNode{n}
	for _, k := range n.Plans {
		out = append(out, k.all()...)
	}
	return out
}

func testFailsClosed(t *testing.T, e env) {
	wantErr := func(t *testing.T, got Ticket, live bool, err error) {
		t.Helper()
		if err == nil || live || got != (Ticket{}) {
			t.Errorf("Find = %+v, live %v, %v; want an error and nothing else", got, live, err)
		}
	}
	for name, second := range map[string]ticket{
		"two live tickets of one type":  {key: incident},
		"two live tickets of two types": {key: complaint},
		"the second one finished":       {key: incident, days: 31},
		"finished, of another type":     {key: hardware, days: 31},
	} {
		t.Run(name, func(t *testing.T) {
			w := e.world(t)
			w.raise(t, ticket{key: incident})
			w.raise(t, second)
			got, live, err := find(t, w.app, w.tenant, w.guest, exposed())
			wantErr(t, got, live, err)
		})
	}
	t.Run("both finished", func(t *testing.T) {
		w := e.world(t)
		w.raise(t, ticket{key: incident, days: 31})
		w.raise(t, ticket{key: incident, days: 40})
		got, live, err := find(t, w.app, w.tenant, w.guest, exposed())
		wantErr(t, got, live, err)
	})
	t.Run("cancelled context", func(t *testing.T) {
		w := e.world(t)
		w.raise(t, ticket{key: incident})
		_ = tenancy.InTenantTx(context.Background(), w.app, w.tenant, func(tx pgx.Tx) error {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			got, live, err := Find(ctx, tx, w.guest, exposed())
			wantErr(t, got, live, err)
			if !errors.Is(err, context.Canceled) {
				t.Errorf("err = %v, want it to wrap context.Canceled", err)
			}
			return err
		})
	})
	t.Run("no tenant on the transaction", func(t *testing.T) {
		w := e.world(t)
		_ = pgx.BeginFunc(context.Background(), w.super, func(tx pgx.Tx) error {
			got, live, err := Find(context.Background(), tx, w.guest, exposed())
			wantErr(t, got, live, err)
			if !errors.Is(err, tenancy.ErrNoTenant) {
				t.Errorf("err = %v, want tenancy.ErrNoTenant", err)
			}
			return err
		})
	})
}
