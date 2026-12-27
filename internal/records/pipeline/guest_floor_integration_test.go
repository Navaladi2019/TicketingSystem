//go:build integration

// The guest's floor against a real PostgreSQL (ADR-017-E4 E4-1; TICK-1724,
// CI-X29): the callers built without a session, two tenants, and the plan.

package pipeline_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

const everyoneReads = `{"not":{"cmp":{"column":"state","op":"in","values":[]}}}`

// addPerson inserts an outside user with one identity per method and state,
// each "method state".
func addPerson(t *testing.T, e env, tenant, id uuid.UUID, identities ...string) {
	t.Helper()
	mustExec(t, e.super, `INSERT INTO principals (tenant_id, id, kind, enabled, synced_at) VALUES ($1, $2, 'external', true, now())`, tenant, id)
	for _, x := range identities {
		method, state, _ := strings.Cut(x, " ")
		mustExec(t, e.super, `INSERT INTO external_identity (tenant_id, id, principal_id, method, subject, state) VALUES ($1, $2, $3, $4, $5, $6)`,
			tenant, uuid.New(), id, method, uuid.NewString(), state)
	}
}

// raisedBy makes who both creator and requester of the records, past the audit
// commit check, as setRequester does the requester alone.
func raisedBy(t *testing.T, e env, tenant, who uuid.UUID, records ...uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	setRequester(t, e, tenant, who, records...)
	if err := pgx.BeginFunc(ctx, e.super, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL session_replication_role = replica"); err != nil {
			return err
		}
		for _, id := range records {
			if _, err := tx.Exec(ctx, `UPDATE records SET created_by = $3 WHERE tenant_id = $1 AND id = $2`, tenant, id, who); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func principalOf(t *testing.T, pool *pgxpool.Pool, tenant, id uuid.UUID) (p identity.Principal, found bool) {
	t.Helper()
	if err := tenancy.InTenantTx(context.Background(), pool, tenant, func(tx pgx.Tx) (err error) {
		p, found, err = authz.PrincipalOf(context.Background(), tx, id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return p, found
}

// PrincipalOf reads the method for every role that builds a caller, whatever
// the identity's state. No identity, or identities that disagree, leave it
// empty. Another tenant's person is not found, and the same id in both tenants
// has each tenant's own method.
func TestPrincipalOfReadsTheSignInMethod(t *testing.T) {
	e := migrated(t)
	a, b := seedACLWorld(t, e), seedACLWorld(t, e)
	foreign, both := uuid.New(), uuid.New()
	addPerson(t, e, b.f.id, foreign, "email active")
	addPerson(t, e, a.f.id, both, "guest active")
	addPerson(t, e, b.f.id, both, "email active")
	people := map[uuid.UUID]string{both: "guest"}
	for _, c := range []struct {
		want       string
		identities []string
	}{
		{"email", []string{"email active"}}, {"email", []string{"email retired"}}, {"email", []string{"email pending"}},
		{"guest", []string{"guest unused"}}, {"guest", []string{"guest retired"}},
		{"email", []string{"email active", "email retired"}},
		{"", nil}, {"", []string{"email active", "guest active"}}, {"", []string{"guest retired", "email active"}},
	} {
		id := uuid.New()
		addPerson(t, e, a.f.id, id, c.identities...)
		people[id] = c.want
	}
	for role, pool := range map[string]*pgxpool.Pool{"nava_app": e.app, "nava_worker": newWorker(t, e).pool} {
		for id, want := range people {
			if p, found := principalOf(t, pool, a.f.id, id); !found || p.ExternalMethod != want {
				t.Errorf("%s: method %q, found %v; want %q", role, p.ExternalMethod, found, want)
			}
		}
		if p, found := principalOf(t, pool, a.f.id, foreign); found {
			t.Errorf("%s: tenant B's person found from tenant A: %+v", role, p)
		}
		if p, _ := principalOf(t, pool, a.f.id, a.u1); p.ExternalMethod != "" {
			t.Errorf("%s: a staff member has method %q", role, p.ExternalMethod)
		}
	}
}

// CI-X29, no session: the workflow step, as nava_worker, says yes for a
// customer on a ticket staff raised, and for a guest only on the one they
// raised. A person whose method cannot be told is judged as a guest.
func TestPolicyRefKeepsTheGuestFloor(t *testing.T) {
	e := migrated(t)
	refMetrics()
	w := seedACLWorld(t, e)
	publishDoc(t, e, w.f.id, onePolicy(everyoneReads))
	for i, c := range []struct {
		name       string
		identities []string
		named      bool // the answer on a ticket staff raised
	}{
		{"customer", []string{"email active"}, true},
		{"guest", []string{"guest active"}, false},
		{"no identity", nil, false},
		{"identities that disagree", []string{"email active", "guest active"}, false},
	} {
		x, raised, named := uuid.New(), w.records[2*i], w.records[2*i+1]
		addPerson(t, e, w.f.id, x, c.identities...)
		raisedBy(t, e, w.f.id, x, raised)
		setRequester(t, e, w.f.id, x, named)
		for _, op := range []string{authz.OpRead, authz.OpWrite} {
			for record, want := range map[uuid.UUID]bool{raised: true, named: c.named} {
				if got, _, err := testRef(t, e, w.f.id, record, op); err != nil || got != want {
					t.Errorf("%s, %s, raised by them %v: %v, %v; want %v", c.name, op, record == raised, got, err, want)
				}
			}
		}
	}
}

// The guest's list and count, SQL against Allows, over every kind of rule, and
// from tenant A over tenant B's tickets of the same person id.
func TestGuestListsOnlyWhatTheyRaised(t *testing.T) {
	e := migrated(t)
	ctx := context.Background()
	a, b := seedACLWorld(t, e), seedACLWorld(t, e)
	x := uuid.New()
	for _, w := range []aclWorld{a, b} {
		addPerson(t, e, w.f.id, x, "guest active")
		raisedBy(t, e, w.f.id, x, w.records[0])
		setRequester(t, e, w.f.id, x, w.records[1], w.records[len(w.records)/2], w.sameUUIDGroupShare)
	}
	guest, _ := principalOf(t, e.app, a.f.id, x)
	defs := map[uuid.UUID]uuid.UUID{}
	for _, w := range []aclWorld{a, b} {
		var def uuid.UUID
		if err := e.super.QueryRow(ctx, `SELECT id FROM entity_definitions WHERE tenant_id = $1 AND key = $2`, w.f.id, aclKey).Scan(&def); err != nil {
			t.Fatal(err)
		}
		defs[w.f.id] = def
	}
	seen := 0
	inTx(t, e, a.f.id, func(tx pgx.Tx) error {
		for name, pol := range floorPolicies(t, a, x) {
			ids, total, _, err := listOf(ctx, tx, a.f.id, defs[a.f.id], pol, guest)
			if err != nil {
				return err
			}
			if total != int64(len(ids)) || len(ids) > 1 || (len(ids) == 1 && ids[0] != a.records[0]) {
				t.Errorf("%s: lists %v, total %d; want at most %s", name, ids, total, a.records[0])
			}
			seen += len(ids)
			for _, id := range a.records {
				rec, err := pipeline.Get(ctx, tx, a.f.id, id)
				if err != nil {
					return err
				}
				row, err := pipeline.RowOf(ctx, tx, guest, rec)
				if err != nil {
					return err
				}
				bound, err := authz.ResolveUnder(ctx, tx, pol, guest, row)
				if err != nil {
					return err
				}
				if _, _, ok := authz.Allows(bound, guest, authz.OpRead, row); ok != (len(ids) == 1 && ids[0] == id) {
					t.Errorf("%s: record %s opens %v, the list holds %v", name, id, ok, ids)
				}
			}
			foreign, total, _, err := listOf(ctx, tx, b.f.id, defs[b.f.id], pol, guest)
			if err != nil {
				return err
			}
			if len(foreign) != 0 || total != 0 {
				t.Errorf("%s: tenant A's guest lists %v of tenant B, total %d", name, foreign, total)
			}
		}
		return nil
	})
	if seen == 0 {
		t.Fatal("the guest reads nothing under any policy")
	}
}

// Cost: the guest's page and count still go through records_list_requester,
// with created_by a filter on it. No timing.
func TestGuestListUsesTheRequesterIndex(t *testing.T) {
	e := migrated(t)
	ctx := context.Background()
	w := seedACLWorld(t, e)
	x := uuid.New()
	addPerson(t, e, w.f.id, x, "guest active")
	raisedBy(t, e, w.f.id, x, w.records[0])
	// 5,000 more tickets, 5 of them staff's in the guest's name.
	if err := pgx.BeginFunc(ctx, e.super, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL session_replication_role = replica"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO records (tenant_id, id, entity_definition_id, version, schema_version, number, state, requester_id, created_by, created_at, updated_at, data)
			SELECT $1, gen_random_uuid(), d.id, 1, 1, 'GST-' || g, 'open', CASE WHEN g % 1000 = 0 THEN $3::uuid ELSE $4::uuid END, $4::uuid,
			       now() - g * interval '1 second', now() - g * interval '1 second', '{}'
			FROM entity_definitions d, generate_series(1, 5000) g WHERE d.tenant_id = $1 AND d.key = $2`, w.f.id, aclKey, x, w.u1)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	mustExec(t, e.super, `ANALYZE records`)
	guest, _ := principalOf(t, e.app, w.f.id, x)
	inTx(t, e, w.f.id, func(tx pgx.Tx) error {
		def, err := pipeline.DefinitionID(ctx, tx, w.f.id, aclKey)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SET LOCAL enable_seqscan = off"); err != nil {
			return err
		}
		ids, total, lr, err := listOf(ctx, tx, w.f.id, def, underDoc(t, everyoneReads), guest)
		if err != nil {
			return err
		}
		if len(ids) != 1 || total != 1 {
			t.Errorf("lists %v, total %d, want the guest's one ticket", ids, total)
		}
		q := floorQuery(w.f.id, def, lr)
		page, args, err := pipeline.PageStatement(q)
		if err != nil {
			return err
		}
		for what, st := range map[string]struct {
			sql  string
			args []any
		}{"page": {page, args}, "count": {pipeline.CountStatement(q), append([]any{w.f.id, def}, lr.Args...)}} {
			var plan string
			if err := tx.QueryRow(ctx, "EXPLAIN (FORMAT JSON) "+st.sql, st.args...).Scan(&plan); err != nil {
				return err
			}
			if got := recordScans(t, plan); len(got) != 1 || got[0] != "records_list_requester" {
				t.Errorf("%s reads records through %v, want records_list_requester:\n%s", what, got, plan)
			}
		}
		return nil
	})
}
