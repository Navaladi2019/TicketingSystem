//go:build integration

package dbtest

import (
	"context"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
	"github.com/Navaladi2019/TicketingSystem/internal/db/migrate"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/portalsession"
	"github.com/Navaladi2019/TicketingSystem/internal/portalcookie"
)

// TICK-1918 (ADR-017-A1): the one-time correction of people a removed domain
// left with a wrong company.

const (
	removedDomainMigration = "20261228141500_external_identity_removed_domain.sql"

	removedDomainForced = `SELECT string_agg(relname, ',' ORDER BY relname) FROM pg_class
		WHERE relname IN ('external_customer_domain', 'external_identity', 'external_invitation', 'principals')
		  AND relkind = 'r' AND relrowsecurity AND relforcerowsecurity`
	removedDomainAllForced = "external_customer_domain,external_identity,external_invitation,principals"
)

// leftPerson is one outside user as the code before TICK-1918 left them. The
// subject is the address for the email method and an opaque id for oidc.
type leftPerson struct {
	who, tenant, method, address, domain string
	company                              string // acme, globex or "" for none
	want                                 string // after the migration
}

// leftPeople: in each tenant Acme still has kept.test and has lost lost.test,
// which Globex has in tenant B only.
func leftPeople() []leftPerson {
	return []leftPerson{
		{"lost domain", tenantA, "email", "p@lost.test", "lost.test", "acme", ""},
		{"lost domain, tenant B", tenantB, "email", "p@lost.test", "lost.test", "acme", ""},
		{"lost domain, through the connection", tenantA, "oidc", "Q@Lost.test", "lost.test", "acme", ""},
		{"withdrawn invitation", tenantA, "email", "withdrawn@lost.test", "lost.test", "acme", ""},
		{"expired unused invitation", tenantA, "email", "expired@lost.test", "lost.test", "acme", ""},
		{"invitation to another company", tenantA, "email", "elsewhere@lost.test", "lost.test", "acme", ""},
		{"invitation to no company", tenantA, "email", "nowhere@lost.test", "lost.test", "acme", ""},
		{"invitation in the other tenant", tenantB, "email", "live@lost.test", "lost.test", "acme", ""},
		{"live invitation", tenantA, "email", "live@lost.test", "lost.test", "acme", "acme"},
		{"used invitation", tenantA, "email", "used@lost.test", "lost.test", "acme", "acme"},
		{"live invitation, through the connection", tenantA, "oidc", "Company@Lost.test", "lost.test", "acme", "acme"},
		{"kept domain", tenantA, "email", "p@kept.test", "kept.test", "acme", "acme"},
		{"kept domain, tenant B", tenantB, "email", "p@kept.test", "kept.test", "acme", "acme"},
		{"no domain on record", tenantA, "email", "nodomain", "", "acme", "acme"},
		{"another company that has the domain", tenantB, "email", "g@lost.test", "lost.test", "globex", "globex"},
		{"no company", tenantA, "email", "none@lost.test", "lost.test", "", ""},
	}
}

func seedLeftPeople(t *testing.T, super *pgx.Conn) {
	t.Helper()
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	exec(t, super, "SET session_replication_role = replica") // no audit entries for bare rows
	defer exec(t, super, "RESET session_replication_role")
	const id = "md5($1::text || $2::text)::uuid"
	for _, tenant := range []string{tenantA, tenantB} {
		for _, c := range []string{"acme", "globex"} {
			exec(t, super, "INSERT INTO external_customer (tenant_id, id, name) VALUES ($1::uuid, "+id+", $2)", tenant, c)
		}
		exec(t, super, "INSERT INTO external_customer_domain (tenant_id, customer_id, domain) VALUES ($1::uuid, "+id+", 'kept.test')", tenant, "acme")
		exec(t, super, `INSERT INTO external_connection (tenant_id, id, customer_id, label, issuer, client_id)
			VALUES ($1::uuid, $1::uuid, `+id+`, 'Acme staff', 'https://idp.acme.test', 'nava')`, tenant, "acme")
	}
	exec(t, super, "INSERT INTO external_customer_domain (tenant_id, customer_id, domain) VALUES ($1::uuid, "+id+", 'lost.test')", tenantB, "globex")
	for _, v := range []struct{ email, company, expires, used, withdrawn string }{
		{"withdrawn@lost.test", "acme", "7 days", "", "-1 hour"},
		{"expired@lost.test", "acme", "-1 hour", "", ""},
		{"elsewhere@lost.test", "globex", "7 days", "", ""},
		{"nowhere@lost.test", "", "7 days", "", ""},
		{"live@lost.test", "acme", "7 days", "", ""},
		{"used@lost.test", "acme", "-1 hour", "-2 hours", ""},
		{"company@lost.test", "acme", "7 days", "", ""},
	} {
		exec(t, super, `INSERT INTO external_invitation (tenant_id, id, email, customer_id, expires_at, used_at, withdrawn_at)
			VALUES ($1::uuid, gen_random_uuid(), $3, CASE WHEN $2::text <> '' THEN `+id+` END,
				now() + $4::text::interval, now() + NULLIF($5::text, '')::interval, now() + NULLIF($6::text, '')::interval)`,
			tenantA, v.company, v.email, v.expires, v.used, v.withdrawn)
	}
	for _, p := range leftPeople() {
		exec(t, super, "INSERT INTO principals (tenant_id, id, kind, email, enabled, synced_at) VALUES ($1::uuid, "+id+", 'external', $3, true, now())", p.tenant, p.who, p.address)
		exec(t, super, `INSERT INTO external_identity (tenant_id, id, principal_id, method, connection_id, subject, customer_id, email_domain, state)
			VALUES ($1::uuid, `+id+`, `+id+`, $3::text, CASE WHEN $3::text = 'oidc' THEN $1::uuid END,
				CASE WHEN $3::text = 'oidc' THEN 'sub-' || $2::text ELSE $4::text END,
				CASE WHEN $6::text <> '' THEN md5($1::text || $6::text)::uuid END, NULLIF($5::text, ''), 'pending')`,
			p.tenant, p.who, p.method, p.address, p.domain, p.company)
	}
}

// wantLeft checks every seeded person's company, before or after.
func wantLeft(t *testing.T, super *pgx.Conn, when string, company func(leftPerson) string) {
	t.Helper()
	for _, p := range leftPeople() {
		got := queryString(t, super, `SELECT coalesce((SELECT name FROM external_customer c WHERE c.tenant_id = i.tenant_id AND c.id = i.customer_id), '') || ' ' || i.state
			FROM external_identity i WHERE i.tenant_id = $1::uuid AND i.id = md5($1::text || $2::text)::uuid`, p.tenant, p.who)
		if want := company(p) + " pending"; got != want {
			t.Errorf("%s: %s: company and state %q, want %q", when, p.who, got, want)
		}
	}
	if got := queryString(t, super, removedDomainForced); got != removedDomainAllForced {
		t.Errorf("%s: tables under forced RLS: %s, want all of %s", when, got, removedDomainAllForced)
	}
}

func leftBefore(p leftPerson) string { return p.company }
func leftAfter(p leftPerson) string  { return p.want }

func removedDomainRecorded(t *testing.T, super *pgx.Conn) bool {
	t.Helper()
	version, _, _ := strings.Cut(removedDomainMigration, "_")
	return queryBool(t, super, "SELECT EXISTS (SELECT 1 FROM goose_db_version WHERE version_id = $1::text::bigint)", version)
}

// removedDomainDown takes the migration back; it changes no data.
func removedDomainDown(t *testing.T, m *grants.Manifest, super *pgx.Conn) {
	t.Helper()
	p, err := goose.NewProvider(goose.DialectPostgres, openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase)), migrationsThrough(t, removedDomainMigration),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Down(context.Background()); err != nil {
		t.Fatalf("down: %v", err)
	}
	if removedDomainRecorded(t, super) {
		t.Error("control: down did not take back the migration")
	}
}

// The affected people of both tenants are cleared, everyone else keeps their
// company, the notice gives the number, and the schema is as before. Down
// changes nobody.
func TestTICK1918ClearsPeopleOfRemovedDomains(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, removedDomainMigration)); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	seedLeftPeople(t, super)
	wantLeft(t, super, "before", leftBefore)
	old := publicSchema(t, super)

	var notices []string
	cfg := roleConfig(t, m.Owner(), m.PlatformDatabase)
	cfg.OnNotice = func(_ *pgconn.PgConn, n *pgconn.Notice) { notices = append(notices, n.Message) }
	log, _ := newLog()
	if _, err := migrate.Up(t.Context(), cfg, migrationsThrough(t, removedDomainMigration), log, migrate.Options{LockRetrySeconds: 1}); err != nil {
		t.Fatalf("up: %v", err)
	}
	wantLeft(t, super, "up", leftAfter)
	cleared := 0
	for _, p := range leftPeople() {
		if p.company != p.want {
			cleared++
		}
	}
	if want := fmt.Sprintf("external_identity: %d rows no longer name a company that lost their domain", cleared); !slices.Contains(notices, want) {
		t.Errorf("notices %q, want %q", notices, want)
	}
	if got := publicSchema(t, super); !slices.Equal(got, old) {
		t.Errorf("schema after up:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(old, "\n"))
	}

	removedDomainDown(t, m, super)
	wantLeft(t, super, "down", leftAfter)
	if _, err := migrateFS(t, m, db.Migrations()); err != nil {
		t.Fatalf("up again: %v", err)
	}
	wantLeft(t, super, "up again", leftAfter)
}

// The guard, as nava_migrator, whom forced row-level security binds: with FORCE
// left on any of the four tables, or on all, the migration fails, names them
// and changes nothing.
func TestTICK1918StopsWhenRowsAreHidden(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, removedDomainMigration)); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	seedLeftPeople(t, super)
	whole, err := fs.ReadFile(db.Migrations(), removedDomainMigration)
	if err != nil {
		t.Fatal(err)
	}
	all := strings.Split(removedDomainAllForced, ",")
	cases := [][]string{all}
	for _, table := range all {
		cases = append(cases, []string{table})
	}
	for _, hidden := range cases {
		names := strings.Join(hidden, ", ")
		body := string(whole)
		for _, table := range hidden {
			lift := "ALTER TABLE " + table + " NO FORCE ROW LEVEL SECURITY;\n"
			if strings.Count(body, lift) != 1 {
				t.Fatalf("the migration does not lift FORCE on %s once", table)
			}
			body = strings.Replace(body, lift, "", 1)
		}
		fsys, ok := migrationsThrough(t, removedDomainMigration).(fstest.MapFS)
		if !ok {
			t.Fatal("migrationsThrough is not a MapFS")
		}
		fsys[removedDomainMigration] = &fstest.MapFile{Data: []byte(body)}
		if err := migrateOnlyFS(t, m, fsys); err == nil || !strings.Contains(err.Error(), "row-level security hides rows of "+names+" from this migration") {
			t.Errorf("FORCE left on %s: %v, want the migration stopped, naming them", names, err)
		}
		if removedDomainRecorded(t, super) {
			t.Fatalf("FORCE left on %s: the stopped migration is recorded", names)
		}
		wantLeft(t, super, "FORCE left on "+names, leftBefore)
	}
}

// The migration waits for a transaction that already has some of its tables,
// and a request arrives behind it. Neither may fail with a deadlock (40P01):
// the migrator tries again only after a lock_timeout.
func TestTICK1918NeverDeadlocksWithRequests(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, removedDomainMigration)); err != nil {
		t.Fatalf("migrate to the previous version: %v", err)
	}
	super := superNava(t)
	seedLeftPeople(t, super)

	// start runs the migration, trying again quickly. The channel gets its result.
	start := func(t *testing.T) <-chan error {
		cfg, fsys, done := roleConfig(t, m.Owner(), m.PlatformDatabase), migrationsThrough(t, removedDomainMigration), make(chan error, 1)
		log, _ := newLog()
		go func() {
			_, err := migrate.Up(t.Context(), cfg, fsys, log, migrate.Options{LockRetrySeconds: 1, DDLAttempts: 200, DDLBackoff: 20 * time.Millisecond, DDLMaxBackoff: 20 * time.Millisecond})
			done <- err
		}()
		return done
	}
	finish := func(t *testing.T, done <-chan error) {
		t.Helper()
		if err := <-done; err != nil {
			t.Fatalf("the migration: %v", err)
		}
		wantLeft(t, super, "up", leftAfter)
		removedDomainDown(t, m, super)
	}
	// until polls for a lock wait, which can be as short as 200 ms.
	until := func(t *testing.T, what, sql string, stop <-chan error) bool {
		t.Helper()
		for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			if queryBool(t, super, sql) {
				return true
			}
			if len(stop) > 0 {
				return false
			}
		}
		t.Fatalf("never saw %s", what)
		return false
	}
	const (
		waits = `SELECT EXISTS (SELECT 1 FROM pg_locks WHERE NOT granted AND mode = 'AccessExclusiveLock'
			AND relation = ANY(ARRAY['external_customer_domain', 'external_identity', 'external_invitation', 'principals']::regclass[]))`
		bothWait = waits + ` AND EXISTS (SELECT 1 FROM pg_locks WHERE NOT granted AND mode = 'AccessShareLock'
			AND relation = ANY(ARRAY['external_customer_domain', 'external_identity', 'external_invitation', 'principals']::regclass[]))`
	)

	t.Run("a second session check arrives", func(t *testing.T) {
		store := portalsession.PGStore{Pool: rolePool(t, "nava_app", 2)}
		check := func() error {
			_, _, _, err := store.Check(t.Context(), portalcookie.Token{TenantID: uuid.MustParse(tenantA)}, "help.portal.test")
			return err
		}
		if err := check(); err != nil {
			t.Fatalf("control: %v", err)
		}
		open := superNava(t)
		exec(t, open, "BEGIN")
		// The tables of an open check that the migration needs too.
		exec(t, open, "LOCK TABLE external_identity, principals, external_customer_domain IN ACCESS SHARE MODE")
		migrated := start(t)
		for queued := false; !queued; {
			until(t, "the migration waiting", waits, migrated)
			second := make(chan error, 1)
			go func() { second <- check() }()
			// A check that got through before the migration waited again proves nothing.
			if queued = until(t, "the second check waiting", bothWait, second); queued {
				exec(t, open, "COMMIT")
			}
			if err := <-second; err != nil {
				t.Errorf("the second session check: %v", err)
			}
		}
		finish(t, migrated)
	})

	// An administrator's domain removal takes the domains first, so here only
	// the short lock_timeout prevents the deadlock.
	t.Run("a domain removal goes on to the people", func(t *testing.T) {
		admin := superNava(t)
		exec(t, admin, "BEGIN")
		exec(t, admin, "LOCK TABLE external_customer_domain IN ROW EXCLUSIVE MODE")
		migrated := start(t)
		until(t, "the migration waiting", waits, migrated)
		if _, err := admin.Exec(t.Context(), "LOCK TABLE external_identity IN ROW EXCLUSIVE MODE"); err != nil {
			t.Errorf("the domain removal: %v", err)
		}
		exec(t, admin, "COMMIT")
		finish(t, migrated)
	})
}
