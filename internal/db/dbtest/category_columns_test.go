//go:build integration

package dbtest

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
	"github.com/Navaladi2019/TicketingSystem/internal/records/store"
)

// TICK-1461 (S59, ADR-015 D1, D5): entity_definition_versions.categories with
// its checksum, and records.dormant_data.

const (
	categoriesMigration  = "20261211070000_entity_definition_versions_categories.sql"
	dormantDataMigration = "20261211070200_records_dormant_data.sql"
	// beforeCategoryColumnsVersion is the newest version before both.
	beforeCategoryColumnsVersion = 20261210140000
)

// beforeCategoryColumns is m and a as a run of fsys sees them when fsys lacks
// the migrations that add the columns: the grants applier refuses a listed
// column that does not exist, and CI-A3 an audited one.
func beforeCategoryColumns(fsys fs.FS, m *grants.Manifest, a *audited.Manifest) (*grants.Manifest, *audited.Manifest) {
	var missing []string
	if _, err := fs.Stat(fsys, categoriesMigration); err != nil {
		missing = append(missing, "categories", "categories_sha256")
	}
	if _, err := fs.Stat(fsys, dormantDataMigration); err != nil {
		missing = append(missing, "dormant_data")
	}
	if len(missing) == 0 {
		return m, a
	}
	without := func(cols []string) []string {
		return slices.DeleteFunc(slices.Clone(cols), func(c string) bool { return slices.Contains(missing, c) })
	}
	gm := *m
	gm.Roles = make(map[string]grants.Role, len(m.Roles))
	for name, r := range m.Roles {
		r.Tables = maps.Clone(r.Tables)
		for _, table := range []string{"entity_definition_versions", "records"} {
			privs, ok := r.Tables[table]
			if !ok {
				continue
			}
			p := make(map[string][]string, len(privs))
			for priv, cols := range privs {
				p[priv] = without(cols)
			}
			r.Tables[table] = p
		}
		gm.Roles[name] = r
	}
	am := *a
	am.Audited = maps.Clone(a.Audited)
	if rec, ok := am.Audited["records"]; ok {
		rec.AuditedColumns = without(rec.AuditedColumns)
		am.Audited["records"] = rec
	}
	return &gm, &am
}

// Up on a database that already holds rows, down, and up again. Every
// migrateAll ends in nava-db migrate's grant step and audited-tables gate.
func TestTICK1461MigrationUpDownUp(t *testing.T) {
	m := freshCluster(t)
	if _, err := migrateFS(t, m, migrationsBefore(t, categoriesMigration)); err != nil {
		t.Fatalf("migrate before %s: %v", categoriesMigration, err)
	}
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	seedIdentity(t, super, tenantA)
	exec(t, super, insertType, tenantA, "ticket", "TCK")
	exec(t, super, insertVersion, tenantA, uuid.NewString(), tenantA, 1, testSchema, schemaSum(testSchema), "initial", tenantA)

	nodes := func() string {
		return queryString(t, super, `SELECT string_agg(oid::regclass || '=' || relfilenode, ',' ORDER BY relname)
			FROM pg_class WHERE oid IN ('records'::regclass, 'entity_definition_versions'::regclass)`)
	}
	// Each new column: type and NOT NULL, or "" when it is not there.
	columns := func() string {
		return queryString(t, super, `SELECT coalesce(string_agg(attname || ' ' || format_type(atttypid, atttypmod) || ' ' || attnotnull || ' ' || atthasdef, ',' ORDER BY attname), '')
			FROM pg_attribute WHERE attrelid IN ('records'::regclass, 'entity_definition_versions'::regclass)
			AND attname IN ('categories', 'categories_sha256', 'dormant_data') AND NOT attisdropped`)
	}
	checks := func() string {
		return queryString(t, super, `SELECT coalesce(string_agg(conname || ' ' || convalidated, ',' ORDER BY conname), '')
			FROM pg_constraint WHERE conrelid = 'entity_definition_versions'::regclass AND conname LIKE '%categories%'`)
	}
	trigger := func() string {
		return queryString(t, super, `SELECT pg_get_triggerdef(oid) FROM pg_trigger
			WHERE tgrelid = 'records'::regclass AND tgname = 'records_audit_commit_check'`)
	}
	wantUp := func(when string) {
		t.Helper()
		if got, want := columns(), "categories json false false,categories_sha256 bytea false false,dormant_data jsonb false false"; got != want {
			t.Errorf("%s: columns (type, not null, default) = %q, want %q", when, got, want)
		}
		if got, want := checks(), "entity_definition_versions_categories_object_check true,entity_definition_versions_categories_pair_check true,"+
			"entity_definition_versions_categories_sha256_check true,entity_definition_versions_categories_size_check true"; got != want {
			t.Errorf("%s: checks (validated) = %q, want %q", when, got, want)
		}
		if n := countRows(t, `SELECT (SELECT count(*) FROM entity_definition_versions WHERE categories IS NULL AND categories_sha256 IS NULL)
			+ (SELECT count(*) FROM records WHERE dormant_data IS NULL)`); n != 3 {
			t.Errorf("%s: %d rows hold NULL in the new columns, want the version and the 2 records", when, n)
		}
	}

	before, triggerBefore := nodes(), trigger()
	migrateAll(t, m)
	wantUp("up")
	if got := nodes(); got != before {
		t.Errorf("relfilenodes %s -> %s: a migration rewrote a table", before, got)
	}
	triggerUp := trigger()
	if want := strings.Replace(triggerBefore, " data,", " data, dormant_data,", 1); triggerUp != want || want == triggerBefore {
		t.Errorf("commit check after up:\n got  %s\n want %s", triggerUp, want)
	}

	// Down with both columns in use.
	exec(t, super, withRecordEntry(`UPDATE records SET dormant_data = '{"hardware":{"device_model":"X1"}}' WHERE tenant_id = $1`), tenantA)
	const cats = `{"format":1}`
	exec(t, super, insertCategories, tenantA, 2, cats, schemaSum(cats))
	p, err := goose.NewProvider(goose.DialectPostgres, openSQL(t, roleConfig(t, m.Owner(), m.PlatformDatabase)), db.Migrations(),
		goose.WithAllowOutofOrder(true), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(context.Background(), beforeCategoryColumnsVersion); err != nil {
		t.Fatalf("down: %v", err)
	}
	if got := columns() + checks(); got != "" {
		t.Errorf("after down, left: %s", got)
	}
	if got := trigger(); got != triggerBefore {
		t.Errorf("commit check after down:\n got  %s\n want %s", got, triggerBefore)
	}

	// The set-aside values are gone: up again starts from NULL.
	migrateAll(t, m)
	if n := countRows(t, `SELECT count(*) FROM records WHERE dormant_data IS NOT NULL`); n != 0 {
		t.Errorf("up again: %d records hold set-aside values, want 0", n)
	}
	if got := trigger(); got != triggerUp {
		t.Errorf("commit check after up again: %s, want %s", got, triggerUp)
	}
}

// insertCategories publishes version $2 of tenant $1's type (id $1) with
// categories $3 (as text, so nothing re-encodes it) and checksum $4, and its
// config entry.
const insertCategories = `WITH v AS (INSERT INTO entity_definition_versions
	(tenant_id, id, definition_id, version, schema, schema_sha256, fixed_columns, states, compat, published_by, categories, categories_sha256)
	VALUES ($1, gen_random_uuid(), $1, $2, '{"type": "object"}', sha256('{"type": "object"}'), '{}', '{}',
		CASE WHEN $2 = 1 THEN 'initial' ELSE 'compatible' END, $1, $3::text::json, $4)) ` +
	configEntry + ` VALUES ($1, gen_random_uuid(), 'config', 'publish', 'entity_definition', $1, $2, 'system', 'system', sha256(''::bytea))`

// ADR-015 D1: categories is a JSON object, stored byte for byte, with the SHA-256 of those
// bytes, at most 64 KiB, or not at all. The checks hold for every role.
func TestTICK1461CategoriesChecks(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	seedIdentity(t, super, tenantA)
	exec(t, super, insertType, tenantA, "ticket", "TCK")
	app := asRole(t, "nava_app")

	// Two bytes a character, so a limit on characters would let it through.
	doc := func(n int) string {
		const open, end = `{"a":"`, `"}`
		pad := n - len(open) - len(end)
		return open + strings.Repeat("x", pad%2) + strings.Repeat("\u00e9", pad/2) + end
	}
	const prefix = "entity_definition_versions_categories_"
	const small = `{"format":1, "format":1}`
	for _, tt := range []struct {
		name       string
		categories any
		sum        any
		constraint string
	}{
		{"wrong checksum", small, schemaSum(small + " "), prefix + "sha256_check"},
		{"checksum without categories", nil, schemaSum(small), prefix + "pair_check"},
		{"categories without checksum", small, nil, prefix + "pair_check"},
		{"65,537 bytes", doc(65537), schemaSum(doc(65537)), prefix + "size_check"},
		{"JSON null", "null", schemaSum("null"), prefix + "object_check"},
		{"an array", "[]", schemaSum("[]"), prefix + "object_check"},
		{"a string", `"x"`, schemaSum(`"x"`), prefix + "object_check"},
	} {
		for role, conn := range map[string]*pgx.Conn{"nava_app": app, "superuser": super} {
			_, err := execIn(conn, tenantA, insertCategories, tenantA, 1, tt.categories, tt.sum)
			if sqlState(err) != "23514" || constraintName(err) != tt.constraint {
				t.Errorf("%s, %s: err = %v, want 23514 from %s", role, tt.name, err, tt.constraint)
			}
		}
	}
	if n := countRows(t, `SELECT count(*) FROM entity_definition_versions`); n != 0 {
		t.Errorf("%d versions after refused inserts, want 0", n)
	}
	for i, good := range []any{nil, small, doc(65536)} {
		var sum any
		if s, ok := good.(string); ok {
			sum = schemaSum(s)
		}
		if _, err := execIn(app, tenantA, insertCategories, tenantA, i+1, good, sum); err != nil {
			t.Errorf("accepted case %d: %v", i, err)
		}
	}
	if got := queryString(t, super, `SELECT categories::text FROM entity_definition_versions WHERE version = 2`); got != small {
		t.Errorf("categories = %q, want the bytes as sent, %q", got, small)
	}
}

// Grants: nava_app alone publishes categories through its column list, nobody
// updates it, and only nava_app and nava_worker update dormant_data.
func TestTICK1461Grants(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	roles := strings.Fields(queryString(t, super, `SELECT string_agg(rolname, ' ' ORDER BY rolname) FROM pg_roles
		WHERE NOT rolsuper AND rolname !~ '^pg_' AND rolname <> 'nava_migrator'`))
	for _, must := range []string{"nava_app", "nava_worker", "nava_audit_reader", "nava_purge", "nava_onboard", "nava_erasure"} {
		if !slices.Contains(roles, must) {
			t.Fatalf("role %s is missing from the cluster: %v", must, roles)
		}
	}
	for _, role := range roles {
		runtime := role == "nava_app" || role == "nava_worker"
		// nava_onboard's INSERT is on the whole table, as for every column.
		publishes := role == "nava_app" || role == "nava_onboard"
		for _, c := range []struct {
			table, column, priv string
			want                bool
		}{
			{"records", "dormant_data", "SELECT", runtime},
			{"records", "dormant_data", "UPDATE", runtime},
			{"entity_definition_versions", "categories", "SELECT", runtime},
			{"entity_definition_versions", "categories_sha256", "SELECT", runtime},
			{"entity_definition_versions", "categories", "INSERT", publishes},
			{"entity_definition_versions", "categories_sha256", "INSERT", publishes},
			{"entity_definition_versions", "categories", "UPDATE", false},
			{"entity_definition_versions", "categories_sha256", "UPDATE", false},
		} {
			if got := queryBool(t, super, `SELECT has_column_privilege($1, $2, $3, $4)`, role, c.table, c.column, c.priv); got != c.want {
				t.Errorf("%s %s (%s) on %s = %v, want %v", role, c.priv, c.column, c.table, got, c.want)
			}
		}
		if role == "nava_app" || role == "nava_worker" {
			_, err := execIn(asRole(t, role), tenantA, `UPDATE entity_definition_versions SET categories = NULL, categories_sha256 = NULL WHERE tenant_id = $1`, tenantA)
			wantSQLState(t, role+" updates categories", err, "42501")
		}
	}
}

// ADR-015 D5: as each writer, a change of dormant_data needs an audit entry at
// COMMIT, and another tenant's value can be neither read nor changed.
func TestTICK1461DormantData(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB}, nil)
	const (
		valueB = `{"hardware":{"device_model":"B"}}`
		update = `UPDATE records SET dormant_data = $2::jsonb WHERE id = $1`
	)
	exec(t, super, withRecordEntry(update), tenantB, valueB)
	stored := func(tenant string) string {
		return queryString(t, super, `SELECT coalesce(dormant_data->'hardware'->>'device_model', '') FROM records WHERE id = $1`, tenant)
	}

	for _, role := range []string{"nava_app", "nava_worker"} {
		conn := asRole(t, role)
		mine := fmt.Sprintf(`{"hardware":{"device_model":%q}}`, role)

		_, err := execIn(conn, tenantA, update, tenantA, mine)
		if sqlState(err) != "23514" || constraintName(err) != "records_audit_commit_check" {
			t.Errorf("%s: update with no audit entry: err = %v, want 23514 from records_audit_commit_check", role, err)
		}
		if got := stored(tenantA); got == role {
			t.Errorf("%s: the unaudited update was stored", role)
		}
		if _, err := execIn(conn, tenantA, withRecordEntry(update), tenantA, mine); err != nil {
			t.Errorf("%s: update with its audit entry: %v", role, err)
		}
		if got := stored(tenantA); got != role {
			t.Errorf("%s: tenant A's dormant_data holds %q, want %q", role, got, role)
		}

		// Tenant A's transaction, tenant B's record id, no tenant predicate:
		// row-level security alone refuses it.
		n, err := execIn(conn, tenantA, update, tenantB, mine)
		if err != nil || n != 0 {
			t.Errorf("%s: tenant A updates tenant B's dormant_data: %d rows, err %v; want 0 rows", role, n, err)
		}
		if got := stored(tenantB); got != "B" {
			t.Errorf("%s: tenant B's dormant_data holds %q, want it unchanged", role, got)
		}
		var seen []string
		if err := inTenantTx(conn, tenantA, func(tx pgx.Tx) error {
			rows, err := tx.Query(context.Background(), `SELECT dormant_data->'hardware'->>'device_model' FROM records WHERE dormant_data IS NOT NULL`)
			if err != nil {
				return err
			}
			seen, err = pgx.CollectRows(rows, pgx.RowTo[string])
			return err
		}); err != nil || !slices.Equal(seen, []string{role}) {
			t.Errorf("%s: tenant A reads %v, err %v; want only its own value", role, seen, err)
		}
	}
}

// ADR-015 Consequences: the materialized list page names its columns, so
// dormant_data is not carried, and returns what it did with r.*: the same
// columns and rows in the same order, by the same plan.
func TestTICK1461ListPageLeavesDormantDataOut(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)
	exec(t, super, insertType, tenantA, "ticket", "TCK")
	ctx := context.Background()
	tx, err := super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, s := range []string{
		"SET LOCAL session_replication_role = replica",
		fmt.Sprintf(`INSERT INTO records (tenant_id, id, entity_definition_id, schema_version, number, state, org_unit_id, assignment_group_id,
				created_by, updated_at, data, dormant_data, causation_origin_id, causation_depth)
			SELECT '%[1]s', md5('r/' || g)::uuid, '%[1]s', 1, 'TCK' || lpad(g::text, 7, '0'), CASE WHEN g %% 2 = 0 THEN 'new' ELSE 'open' END,
				'%[1]s', CASE WHEN g %% 3 = 0 THEN md5('g/' || g)::uuid END, '%[1]s', now() - (g / 2) * interval '1 minute',
				jsonb_build_object('n', g), '{"hardware":{"device_model":"X1"}}', md5('o/' || g)::uuid, 0
			FROM generate_series(1, 300) g`, tenantA),
		"ANALYZE records",
		"SET LOCAL ROLE nava_app",
		fmt.Sprintf("SELECT set_config('app.tenant_id', '%s', true)", tenantA),
	} {
		if _, err := tx.Exec(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	read := func(sql string, args []any) (cols []string, out [][]any) {
		t.Helper()
		rows, err := tx.Query(ctx, sql, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for _, f := range rows.FieldDescriptions() {
			cols = append(cols, f.Name)
		}
		for rows.Next() {
			v, err := rows.Values()
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, v)
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return cols, out
	}
	// The plan's node types, parents first, and its VERBOSE text.
	explain := func(sql string, args []any) ([]string, string) {
		t.Helper()
		var raw string
		if err := tx.QueryRow(ctx, "EXPLAIN (VERBOSE, FORMAT JSON) "+sql, args...).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var doc []struct{ Plan shapeNode }
		if err := json.Unmarshal([]byte(raw), &doc); err != nil || len(doc) != 1 {
			t.Fatalf("plan %s: %v", raw, err)
		}
		return doc[0].Plan.types(), raw
	}

	cte := regexp.MustCompile(`(?s)MATERIALIZED \(SELECT .*? FROM records r\n`)
	tenant := uuid.MustParse(tenantA)
	for _, sort := range []string{"updated_at", "created_at", "state", "requester_id", "assignee_id", "assignment_group_id"} {
		for _, desc := range []bool{true, false} {
			name := fmt.Sprintf("sort %s, desc %v", sort, desc)
			sql, args, err := store.PageStatement(store.ListQuery{TenantID: tenant, DefinitionID: tenant, Where: "r.org_unit_id = $3",
				Args: []any{tenant}, SortColumn: sort, Desc: desc, Limit: 51, Materialize: []bool{true}})
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(sql, "r.*") || strings.Contains(sql, "dormant_data") {
				t.Errorf("%s: the page names r.* or dormant_data:\n%s", name, sql)
			}
			old := cte.ReplaceAllLiteralString(sql, "MATERIALIZED (SELECT r.* FROM records r\n")
			if !strings.Contains(old, "SELECT r.* FROM records r") {
				t.Fatalf("%s: no materialized CTE in\n%s", name, sql)
			}
			cols, rows := read(sql, args)
			oldCols, oldRows := read(old, args)
			if len(rows) != 51 || !slices.Equal(cols, oldCols) || !reflect.DeepEqual(rows, oldRows) {
				t.Errorf("%s: %d rows of %v; with r.* %d rows of %v; want the same 51", name, len(rows), cols, len(oldRows), oldCols)
			}
			plan, raw := explain(sql, args)
			oldPlan, oldRaw := explain(old, args)
			if !slices.Equal(plan, oldPlan) || !slices.Contains(plan, "CTE Scan") {
				t.Errorf("%s: plan %v, with r.* %v", name, plan, oldPlan)
			}
			if strings.Contains(raw, "dormant_data") || !strings.Contains(oldRaw, "dormant_data") {
				t.Errorf("%s: dormant_data in the plan's output = %v, with r.* %v; want false, true",
					name, strings.Contains(raw, "dormant_data"), strings.Contains(oldRaw, "dormant_data"))
			}
		}
	}
}

// shapeNode is an EXPLAIN node, as far as its type and index.
type shapeNode struct {
	Type  string      `json:"Node Type"`
	Index string      `json:"Index Name"`
	Plans []shapeNode `json:"Plans"`
}

func (n shapeNode) types() []string {
	out := []string{strings.TrimSpace(n.Type + " " + n.Index)}
	for _, c := range n.Plans {
		out = append(out, c.types()...)
	}
	return out
}
