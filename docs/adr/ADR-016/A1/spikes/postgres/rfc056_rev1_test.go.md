# rfc056_rev1_test.go

Stored as Markdown so the module never compiles it.

```go
//go:build integration

package dbtest

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex/promote"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

func TestRFC056Rev1(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	ctx := t.Context()
	pool := rolePool(t, "nava_onboard", 8)
	svc := spikeSvc(t, pool)
	own := "tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid"
	for _, q := range []string{
		`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname='nava_drift') THEN CREATE ROLE nava_drift LOGIN PASSWORD 'test-pw-nava_drift'; END IF; END $$`,
		`GRANT CONNECT ON DATABASE nava TO nava_drift`, `GRANT USAGE ON SCHEMA public TO nava_drift`,
		`CREATE TABLE tenant_idp_settings (tenant_id uuid NOT NULL REFERENCES tenants(id), version int NOT NULL CHECK (version > 0), alias text NOT NULL, provider_id text NOT NULL,
		 settings jsonb NOT NULL, recorded_at timestamptz NOT NULL DEFAULT now(), recorded_by text NOT NULL, reference text, PRIMARY KEY (tenant_id, version))`,
		`ALTER TABLE tenant_idp_settings ENABLE ROW LEVEL SECURITY`, `ALTER TABLE tenant_idp_settings FORCE ROW LEVEL SECURITY`,
		`GRANT INSERT ON tenant_idp_settings TO nava_onboard`, `GRANT SELECT, INSERT ON tenant_idp_settings TO nava_drift`,
		`CREATE POLICY tis_onb ON tenant_idp_settings FOR INSERT TO nava_onboard WITH CHECK (` + own + ` AND version = 1 AND tenant_id IN (SELECT id FROM tenants WHERE state = 'provisioning'))`,
		`CREATE POLICY tis_ds ON tenant_idp_settings FOR SELECT TO nava_drift USING (` + own + `)`,
		`CREATE POLICY tis_di ON tenant_idp_settings FOR INSERT TO nava_drift WITH CHECK (` + own + `)`,
		`GRANT SELECT (id, state) ON tenants TO nava_drift`,
		`CREATE POLICY drift_t ON tenants FOR SELECT TO nava_drift USING (id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)`,
	} {
		exec(t, super, q)
	}
	op := identity.Operator{PrincipalID: "op-1"}
	setup := func() uuid.UUID {
		key := uuid.NewString()
		id := onboard.TenantID(op.PrincipalID, key)
		if _, err := svc.Onboard(ctx, op, key, []byte("h"), onboardRequest("r1-"+id.String()[:13]+".test")); err != nil {
			t.Fatalf("setup: %v", err)
		}
		return id
	}
	id, other := setup(), setup()
	t.Log("full setup under rev 1 policies: ok")
	try := func(role, what, tenant, sql string, args ...any) {
		c := asRole(t, role)
		n, err := execIn(c, tenant, sql, args...)
		msg := "ok"
		if err != nil {
			msg = sqlState(err) + " " + strings.SplitN(err.Error(), "\n", 2)[0]
		}
		t.Logf("%-13s %-58s rows=%d %s", role, what, n, msg)
		_ = c.Close(ctx)
	}
	T, O := id.String(), other.String()
	fld := queryString(t, super, "SELECT f.id::text FROM record_index_fields f JOIN entity_definitions d ON d.tenant_id=f.tenant_id AND d.id=f.entity_definition_id WHERE f.tenant_id=$1 AND d.key='incident' AND f.field_key='priority'", id)
	set := func(state, storage, slot string) {
		exec(t, super, "UPDATE record_index_fields SET state='"+state+"', storage='"+storage+"', slot="+slot+" WHERE id=$1", fld)
	}
	set("ready", "side", "NULL")
	for _, r := range []string{"nava_onboard", "nava_app"} {
		try(r, "ready->promoting no slot", T, "UPDATE record_index_fields SET state='promoting' WHERE id=$1", fld)
		set("ready", "side", "NULL")
		try(r, "ready->removing", T, "UPDATE record_index_fields SET state='removing' WHERE id=$1", fld)
		set("backfilling", "side", "NULL")
		try(r, "backfilling->ready", T, "UPDATE record_index_fields SET state='ready' WHERE id=$1", fld)
		set("ready", "side", "NULL")
		try(r, "demoting, never promoted", T, "UPDATE record_index_fields SET state='demoting' WHERE id=$1", fld)
		set("ready", "side", "NULL")
		try(r, "slot without promoting", T, "UPDATE record_index_fields SET slot=1 WHERE id=$1", fld)
		set("ready", "slot", "1")
		try(r, "ready/slot -> demoting, other slot", T, "UPDATE record_index_fields SET state='demoting', slot=2 WHERE id=$1", fld)
		set("ready", "slot", "1")
		try(r, "updated_at only", T, "UPDATE record_index_fields SET updated_at=now() WHERE id=$1", fld)
		set("ready", "side", "1")
		try(r, "ready/side/slot held -> demoting (rev 1 wording)", T, "UPDATE record_index_fields SET state='demoting' WHERE id=$1", fld)
		set("ready", "side", "NULL")
	}
	run := func(o promote.Op, key string) {
		var res promote.Result
		err := tenancy.InTenantTx(ctx, pool, id, func(tx pgx.Tx) error {
			var err error
			res, err = promote.Run(ctx, tx, entitytypes.Store{}, promote.Request{Op: o, Tenant: id, TypeKey: "incident", FieldKey: "priority", Reason: "r", Operator: "op-1", Key: key, Hash: []byte("h")})
			return err
		})
		t.Logf("RUN %s %s state=%s replayed=%v err=%v", o, key, res.Field.State, res.Replayed, err)
	}
	run(promote.OpPromote, "k1")
	run(promote.OpPromote, "k1")
	exec(t, super, "UPDATE record_index_fields SET state='ready', storage='slot' WHERE id=$1", fld)
	run(promote.OpDemote, "k2")

	ins := "INSERT INTO tenant_idp_settings (tenant_id,version,alias,provider_id,settings,recorded_by,reference) VALUES ($1,$2,'a','oidc','{}','op-1','x')"
	try("nava_onboard", "settings v1, active tenant", T, ins, T, 1)
	prov := uuid.New()
	exec(t, super, "SET session_replication_role = replica")
	exec(t, super, "INSERT INTO tenants (id, state) VALUES ($1,'provisioning')", prov)
	exec(t, super, "SET session_replication_role = origin")
	P := prov.String()
	try("nava_onboard", "settings v2, provisioning", P, ins, P, 2)
	try("nava_onboard", "settings v1, provisioning", P, ins, P, 1)
	try("nava_onboard", "settings v1 again", P, ins, P, 1)
	try("nava_onboard", "settings v1 again, ON CONFLICT DO NOTHING", P, ins+" ON CONFLICT DO NOTHING", P, 1)
	try("nava_onboard", "settings read", P, "SELECT 1 FROM tenant_idp_settings")
	try("nava_onboard", "settings update", P, "UPDATE tenant_idp_settings SET alias='b'")
	try("nava_onboard", "settings delete", P, "DELETE FROM tenant_idp_settings")
	try("nava_drift", "settings read own", P, "SELECT * FROM tenant_idp_settings")
	try("nava_drift", "settings read, other tenant set", T, "SELECT * FROM tenant_idp_settings")
	try("nava_drift", "settings read, no tenant set", "", "SELECT * FROM tenant_idp_settings")
	try("nava_drift", "settings v1 for existing active tenant", T, ins, T, 1)
	try("nava_drift", "settings next version", T, ins, T, 2)
	try("nava_drift", "settings for another tenant", T, ins, O, 1)
	try("nava_drift", "settings update", T, "UPDATE tenant_idp_settings SET alias='b'")
	try("nava_drift", "settings delete", T, "DELETE FROM tenant_idp_settings")
	try("nava_drift", "tenants own", T, "SELECT id, state FROM tenants")
	try("nava_drift", "records", T, "SELECT * FROM records")
	try("nava_drift", "principals", T, "SELECT * FROM principals")

	states := []string{"active"}
	for _, s := range strings.Split(queryString(t, super, "SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conrelid='tenants'::regclass AND conname LIKE '%state%' AND contype='c' LIMIT 1"), "'") {
		if s == "abandoned" || s == "suspended" || s == "offboarding" || s == "closing" || s == "deleting" || s == "deleted" {
			states = append(states, s)
		}
	}
	exec(t, super, "SET session_replication_role = replica")
	for _, s := range states {
		exec(t, super, "UPDATE tenants SET state=$2 WHERE id=$1", id, s)
		for _, tb := range []string{"entity_definitions", "entity_definition_versions", "record_index_fields", "operator_idempotency_keys", "acl_versions"} {
			try("nava_onboard", s+": read "+tb, T, "SELECT tenant_id FROM "+tb)
		}
		for _, q := range []string{"SELECT id FROM outbox", "SELECT id FROM principals", "SELECT group_id FROM group_members", "SELECT group_id FROM tenant_admin_group"} {
			try("nava_onboard", s+": "+q, T, q)
		}
		try("nava_onboard", s+": promote row update", T, "UPDATE record_index_fields SET updated_at=now() WHERE id=$1", fld)
		try("nava_drift", s+": tenants, settings", T, "SELECT 1 FROM tenants t JOIN tenant_idp_settings i ON i.tenant_id=t.id")
	}
}
```
