//go:build integration

package dbtest

import (
	"context"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
)

// TICK-1216 (S21d T1; ADR-006-A3 A3-1, I1, I3, U4; ADR-006-E4 E4-1 (a), (b)):
// records' promoted slot columns, their ten partial indexes, the column
// grants (CI-A3-4) and the derived audit class.

const (
	pxSlotsMigration = "20261202090000_records_px_slots.sql"
	// beforePxSlotsVersion is the newest version before pxSlotsMigration.
	beforePxSlotsVersion = 20261127110900
)

// pxSlots are the five slots in slot-number order (1-5, T2a's registry
// CHECK), each with its column type as format_type prints it and its collation.
//
//nolint:gochecknoglobals // read-only test fixture, set once
var pxSlots = []struct{ col, typ, coll string }{
	{"px_num_1", "double precision", ""},
	{"px_num_2", "double precision", ""},
	{"px_text_1", "text", "C"},
	{"px_text_2", "text", "C"},
	{"px_ts_1", "timestamp with time zone", ""},
}

// pxColumns are every column the migration adds: the slots and px_list_at.
func pxColumns() []string {
	out := make([]string, 0, len(pxSlots)+1)
	for _, s := range pxSlots {
		out = append(out, s.col)
	}
	return append(out, "px_list_at")
}

// beforePxSlots is m and a as a run of fsys sees them when fsys stops before
// pxSlotsMigration: no px_* column in any records grant, and no derived class.
func beforePxSlots(fsys fs.FS, m *grants.Manifest, a *audited.Manifest) (*grants.Manifest, *audited.Manifest) {
	if _, err := fs.Stat(fsys, pxSlotsMigration); err == nil {
		return m, a
	}
	gm := *m
	gm.Roles = make(map[string]grants.Role, len(m.Roles))
	for name, r := range m.Roles {
		if privs, ok := r.Tables["records"]; ok {
			r.Tables = maps.Clone(r.Tables)
			p := make(map[string][]string, len(privs))
			for priv, cols := range privs {
				p[priv] = slices.DeleteFunc(slices.Clone(cols), func(c string) bool { return strings.HasPrefix(c, "px_") })
			}
			r.Tables["records"] = p
		}
		gm.Roles[name] = r
	}
	am := *a
	am.Derived = maps.Clone(a.Derived)
	delete(am.Derived, "records")
	return &gm, &am
}

// Migration test: on a database that already holds records, the slots arrive
// NULL on every existing row with the A3-1 types; exactly E4-1 (b)'s ten
// indexes exist, each valid, partial on its slot and leading with tenant_id;
// records stays under FORCE ROW LEVEL SECURITY; and the commit check's
// UPDATE OF list does not name a slot.
func TestTICK1216MigrationOnExistingRows(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, pxSlotsMigration)); err != nil {
		t.Fatalf("migrate before %s: %v", pxSlotsMigration, err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	migrateAll(t, m)

	if got := queryString(t, super, `SELECT count(*)::text FROM records`); got != "2" {
		t.Fatalf("records = %s, want the 2 seeded rows", got)
	}
	for _, c := range pxColumns() {
		if got := queryString(t, super, `SELECT count(*)::text FROM records WHERE `+pgx.Identifier{c}.Sanitize()+` IS NOT NULL`); got != "0" {
			t.Errorf("%s is set on %s existing rows, want NULL on every row", c, got)
		}
	}

	cols := map[string]string{}
	rows, err := super.Query(context.Background(), `SELECT a.attname::text,
			format_type(a.atttypid, a.atttypmod) || '|' || coalesce(co.collname::text, '') || '|' || a.attnotnull::text
		FROM pg_attribute a LEFT JOIN pg_collation co ON co.oid = a.attcollation AND a.attcollation <> 100
		WHERE a.attrelid = 'records'::regclass AND a.attname LIKE 'px\_%' AND NOT a.attisdropped`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var c, d string
		if err := rows.Scan(&c, &d); err != nil {
			t.Fatal(err)
		}
		cols[c] = d
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"px_list_at": "timestamp with time zone||false"}
	for _, s := range pxSlots {
		want[s.col] = s.typ + "|" + s.coll + "|false"
	}
	if !maps.Equal(cols, want) {
		t.Errorf("px_* columns (type|collation|not null) = %v, want %v", cols, want)
	}

	idx := map[string]string{}
	rows, err = super.Query(context.Background(), `SELECT c.relname::text, pg_get_indexdef(i.indexrelid) || '|' || i.indisvalid::text
		|| '|' || i.indisready::text || '|' || (SELECT a.attname FROM pg_attribute a WHERE a.attrelid = i.indrelid AND a.attnum = i.indkey[0])
		FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
		WHERE i.indrelid = 'records'::regclass AND pg_get_indexdef(i.indexrelid) LIKE '%px\_%'`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var n, d string
		if err := rows.Scan(&n, &d); err != nil {
			t.Fatal(err)
		}
		idx[n] = d
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	wantIdx := map[string]string{}
	for _, s := range pxSlots {
		wantIdx["records_"+s.col+"_grp"] = "CREATE INDEX records_" + s.col + "_grp ON public.records USING btree (tenant_id, entity_definition_id, " +
			s.col + ", assignment_group_id, px_list_at DESC, id DESC) WHERE (" + s.col + " IS NOT NULL)|true|true|tenant_id"
		wantIdx["records_"+s.col+"_plain"] = "CREATE INDEX records_" + s.col + "_plain ON public.records USING btree (tenant_id, entity_definition_id, " +
			s.col + ", px_list_at DESC, id DESC) WHERE (" + s.col + " IS NOT NULL)|true|true|tenant_id"
	}
	if !maps.Equal(idx, wantIdx) {
		for _, n := range slices.Sorted(maps.Keys(wantIdx)) {
			if idx[n] != wantIdx[n] {
				t.Errorf("index %s:\n got  %q\n want %q", n, idx[n], wantIdx[n])
			}
		}
		for n := range idx {
			if _, ok := wantIdx[n]; !ok {
				t.Errorf("index %s on a px_* column is not in E4-1 (b)'s list: %s", n, idx[n])
			}
		}
	}

	if !queryBool(t, super, `SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid = 'records'::regclass`) {
		t.Error("records is not under FORCE ROW LEVEL SECURITY after the migration")
	}
	if got := queryString(t, super, `SELECT pg_get_triggerdef(oid) FROM pg_trigger WHERE tgrelid = 'records'::regclass
		AND tgname = 'records_audit_commit_check'`); strings.Contains(got, "px_") {
		t.Errorf("the commit check's UPDATE OF list names a derived column: %s", got)
	}
}

// CI-A3-4 (CI-5b extended; A3 U4, I3): no role but nava_app and nava_worker
// may SELECT any px_* column, and only nava_worker may UPDATE one. The
// catalogue answers for every login and group role there is (PUBLIC grants
// included), and the two runtime roles are tried for real under forced RLS.
func TestTICK1216PxGrants(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)

	roles := strings.Fields(queryString(t, super, `SELECT string_agg(rolname, ' ' ORDER BY rolname) FROM pg_roles
		WHERE NOT rolsuper AND rolname !~ '^pg_' AND rolname <> 'nava_migrator'`))
	for _, must := range []string{"nava_app", "nava_worker", "nava_audit_reader", "nava_purge", "nava_onboard", "nava_erasure"} {
		if !slices.Contains(roles, must) {
			t.Fatalf("role %s is missing from the cluster: %v", must, roles)
		}
	}
	for _, role := range roles {
		for _, c := range pxColumns() {
			for priv, want := range map[string]bool{
				"SELECT":     role == "nava_app" || role == "nava_worker",
				"UPDATE":     role == "nava_worker",
				"REFERENCES": false,
			} {
				if got := queryBool(t, super, `SELECT has_column_privilege($1, 'records', $2, $3)`, role, c, priv); got != want {
					t.Errorf("%s %s (%s) on records = %v, want %v", role, priv, c, got, want)
				}
			}
		}
	}

	const update = `UPDATE records SET px_num_1 = 1, px_text_1 = 'x', px_list_at = updated_at WHERE tenant_id = $1 AND id = $1`
	_, err := execIn(asRole(t, "nava_app"), tenantA, update, tenantA)
	if sqlState(err) != "42501" {
		t.Errorf("nava_app updates px_*: err = %v, want 42501 (insufficient_privilege)", err)
	}
	// A derived column needs no audit entry: the worker's sweep commits
	// without one (the commit check does not fire on UPDATE OF px_* alone).
	n, err := execIn(asRole(t, "nava_worker"), tenantA, update, tenantA)
	if err != nil || n != 1 {
		t.Errorf("nava_worker updates px_* with no audit entry: rows %d, err %v; want 1 row", n, err)
	}
	var got string
	if err := inTenantTx(asRole(t, "nava_app"), tenantA, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT px_num_1::text || px_text_1 FROM records WHERE tenant_id = $1 AND id = $1`, tenantA).Scan(&got)
	}); err != nil || got != "1x" {
		t.Errorf("nava_app reads px_*: %q, err %v; want 1x", got, err)
	}
	// Tenant B sees nothing of tenant A's row, slots included (forced RLS).
	var rows int
	if err := inTenantTx(asRole(t, "nava_app"), tenantB, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT count(*) FROM records WHERE px_num_1 IS NOT NULL`).Scan(&rows)
	}); err != nil || rows != 0 {
		t.Errorf("tenant B counts tenant A's slot rows: %d, err %v; want 0", rows, err)
	}
}

// CI-A3 with the derived class: the real manifest passes on the migrated
// catalogue, and a manifest without records' derived class reports every
// px_* column nava_worker may UPDATE as unaudited.
func TestTICK1216CIA3Derived(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	m, g := manifest(t), globalTables(t)
	ctx := context.Background()
	a := auditedManifest(t)
	if p, err := a.Check(ctx, super, m, g); err != nil || len(p) != 0 {
		t.Fatalf("real manifest: problems %v, err %v", p, err)
	}
	without := *a
	without.Derived = maps.Clone(a.Derived)
	delete(without.Derived, "records")
	p, err := without.Check(ctx, super, m, g)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range pxColumns() {
		want := "CI-A3: audited table records: column " + c + " may be updated but is not in audited_columns"
		if !slices.Contains(p, want) {
			t.Errorf("without the derived class, CI-A3 = %v, want it to contain %q", p, want)
		}
	}
	missing := *a
	missing.Derived = maps.Clone(a.Derived)
	d := missing.Derived["records"]
	d.Columns = append(slices.Clone(d.Columns), "px_num_9")
	missing.Derived["records"] = d
	if p, err := missing.Check(ctx, super, m, g); err != nil || !slices.Contains(p, "CI-A3: audited table records: derived column px_num_9 does not exist") {
		t.Errorf("a derived column records lacks: problems %v, err %v", p, err)
	}
}

// The migrations go down to the version before them and up again; down
// leaves no px_* column, index or grant behind.
func TestTICK1216MigrationDownUp(t *testing.T) {
	m := freshCluster(t)
	migrateAll(t, m)
	super := superNava(t)
	sqlDB := openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase))
	p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, db.Migrations(),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(context.Background(), beforePxSlotsVersion); err != nil {
		t.Fatalf("down: %v", err)
	}
	if got := queryString(t, super, `SELECT coalesce(string_agg(attname, ','), '') FROM pg_attribute
		WHERE attrelid = 'records'::regclass AND attname LIKE 'px\_%' AND NOT attisdropped`); got != "" {
		t.Errorf("after down: columns left: %s", got)
	}
	if got := queryString(t, super, `SELECT coalesce(string_agg(relname, ','), '') FROM pg_class WHERE relname LIKE 'records\_px\_%'`); got != "" {
		t.Errorf("after down: indexes left: %s", got)
	}
	migrateAll(t, m)
	if got := queryString(t, super, `SELECT count(*)::text FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
		WHERE c.relname LIKE 'records\_px\_%' AND i.indisvalid`); got != "10" {
		t.Errorf("after up again: %s valid px indexes, want 10", got)
	}
}
