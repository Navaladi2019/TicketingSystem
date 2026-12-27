//go:build integration

// The own-tickets floor against a real PostgreSQL (ADR-017 D1, D8; TICK-1513,
// CI-X3): what an outside user reads, by every path that builds a caller, and
// that no write may assign a record to one.

package pipeline_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// addExternal inserts a customer (an outside user who signs in by emailed code)
// in tenant, and a membership of group when it is not nil: the row TICK-1534's
// constraint will refuse.
func addExternal(t *testing.T, e env, tenant, id uuid.UUID, group uuid.UUID) {
	t.Helper()
	mustExec(t, e.super, `INSERT INTO principals (tenant_id, id, kind, keycloak_user_id, email, enabled, synced_at)
		VALUES ($1, $2, 'external', NULL, $3, true, now())`, tenant, id, "x-"+id.String()+"@example.test")
	mustExec(t, e.super, `INSERT INTO external_identity (tenant_id, id, principal_id, method, subject, state)
		VALUES ($1, $2, $3, 'email', $4, 'active')`, tenant, uuid.New(), id, "x-"+id.String()+"@example.test")
	if group != uuid.Nil {
		mustExec(t, e.super, `INSERT INTO group_members (tenant_id, group_id, principal_id) VALUES ($1, $2, $3)`, tenant, group, id)
	}
}

func floorPolicies(t *testing.T, w aclWorld, x uuid.UUID) map[string]*authz.Policy {
	t.Helper()
	const everyone = `{"not":{"cmp":{"column":"state","op":"in","values":[]}}}`
	out := map[string]*authz.Policy{}
	for name, when := range map[string]string{
		"everyone":    everyone,
		"named":       `{"member_of":{"users":["` + x.String() + `"],"groups":[]}}`,
		"staff group": `{"member_of":{"users":[],"groups":["` + w.g1.String() + `"]}}`,
		"shared":      `{"shared":true}`,
		"under":       `{"under":{"of":"caller"}}`,
		"not under":   `{"not":{"under":{"of":"caller"}}}`,
		"assignee":    `{"cmp":{"column":"assignee_id","op":"eq","caller":"self"}}`,
		"any":         `{"any":[{"shared":true},{"cmp":{"column":"state","op":"in","values":["open"]}}]}`,
	} {
		out[name] = underDoc(t, when)
	}
	return out
}

// listOf runs the list route's page and count for p and returns the ids and
// the total.
func listOf(ctx context.Context, tx pgx.Tx, tenant, def uuid.UUID, pol *authz.Policy, p identity.Principal) ([]uuid.UUID, int64, authz.ListRead, error) {
	bound, err := authz.ResolveUnder(ctx, tx, pol, p)
	if err != nil {
		return nil, 0, authz.ListRead{}, err
	}
	lr := authz.ReadList(bound, p, "r", 2)
	page, err := pipeline.List(ctx, tx, floorQuery(tenant, def, lr))
	if err != nil {
		return nil, 0, lr, err
	}
	ids := make([]uuid.UUID, 0, len(page.Records))
	for _, r := range page.Records {
		ids = append(ids, r.ID)
	}
	slices.SortFunc(ids, compareUUID)
	return ids, page.Total, lr, nil
}

func floorQuery(tenant, def uuid.UUID, lr authz.ListRead) pipeline.ListQuery {
	return pipeline.ListQuery{TenantID: tenant, DefinitionID: def, Where: lr.Where, Args: lr.Args, CountWhere: lr.CountWhere,
		SortColumn: "updated_at", Desc: true, Limit: 100}
}

func TestExternalCallerSeesOnlyItsOwnRecords(t *testing.T) {
	e := migrated(t)
	ctx := context.Background()
	w := seedACLWorld(t, e)
	x := uuid.New()
	addExternal(t, e, w.f.id, x, w.g1)
	mine := []uuid.UUID{w.records[0], w.records[len(w.records)/2], w.sameUUIDGroupShare}
	setRequester(t, e, w.f.id, x, mine...)
	slices.SortFunc(mine, compareUUID)
	// Shared with the outside user, and assigned to it, but not requested by it.
	mustExec(t, e.super, `INSERT INTO record_shares (tenant_id, record_id, user_id, principal_kind) VALUES ($1, $2, $3, 'user')`, w.f.id, w.records[1], x)
	assignPastPipeline(t, e, w.f.id, x, w.records[2])

	p := loadExternal(t, e.app, w.f.id, x)
	seen := 0
	for name, pol := range floorPolicies(t, w, x) {
		bySQL, byGo := []uuid.UUID(nil), []uuid.UUID(nil)
		inTx(t, e, w.f.id, func(tx pgx.Tx) error {
			def, err := pipeline.DefinitionID(ctx, tx, w.f.id, aclKey)
			if err != nil {
				return err
			}
			ids, total, lr, err := listOf(ctx, tx, w.f.id, def, pol, p)
			if err != nil {
				return err
			}
			if lr.AllRows || len(lr.Branches) > 0 {
				t.Errorf("%s: AllRows %v, %d branches; want one narrowing term", name, lr.AllRows, len(lr.Branches))
			}
			if total != int64(len(ids)) {
				t.Errorf("%s: total %d, %d records on the page", name, total, len(ids))
			}
			bySQL = ids
			for _, id := range w.records {
				rec, err := pipeline.Get(ctx, tx, w.f.id, id)
				if err != nil {
					return err
				}
				row, err := pipeline.RowOf(ctx, tx, p, rec)
				if err != nil {
					return err
				}
				bound, err := authz.ResolveUnder(ctx, tx, pol, p, row)
				if err != nil {
					return err
				}
				if _, _, ok := authz.Allows(bound, p, authz.OpRead, row); ok {
					byGo = append(byGo, id)
				}
				// The explainer builds its target through PrincipalOf as well.
				if ex := authz.Explain(bound, identity.Principal{TenantID: w.f.id, PrincipalID: w.u1, Kind: identity.PrincipalKindUser}, p, row); ex.Allow != slices.Contains(byGo, id) || ex.Internal {
					t.Errorf("%s: record %s explains as allow %v, internal %v", name, id, ex.Allow, ex.Internal)
				}
			}
			return nil
		})
		slices.SortFunc(byGo, compareUUID)
		if !slices.Equal(bySQL, byGo) {
			t.Errorf("%s: SQL lists %v, Allows %v", name, bySQL, byGo)
		}
		for _, id := range bySQL {
			if !slices.Contains(mine, id) {
				t.Errorf("%s: listed %s, which the caller did not request", name, id)
			}
		}
		if name == "everyone" && !slices.Equal(bySQL, mine) {
			t.Errorf("everyone: listed %v, want all of the caller's own %v", bySQL, mine)
		}
		if name == "staff group" && len(bySQL) != 0 {
			t.Errorf("a staff group's policy lists %v to an outside user with a membership row", bySQL)
		}
		seen += len(bySQL)
	}
	if seen == 0 {
		t.Fatal("the outside user reads nothing under any policy")
	}
}

// assignPastPipeline makes who the assignee, as setRequester does the
// requester.
func assignPastPipeline(t *testing.T, e env, tenant, who, record uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	if err := pgx.BeginFunc(ctx, e.super, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL session_replication_role = replica"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE records SET assignee_id = $3 WHERE tenant_id = $1 AND id = $2`, tenant, record, who)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// loadExternal is authz.PrincipalOf through pool, which must give the kind
// and no groups.
func loadExternal(t *testing.T, pool *pgxpool.Pool, tenant, id uuid.UUID) identity.Principal {
	t.Helper()
	var p identity.Principal
	if err := tenancy.InTenantTx(context.Background(), pool, tenant, func(tx pgx.Tx) error {
		got, found, err := authz.PrincipalOf(context.Background(), tx, id)
		if err == nil && !found {
			err = errors.New("principal not found")
		}
		p = got
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if p.Kind != identity.PrincipalKindExternal || p.ExternalMethod != "email" || len(p.Groups) != 0 || p.TenantID != tenant || p.PrincipalID != id {
		t.Fatalf("PrincipalOf = %+v, want the customer with its method and no groups", p)
	}
	return p
}

// Every role that builds a caller from the row reads the kind and drops the
// outside user's groups; a staff member keeps both.
func TestPrincipalOfCarriesKindAndNoExternalGroups(t *testing.T) {
	e := migrated(t)
	w := seedACLWorld(t, e)
	x := uuid.New()
	addExternal(t, e, w.f.id, x, w.g1)
	mustExec(t, e.super, `INSERT INTO group_members (tenant_id, group_id, principal_id) VALUES ($1, $2, $3)`, w.f.id, w.g1, w.u1)
	for role, pool := range map[string]*pgxpool.Pool{"nava_app": e.app, "nava_worker": newWorker(t, e).pool} {
		loadExternal(t, pool, w.f.id, x)
		if err := tenancy.InTenantTx(context.Background(), pool, w.f.id, func(tx pgx.Tx) error {
			p, _, err := authz.PrincipalOf(context.Background(), tx, w.u1)
			if p.Kind != identity.PrincipalKindUser || !slices.Equal(p.Groups, []uuid.UUID{w.g1}) {
				t.Errorf("%s: staff member = %+v, want kind user in g1", role, p)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
}

// A workflow step that tests a named policy for a record's requester or
// assignee has the floor too.
func TestPolicyRefKeepsTheFloor(t *testing.T) {
	e := migrated(t)
	refMetrics()
	w := seedACLWorld(t, e)
	x := uuid.New()
	addExternal(t, e, w.f.id, x, w.g1)
	mine, assigned := w.records[0], w.records[2]
	setRequester(t, e, w.f.id, x, mine)
	assignPastPipeline(t, e, w.f.id, x, assigned)
	publishDoc(t, e, w.f.id, onePolicy(`{"not":{"cmp":{"column":"state","op":"in","values":[]}}}`))
	pool := newWorker(t, e).pool
	for _, tc := range []struct {
		record uuid.UUID
		who    string
		want   bool
	}{{mine, authz.WhoRequester, true}, {assigned, authz.WhoAssignee, false}} {
		if err := tenancy.InTenantTx(context.Background(), pool, w.f.id, func(tx pgx.Tx) error {
			got, err := authz.TestPolicyRef(context.Background(), tx, authz.PolicyStore{},
				authz.PolicyTest{RecordID: tc.record, EntityType: aclKey, Policy: "edit", Who: tc.who, Op: authz.OpRead})
			if got != tc.want {
				t.Errorf("%s: %v, want %v", tc.who, got, tc.want)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
}

// Two tenants: the same person id in both, named by tenant B's rule, reads
// nothing of B as A's outside user.
func TestExternalCallerStaysInItsTenant(t *testing.T) {
	e := migrated(t)
	ctx := context.Background()
	a, b := seedACLWorld(t, e), seedACLWorld(t, e)
	x := uuid.New()
	addExternal(t, e, a.f.id, x, uuid.Nil)
	addExternal(t, e, b.f.id, x, uuid.Nil)
	setRequester(t, e, a.f.id, x, a.records[0])
	setRequester(t, e, b.f.id, x, b.records[0], b.records[1])
	p := loadExternal(t, e.app, a.f.id, x)
	inTx(t, e, a.f.id, func(tx pgx.Tx) error {
		for name, pol := range floorPolicies(t, b, x) {
			for _, w := range []aclWorld{a, b} {
				var def uuid.UUID
				if err := e.super.QueryRow(ctx, `SELECT id FROM entity_definitions WHERE tenant_id = $1 AND key = $2`, w.f.id, aclKey).Scan(&def); err != nil {
					return err
				}
				ids, total, _, err := listOf(ctx, tx, w.f.id, def, pol, p)
				if err != nil {
					return err
				}
				if w.f.id == b.f.id && (len(ids) != 0 || total != 0) {
					t.Errorf("%s: tenant A's outside user lists %d records of tenant B, total %d", name, len(ids), total)
				}
				if w.f.id == a.f.id && slices.ContainsFunc(ids, func(id uuid.UUID) bool { return id != a.records[0] }) {
					t.Errorf("%s: tenant A lists %v, want only %s", name, ids, a.records[0])
				}
			}
		}
		return nil
	})
}

// CI-X3's plan half: an outside user's list and count read the requester
// index. Under a policy that itself names a few records (shared with me,
// assigned to me) PostgreSQL may start from those instead; no plan walks the
// type. No timing.
func TestExternalListUsesTheRequesterIndex(t *testing.T) {
	e := migrated(t)
	ctx := context.Background()
	w := seedACLWorld(t, e)
	x := uuid.New()
	addExternal(t, e, w.f.id, x, uuid.Nil)
	var def uuid.UUID
	if err := e.super.QueryRow(ctx, `SELECT id FROM entity_definitions WHERE tenant_id = $1 AND key = $2`, w.f.id, aclKey).Scan(&def); err != nil {
		t.Fatal(err)
	}
	// 20,000 records, 20 of them the outside user's.
	if err := pgx.BeginFunc(ctx, e.super, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL session_replication_role = replica"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO records (tenant_id, id, entity_definition_id, version, schema_version, number, state, requester_id, created_at, updated_at, data)
			SELECT $1, gen_random_uuid(), $2, 1, 1, 'FLR-' || g, 'open', CASE WHEN g % 1000 = 0 THEN $3::uuid ELSE $4::uuid END,
			       now() - g * interval '1 second', now() - g * interval '1 second', '{}'
			FROM generate_series(1, 20000) g`, w.f.id, def, x, w.u1)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	mustExec(t, e.super, `ANALYZE records`)
	p := loadExternal(t, e.app, w.f.id, x)
	inTx(t, e, w.f.id, func(tx pgx.Tx) error {
		for name, pol := range floorPolicies(t, w, x) {
			if name == "staff group" {
				continue // plans no row at all: WHERE false
			}
			ids, total, lr, err := listOf(ctx, tx, w.f.id, def, pol, p)
			if err != nil {
				return err
			}
			if name == "everyone" && (len(ids) != 20 || total != 20) {
				t.Errorf("everyone: %d records, total %d, want 20", len(ids), total)
			}
			if lr.Where == "false" {
				continue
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
				if n := strings.Count(st.sql, "requester_id = $3::uuid"); n != 1 {
					t.Errorf("%s %s: the floor appears %d times, want one branch: %s", name, what, n, st.sql)
				}
				var plan string
				if err := tx.QueryRow(ctx, "EXPLAIN (FORMAT JSON) "+st.sql, st.args...).Scan(&plan); err != nil {
					return err
				}
				want := []string{"records_list_requester"}
				switch name {
				case "shared":
					want = append(want, "records_pkey")
				case "assignee":
					want = append(want, "records_list_assignee")
				}
				if got := recordScans(t, plan); len(got) != 1 || !slices.Contains(want, got[0]) {
					t.Errorf("%s %s reads records through %v, want one of %v:\n%s", name, what, got, want, plan)
				}
			}
		}
		return nil
	})
}

// recordScans is the index (or "" for none) of every scan of records in a
// JSON plan, bitmap scans by their index.
func recordScans(t *testing.T, plan string) []string {
	t.Helper()
	var nodes []struct {
		Plan map[string]any `json:"Plan"`
	}
	if err := json.Unmarshal([]byte(plan), &nodes); err != nil || len(nodes) != 1 {
		t.Fatalf("plan: %v", err)
	}
	found := map[string]bool{}
	var walk func(n map[string]any)
	walk = func(n map[string]any) {
		index, _ := n["Index Name"].(string)
		switch {
		case n["Node Type"] == "Bitmap Index Scan" && strings.HasPrefix(index, "records_"),
			n["Relation Name"] == "records" && n["Node Type"] != "Bitmap Heap Scan":
			found[index] = true
		}
		kids, _ := n["Plans"].([]any)
		for _, k := range kids {
			if m, ok := k.(map[string]any); ok {
				walk(m)
			}
		}
	}
	walk(nodes[0].Plan)
	return slices.Sorted(maps.Keys(found))
}

// Item 5: assigning a record to an outside user is refused as an unknown user
// id is, for every caller, and writes nothing.
func TestExternalAssigneeIsRefusedAsAnUnknownUser(t *testing.T) {
	e := migrated(t)
	ctx := context.Background()
	w := seedACLWorld(t, e)
	x, unknown := uuid.New(), uuid.New()
	addExternal(t, e, w.f.id, x, uuid.Nil)
	publishDoc(t, e, w.f.id, onePolicy(`{"not":{"cmp":{"column":"state","op":"in","values":[]}}}`))
	staff := identity.Principal{TenantID: w.f.id, PrincipalID: w.u1, Kind: identity.PrincipalKindUser}
	sys := w.f.system()
	ref := uuid.NewString()
	written := func() (n int64) {
		t.Helper()
		if err := e.super.QueryRow(ctx, `SELECT (SELECT count(*) + coalesce(sum(version), 0) FROM records WHERE tenant_id = $1)
			+ (SELECT count(*) FROM audit_log WHERE tenant_id = $1)`, w.f.id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	refusal := func(cmd pipeline.Command, assignee uuid.UUID) (code, constraint string) {
		t.Helper()
		cmd.Data = map[string]any{"assignee": assignee.String()}
		if cmd.Op == pipeline.OpCreate {
			cmd.Data["title"] = "t"
		}
		_, err := write(ctx, e, w.p, w.f.id, cmd)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) {
			t.Fatalf("assigning %s: %v, want a foreign key refusal", assignee, err)
		}
		return pg.Code, pg.ConstraintName
	}
	before := written()
	for name, cmd := range map[string]pipeline.Command{
		"staff":    {Actor: staff, Source: pipeline.SourceUser},
		"ai":       {Actor: staff, Source: pipeline.SourceAI, SourceRef: &ref},
		"system":   {Actor: sys, Source: pipeline.SourceSystem},
		"workflow": {Actor: sys, Source: pipeline.SourceWorkflow, Causation: workflowCausation()},
	} {
		cmd.EntityKey = aclKey
		for _, op := range []pipeline.Op{pipeline.OpCreate, pipeline.OpUpdate} {
			cmd.Op = op
			if op == pipeline.OpUpdate {
				cmd.RecordID, cmd.ExpectedVersion = w.records[0], 1
			}
			code, constraint := refusal(cmd, x)
			wantCode, wantConstraint := refusal(cmd, unknown)
			if code != wantCode || constraint != wantConstraint || constraint != "records_assignee_fkey" {
				t.Errorf("%s %s: external refused by %s %s, unknown by %s %s", name, op, code, constraint, wantCode, wantConstraint)
			}
		}
	}
	if after := written(); after != before {
		t.Errorf("refused writes changed the records or the audit log: %d -> %d", before, after)
	}
	// A record that already names an outside user keeps its other fields
	// editable, and a staff assignee still passes.
	assignPastPipeline(t, e, w.f.id, x, w.records[0])
	for i, data := range []map[string]any{{"title": "kept"}, {"assignee": w.u2.String()}} {
		if _, err := write(ctx, e, w.p, w.f.id, pipeline.Command{Op: pipeline.OpUpdate, EntityKey: aclKey, RecordID: w.records[0],
			ExpectedVersion: int64(i + 1), Data: data, Actor: staff, Source: pipeline.SourceUser}); err != nil {
			t.Errorf("update %v: %v", data, err)
		}
	}
}
