//go:build integration

// TICK-1836 (ADR-017-E5 E5-1, E5-2): a company sign-in saves the address the
// person uses now. internal/server has the switches of E5-2 over HTTP, and
// internal/db/dbtest what nava_portal may update (E5-3).

package portal

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/portal/oidc/oidctest"
)

const addressChanged = `"msg":"outside user address changed"`

// ownConnection connects a fake company as tenant A's own sign-in.
func (e *env) ownConnection(t *testing.T, admits bool) (*oidctest.Company, uuid.UUID) {
	t.Helper()
	c := oidctest.New(t)
	id := e.connect(t, e.a, c.Issuer, conn{admits: admits})
	e.reach(t, "", c)
	return c, id
}

// anaAt are Ana's claims with another address.
func anaAt(address string) map[string]any { return anaClaims(map[string]any{"email": address}) }

const savedSQL = `SELECT p.email || ' ' || i.email_domain || ' ' || i.state
	FROM external_identity i JOIN principals p ON p.tenant_id = i.tenant_id AND p.id = i.principal_id
	WHERE i.connection_id = $1 AND i.subject = 'ana-1'`

func (e *env) wantSaved(t *testing.T, name string, connection uuid.UUID, want string) {
	t.Helper()
	if got := scalar[string](t, e, savedSQL, connection); got != want {
		t.Errorf("%s: saved %q, want %q", name, got, want)
	}
}

// writes changes when either of Ana's two rows is written, even with the same
// values.
func (e *env) writes(t *testing.T, connection uuid.UUID) string {
	t.Helper()
	return scalar[string](t, e, `SELECT p.xmin::text || ' ' || i.xmin::text
		FROM external_identity i JOIN principals p ON p.tenant_id = i.tenant_id AND p.id = i.principal_id
		WHERE i.connection_id = $1 AND i.subject = 'ana-1'`, connection)
}

// CI-X30 (E5-1): the address and its domain are replaced together, for this
// person at this connection only, and nothing else of them changes.
//
// covers: finishPortalCompanySignIn 302
func TestSignInSavesTheAddress(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, oidcClosed)
	e.settings(t, e.b, oidcClosed)
	c := oidctest.New(t)
	id, atB := e.connect(t, e.a, c.Issuer, conn{admits: true}), e.connect(t, e.b, c.Issuer, conn{admits: true})
	other := oidctest.New(t)
	second := e.connect(t, e.a, other.Issuer, conn{admits: true})
	e.reach(t, "", c, other)
	const old = "ana@old.example old.example active"
	wantRedirect(t, "first", e.throughCompany(t, &browser{}, hostA, id, c, anaAt("ana@old.example")), pageDone)
	wantRedirect(t, "at B", e.throughCompany(t, &browser{}, hostB, atB, c, anaAt("ana@old.example")), pageDone)
	wantRedirect(t, "at another company", e.throughCompany(t, &browser{}, hostA, second, other, anaAt("ana@old.example")), pageDone)

	// The same address, however it is written, writes neither row.
	before, from := e.writes(t, id), len(e.log.String())
	wantRedirect(t, "the same address", e.throughCompany(t, &browser{}, hostA, id, c, anaAt("Ana@OLD.example")), pageDone)
	if after := e.writes(t, id); after != before {
		t.Errorf("an unchanged address wrote a row: xmin %s, before %s", after, before)
	}
	if strings.Contains(e.log.String()[from:], addressChanged) {
		t.Error("an unchanged address is logged as changed")
	}

	const rest = `SELECT concat_ws(' ', i.id, i.principal_id, i.customer_id, i.state, i.subject, i.connection_id, i.created_at, p.enabled, p.kind, p.display_name)
		FROM external_identity i JOIN principals p ON p.tenant_id = i.tenant_id AND p.id = i.principal_id WHERE i.connection_id = $1`
	same, from := scalar[string](t, e, rest, id), len(e.log.String())
	wantRedirect(t, "another domain", e.throughCompany(t, &browser{}, hostA, id, c, anaAt("ana@new.example")), pageDone)
	e.wantSaved(t, "another domain", id, "ana@new.example new.example active")
	if after := scalar[string](t, e, rest, id); after != same {
		t.Errorf("the rest of the person changed:\n%s\nbefore\n%s", after, same)
	}
	e.wantSaved(t, "the same subject at tenant B", atB, old)
	e.wantSaved(t, "the same subject at another connection", second, old)

	log := e.log.String()[from:]
	who := scalar[uuid.UUID](t, e, "SELECT principal_id FROM external_identity WHERE connection_id = $1", id)
	line := addressChanged + `,"tenant_id":"` + e.a.String() + `","connection_id":"` + id.String() + `","principal_id":"` + who.String() + `"}`
	if strings.Count(log, line) != 1 {
		t.Errorf("want once: %s\nin\n%s", line, log)
	}
	for _, secret := range []string{"old.example", "new.example", "ana@", "ana-1"} {
		if strings.Contains(log, secret) {
			t.Errorf("the log holds %q", secret)
		}
	}

	wantRedirect(t, "another name at that domain", e.throughCompany(t, &browser{}, hostA, id, c, anaAt("ana.lee@new.example")), pageDone)
	e.wantSaved(t, "another name at that domain", id, "ana.lee@new.example new.example active")
	if n := e.count(t, "external_identity", e.a); n != 2 {
		t.Errorf("%d people at A, want 2", n)
	}
}

// CI-X30 (E5-1): an administrator approves the address in use now.
func TestSignInSavesTheAddressOfAPendingPerson(t *testing.T) {
	e := newEnv(t)
	e.settings(t, e.a, oidcApproval)
	c, id := e.ownConnection(t, false)
	wantRedirect(t, "first", e.throughCompany(t, &browser{}, hostA, id, c, anaAt("ana@old.example")), pagePending)
	wantRedirect(t, "second", e.throughCompany(t, &browser{}, hostA, id, c, anaAt("ana@new.example")), pagePending)
	e.wantSaved(t, "pending", id, "ana@new.example new.example pending")
	if n := e.count(t, "external_session", e.a); n != 0 {
		t.Errorf("a pending person has %d sessions", n)
	}
}

// CI-X30 (E5-1, D11): a refused sign-in writes nothing, whatever address it
// brings.
func TestRefusedSignInKeepsTheAddress(t *testing.T) {
	e := newEnv(t)
	c, id := e.ownConnection(t, true)
	e.settings(t, e.a, `{"enabled": true, "methods": {"oidc": true}, "blocked_domains": ["blocked.example"]}`)
	wantRedirect(t, "first", e.throughCompany(t, &browser{}, hostA, id, c, anaAt("ana@old.example")), pageDone)
	before := e.writes(t, id)
	e.refused(t, "a blocked domain", reasonDomain, func() *httptest.ResponseRecorder {
		return e.throughCompany(t, &browser{}, hostA, id, c, anaAt("ana@blocked.example"))
	})

	// The consent text changes while she is at the company.
	b := &browser{}
	q := c.Approve(t, e.begin(t, b, hostA, id), anaAt("ana@new.example"))
	e.settings(t, e.a, oidcConsent)
	e.refused(t, "an old consent version", reasonConsent, func() *httptest.ResponseRecorder { return e.back(t, b, hostA, id, q) })
	if after := e.writes(t, id); after != before {
		t.Errorf("a refused sign-in wrote a row: xmin %s, before %s", after, before)
	}
}

// CI-X30 (E5-1): an UPDATE that row-level security leaves without a row is no
// error in PostgreSQL. It must not give a session under the old domain.
//
// covers: finishPortalCompanySignIn 500
func TestAddressThatCannotBeSavedFailsTheSignIn(t *testing.T) {
	for policy, table := range map[string]string{
		"principals_external_address_update": "principals",
		"external_identity_address_update":   "external_identity",
	} {
		t.Run(policy, func(t *testing.T) {
			e := newEnv(t)
			e.settings(t, e.a, oidcClosed)
			c, id := e.ownConnection(t, true)
			wantRedirect(t, "first", e.throughCompany(t, &browser{}, hostA, id, c, anaAt("ana@old.example")), pageDone)
			e.exec(t, "DROP POLICY "+policy+" ON "+table)
			before, b := e.people(t), &browser{}
			if w := e.throughCompany(t, b, hostA, id, c, anaAt("ana@new.example")); w.Code != http.StatusInternalServerError {
				t.Errorf("a changed address = %d to %q, want 500", w.Code, w.Header().Get("Location"))
			}
			if b.session() != "" {
				t.Error("a failed sign-in set a session cookie")
			}
			if after := e.people(t); after != before {
				t.Errorf("a failed sign-in wrote:\n%s\nbefore\n%s", after, before)
			}
			// Nobody else notices.
			wantRedirect(t, "the same address", e.throughCompany(t, &browser{}, hostA, id, c, anaAt("ana@old.example")), pageDone)
		})
	}
}

// CI-X9 (E5-1): a sign-in with a new address at the same moment as a switch
// that ends access at its domain leaves no working session, whichever commits
// first.
func TestNewAddressRacingASwitch(t *testing.T) {
	for name, change := range map[string]string{
		"domain blocked": `UPDATE external_access_settings SET doc = doc || '{"blocked_domains": ["new.example"]}' WHERE tenant_id = $1`,
		"company off":    "UPDATE external_customer SET enabled = false WHERE tenant_id = $1",
	} {
		t.Run(name, func(t *testing.T) {
			for _, switchFirst := range []bool{true, false} {
				e := newEnv(t)
				e.settings(t, e.a, oidcClosed)
				e.customer(t, e.a, "new.example")
				c, id := e.ownConnection(t, true)
				first, b := &browser{}, &browser{}
				wantRedirect(t, "before", e.throughCompany(t, first, hostA, id, c, anaAt("ana@old.example")), pageDone)
				q := c.Approve(t, e.begin(t, b, hostA, id), anaAt("ana@new.example"))
				callback := func() *httptest.ResponseRecorder { return e.back(t, b, hostA, id, q) }
				if switchFirst {
					wantRedirect(t, "the switch first", e.whileHeld(t, e.a, change, []any{e.a}, callback), pageFailed)
					if b.session() != "" {
						t.Error("the switch first: a session")
					}
					continue
				}
				wantRedirect(t, "the sign-in first", e.switchDuring(t, change, callback), pageDone)
				for who, b := range map[string]*browser{"the browser she just used": b, "her other browser": first} {
					if e.sessionWorks(t, b, hostA) {
						t.Errorf("the sign-in first: %s still works", who)
					}
				}
			}
		})
	}
}

// switchDuring stops signIn at Ana's identity row, when it holds the tenant's
// lock already, starts an administrator's change, which then waits for that
// lock, and lets both go.
func (e *env) switchDuring(t *testing.T, change string, signIn func() *httptest.ResponseRecorder) *httptest.ResponseRecorder {
	t.Helper()
	connect := func() *pgx.Conn {
		conn, err := pgx.ConnectConfig(t.Context(), e.as(""))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close(context.Background()) })
		if _, err := conn.Exec(t.Context(), "SET session_replication_role = replica"); err != nil {
			t.Fatal(err)
		}
		return conn
	}
	stopper, admin := connect(), connect()
	stop, err := stopper.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stop.Exec(t.Context(), "SELECT 1 FROM external_identity WHERE tenant_id = $1 FOR UPDATE", e.a); err != nil {
		t.Fatal(err)
	}
	signedIn, changed := make(chan *httptest.ResponseRecorder, 1), make(chan error, 1)
	go func() { signedIn <- signIn() }()
	eventually(t, "the sign-in waiting for the row", func() bool {
		return scalar[bool](t, e, "SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE $1::int = ANY (pg_blocking_pids(pid)))", int64(stopper.PgConn().PID()))
	})
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 20*time.Second)
		defer cancel()
		changed <- pgx.BeginFunc(ctx, admin, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('external_access:' || $1::text, 0))", e.a.String()); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, change, e.a)
			return err
		})
	}()
	eventually(t, "the administrator waiting for the sign-in", func() bool {
		return scalar[bool](t, e, "SELECT cardinality(pg_blocking_pids($1::int)) > 0", int64(admin.PgConn().PID()))
	})
	if err := stop.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	w := <-signedIn
	if err := <-changed; err != nil {
		t.Fatal(err)
	}
	return w
}
