# rfc056_spike_test.go

Stored as Markdown so the module never compiles it.

```go
//go:build integration

package dbtest

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex/promote"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

func spikeSvc(t *testing.T, pool *pgxpool.Pool) *onboard.Service {
	reg := onboard.NewRegistry(pool)
	st, err := onboard.NewPGStore(pool, reg)
	if err != nil {
		t.Fatal(err)
	}
	dir := &e2eDir{orgs: map[uuid.UUID]string{}}
	svc, err := onboard.New(onboard.Options{Store: st, Directory: dir, Finder: dir, Domains: reg,
		ACL: onboard.ACLStore{Pool: pool}, Index: onboard.IndexStore{Pool: pool}, Specs: onboard.NewSpecs(),
		Resolver: e2eResolver{}, Issuer: "https://kc/realms/nava", Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestRFC056Spike(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	ctx := t.Context()
	pool := rolePool(t, "nava_onboard", 8)
	svc := spikeSvc(t, pool)
	setup := func() (uuid.UUID, error) {
		op := identity.Operator{PrincipalID: "op-1"}
		key := uuid.NewString()
		id := onboard.TenantID(op.PrincipalID, key)
		_, err := svc.Onboard(ctx, op, key, []byte("h"), onboardRequest("s56-"+id.String()[:13]+".test"))
		return id, err
	}
	id, err := setup()
	t.Logf("P2 full setup, every step as nava_onboard: err=%v", err)
	if err != nil {
		t.FailNow()
	}
	t.Logf("P2 acl rows=%s registry=%s", queryString(t, super, "SELECT count(*)::text||' v'||max(version) FROM acl_versions WHERE tenant_id=$1", id),
		queryString(t, super, "SELECT count(*)::text FROM record_index_fields WHERE tenant_id=$1", id))

	// P3: 40 setups at once, pool of 8, nothing else.
	var wg sync.WaitGroup
	errs := make([]error, 40)
	start := time.Now()
	for i := range errs {
		wg.Go(func() { _, errs[i] = setup() })
	}
	wg.Wait()
	bad := 0
	for _, e := range errs {
		if e != nil {
			bad++
			t.Log(e)
		}
	}
	st := pool.Stat()
	t.Logf("P3 40 setups, one pool of 8: failed=%d in %v; max=%d emptyAcquires=%d", bad, time.Since(start), st.MaxConns(), st.EmptyAcquireCount())

	try := func(what, tenant, sql string, args ...any) {
		c := asRole(t, "nava_onboard")
		n, err := execIn(c, tenant, sql, args...)
		msg := "ok"
		if err != nil {
			msg = sqlState(err) + " " + strings.SplitN(err.Error(), "\n", 2)[0]
		}
		t.Logf("TRY %-60s rows=%d %s", what, n, msg)
		_ = c.Close(ctx)
	}
	T := id.String()
	fld := queryString(t, super, "SELECT f.id::text FROM record_index_fields f JOIN entity_definitions d ON d.tenant_id=f.tenant_id AND d.id=f.entity_definition_id WHERE f.tenant_id=$1 AND d.key='incident'", id)
	exec(t, super, "UPDATE record_index_fields SET state='ready' WHERE tenant_id=$1", id)

	// Trap 2: state changes that do not touch slot
	try("G1 ready->promoting with no slot", T, "UPDATE record_index_fields SET state='promoting' WHERE id=$1", fld)
	exec(t, super, "UPDATE record_index_fields SET state='ready' WHERE tenant_id=$1", id)
	try("G2 ready->removing", T, "UPDATE record_index_fields SET state='removing' WHERE id=$1", fld)
	exec(t, super, "UPDATE record_index_fields SET state='backfilling' WHERE tenant_id=$1", id)
	try("G3 backfilling->ready (unfilled index served)", T, "UPDATE record_index_fields SET state='ready' WHERE id=$1", fld)
	exec(t, super, "UPDATE record_index_fields SET state='ready' WHERE tenant_id=$1", id)
	try("G4 slot without promoting", T, "UPDATE record_index_fields SET slot=3 WHERE id=$1", fld)

	exec(t, super, `CREATE OR REPLACE FUNCTION record_index_fields_slot_guard() RETURNS trigger LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $f$
BEGIN
  IF current_user = 'nava_onboard' THEN
    IF (OLD.state='ready' AND OLD.storage='side' AND OLD.slot IS NULL AND NEW.state='promoting' AND NEW.slot IS NOT NULL)
      OR (OLD.state='ready' AND OLD.storage='slot' AND NEW.state='demoting' AND NEW.slot IS NOT DISTINCT FROM OLD.slot) THEN RETURN NEW; END IF;
    RAISE EXCEPTION 'slot guard v2' USING ERRCODE='insufficient_privilege';
  END IF;
  RETURN NEW;
END $f$`)
	exec(t, super, "DROP TRIGGER record_index_fields_slot_guard ON record_index_fields")
	exec(t, super, "CREATE TRIGGER record_index_fields_slot_guard BEFORE UPDATE OF slot, state ON record_index_fields FOR EACH ROW WHEN (OLD.slot IS DISTINCT FROM NEW.slot OR current_user = 'nava_onboard') EXECUTE FUNCTION record_index_fields_slot_guard()")
	try("F1 ready->promoting with no slot", T, "UPDATE record_index_fields SET state='promoting' WHERE id=$1", fld)
	try("F2 ready->removing", T, "UPDATE record_index_fields SET state='removing' WHERE id=$1", fld)
	exec(t, super, "UPDATE record_index_fields SET state='backfilling' WHERE tenant_id=$1", id)
	try("F3 backfilling->ready", T, "UPDATE record_index_fields SET state='ready' WHERE id=$1", fld)
	exec(t, super, "UPDATE record_index_fields SET state='ready' WHERE tenant_id=$1", id)
	try("F4 ready/side->demoting", T, "UPDATE record_index_fields SET state='demoting' WHERE id=$1", fld)

	// promote / replay / demote through the real code
	run := func(op promote.Op, key string) {
		var res promote.Result
		err := tenancy.InTenantTx(ctx, pool, id, func(tx pgx.Tx) error {
			var err error
			res, err = promote.Run(ctx, tx, entitytypes.Store{}, promote.Request{Op: op, Tenant: id, TypeKey: "incident", FieldKey: "priority", Reason: "r", Operator: "op-1", Key: key, Hash: []byte("h")})
			return err
		})
		t.Logf("RUN %s key=%s state=%s replayed=%v err=%v", op, key, res.Field.State, res.Replayed, err)
	}
	run(promote.OpPromote, "k1")
	run(promote.OpPromote, "k1")
	run(promote.OpPromote, "k2")
	exec(t, super, "UPDATE record_index_fields SET state='ready', storage='slot' WHERE id=$1", fld)
	exec(t, super, "UPDATE operator_idempotency_keys SET expires_at=now()-interval '1 hour' WHERE tenant_id=$1", id)
	run(promote.OpPromote, "k1")
	run(promote.OpDemote, "k3")

	// P1
	p1 := func(what string, tenant uuid.UUID, seedKind string) {
		f, tr := uuid.New(), uuid.New()
		kind := outbox.FieldIndexPromoteKind
		dedupe := outbox.FieldIndexTransitionDedupeKey(kind, f, tr)
		if seedKind != "" {
			exec(t, super, `INSERT INTO outbox (id, tenant_id, kind, dedupe_key, target_key, target_seq) VALUES (gen_random_uuid(), $1, $2, $3, 'x', 1)`, tenant, seedKind, dedupe)
		}
		var a, b uuid.UUID
		err := tenancy.InTenantTx(ctx, pool, tenant, func(tx pgx.Tx) error {
			var err error
			if a, err = outbox.EnqueueFieldIndexTransition(ctx, tx, kind, f, tr, 1); err != nil {
				return err
			}
			b, err = outbox.EnqueueFieldIndexTransition(ctx, tx, kind, f, tr, 1)
			return err
		})
		n := queryString(t, super, "SELECT count(*)::text FROM outbox WHERE tenant_id=$1 AND dedupe_key=$2", tenant, dedupe)
		t.Logf("P1 %s: same id=%v rows=%s err=%v", what, a == b && a != uuid.Nil, n, err)
	}
	p1("no earlier row, then repeat", id, "")
	p1("earlier row visible", id, "field_index.promote")
	p1("earlier row of a hidden kind", id, "workflow.start")

	// negatives
	def := queryString(t, super, "SELECT id::text FROM entity_definitions WHERE tenant_id=$1 AND key='request'", id)
	try("N1 acl v1 on active tenant", T, "INSERT INTO acl_versions (tenant_id,entity_definition_id,version,rules,masks) VALUES ($1,$2,1,'[]','[]')", T, def)
	try("N2 outbox workflow.start", T, "INSERT INTO outbox (id,tenant_id,kind,kind_version,dedupe_key,target_key,target_seq,causation_depth,payload) VALUES (gen_random_uuid(),$1,'workflow.start',1,'z','z',1,0,'{}')", T)
	try("N3 outbox backfill on active tenant", T, "INSERT INTO outbox (id,tenant_id,kind,kind_version,dedupe_key,target_key,target_seq,causation_depth,payload) VALUES (gen_random_uuid(),$1,'field_index.backfill',1,'z','z',1,0,'{}')", T)
	try("N4 outbox payload read", T, "SELECT payload FROM outbox")
	try("N5 idempotency_keys", T, "SELECT * FROM idempotency_keys")
	try("N6 records", T, "SELECT * FROM records")
	try("N7 lock definition on active tenant", T, "SELECT id FROM entity_definitions WHERE key='incident' FOR UPDATE")
	try("N8 principals.deleted_at", T, "SELECT deleted_at FROM principals")

	// counting administrators
	ag := queryString(t, super, "SELECT group_id::text FROM tenant_admin_group WHERE tenant_id=$1", id)
	exec(t, super, "INSERT INTO groups (tenant_id,id,keycloak_group_id,path) VALUES ($1,$2,'kc-o',$3)", id, uuid.NewSHA1(id, []byte("o")), "/t/"+T+"/o")
	for i, k := range []string{"user", "user", "integration"} {
		p := uuid.New()
		exec(t, super, "INSERT INTO principals (tenant_id,id,keycloak_user_id,kind,enabled,synced_at) VALUES ($1,$2,$3,$4,true,now())", id, p, uuid.NewString(), k)
		if i != 1 {
			exec(t, super, "INSERT INTO group_members (tenant_id,group_id,principal_id) VALUES ($1,$2,$3)", id, ag, p)
		}
		exec(t, super, "INSERT INTO group_members (tenant_id,group_id,principal_id) VALUES ($1,$2,$3)", id, uuid.NewSHA1(id, []byte("o")), p)
	}
	try("C1 visible memberships (5 exist, 2 in admins)", T, "SELECT * FROM (SELECT tenant_id,group_id,principal_id FROM group_members) x")
	try("C2 visible principals (2 users, 1 integration)", T, "SELECT id FROM principals")
	exec(t, super, "INSERT INTO principals (tenant_id,id,keycloak_user_id,kind,enabled,synced_at) SELECT $1, gen_random_uuid(), gen_random_uuid()::text, 'user', true, now() FROM generate_series(1,20000)", id)
	exec(t, super, "INSERT INTO group_members (tenant_id,group_id,principal_id) SELECT $1, $2, id FROM principals WHERE tenant_id=$1 ON CONFLICT DO NOTHING", id, uuid.NewSHA1(id, []byte("o")))
	exec(t, super, "ANALYZE principals")
	exec(t, super, "ANALYZE group_members")
	exec(t, super, "ALTER POLICY s56_gm_sel ON group_members USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND group_id = (SELECT g.group_id FROM tenant_admin_group g WHERE g.tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid))")
	try("C4 visible memberships, scalar policy", T, "SELECT tenant_id,group_id,principal_id FROM group_members")
	c := asRole(t, "nava_onboard")
	_ = inTenantTx(c, T, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `EXPLAIN (ANALYZE, BUFFERS) SELECT count(*) FROM tenant_admin_group ag JOIN group_members gm ON gm.tenant_id = ag.tenant_id AND gm.group_id = ag.group_id JOIN principals p ON p.tenant_id = gm.tenant_id AND p.id = gm.principal_id WHERE ag.tenant_id = $1 AND p.kind = 'user'`, pgx.QueryExecModeSimpleProtocol, T)
		if err != nil {
			t.Log(err)
			return err
		}
		ls, err := pgx.CollectRows(rows, pgx.RowTo[string])
		t.Logf("PLAN %v\n%s", err, strings.Join(ls, "\n"))
		return err
	})
	op := identity.Operator{PrincipalID: "op-1"}
	t.Logf("C3 DisableTwoPerson as nava_onboard only: %v", onboard.DisableTwoPerson(context.Background(), pool, pool, onboard.TwoPersonOff{Tenant: id, Operator: op, Reason: "one admin"}))
	exec(t, super, "SET session_replication_role = replica")
	exec(t, super, "UPDATE tenants SET state='suspended' WHERE id=$1", id)
	exec(t, super, "SET session_replication_role = origin")
	exec(t, super, "UPDATE record_index_fields SET state='ready', storage='side', slot=NULL WHERE id=$1", fld)
	run(promote.OpPromote, "k9")
}
```
