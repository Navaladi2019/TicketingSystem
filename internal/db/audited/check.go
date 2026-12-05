package audited

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/db/catalog"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
)

// Check is CI-A3 (ADR-004; R26.3). Against the database q is connected to,
// it reports, sorted and each prefixed "CI-A3: ":
//
//   - a tenant table (a partition counts as its parent) that is neither
//     audited nor exempt, and a manifest entry that is not a tenant table;
//   - an audited table whose writer_roles differ from the roles the
//     catalogue lets INSERT, UPDATE or DELETE it, a column some role may
//     UPDATE that neither audited_columns nor the table's derived class
//     lists, or a missing audited, derived, subject or tenant column;
//   - a runtime role holding TRUNCATE on an audited table: the row trigger
//     does not fire on TRUNCATE, so it would bypass the commit check;
//   - R29 (ADR-004-E5 D3): a foreign key on an audited table whose ON DELETE
//     or ON UPDATE is anything but NO ACTION or RESTRICT. An FK action
//     rewrites the table with no audit entry, and the commit check would
//     refuse it at COMMIT, stalling whatever wrote the referenced row;
//   - an audit_commit_check trigger on a table not marked attached: true, an
//     attached table without exactly one, and one that is not an enabled
//     AFTER INSERT OR DELETE [OR UPDATE OF exactly audited_columns]
//     DEFERRABLE INITIALLY DEFERRED row constraint trigger called with
//     (subject_type, subject_id_column);
//   - an audit_commit_check function whose pg_proc.proconfig lacks
//     plan_cache_mode=force_custom_plan (ADR-004-E3 decision 3; a CREATE OR
//     REPLACE FUNCTION without the SET resets proconfig), or no such
//     function at all;
//   - a writer role that cannot run the check or append: SELECT on a probe
//     column, INSERT on an R10 column, or an audit_log SELECT or INSERT
//     policy for it, missing;
//   - ADR-004-A3 A3-10: a platform: table that does not exist or lacks its
//     key column; a platform_audit_commit_check trigger on a table that is
//     not attached: true under platform:; and, on an attached table,
//     triggers whose shapes (events, UPDATE OF, WHEN, arguments) are not
//     exactly the manifest's triggers, read from the manifest (N4), or that
//     are not enabled DEFERRABLE INITIALLY DEFERRED constraint triggers;
//     and, on every platform: table, A3-10 rule (i), a role other than
//     nava_onboard holding a write privilege a trigger checks, and rule
//     (ii), a write privilege no trigger checks that has no mirror_exempt
//     entry with a reason;
//   - any policy left over for the owner (nava_migrator), R26.3;
//   - ADR-004-A1 A1-9: a runtime role but ReaderRole holding SELECT on
//     DiffColumns of audit_log or of any pg_inherits descendant of it; a
//     runtime role holding any privilege directly on a partition; and a
//     SelectPolicy role list that is not exactly SelectPolicyRoles.
//
// The policies' predicates are the catalogue gate's business
// (catalog.PolicyProblems), which pins the generated ones too. An error
// means the check could not run.
func (a *Manifest) Check(ctx context.Context, q catalog.Querier, m *grants.Manifest, g *catalog.GlobalTables) ([]string, error) {
	var problems []string
	bad := func(format string, args ...any) { problems = append(problems, "CI-A3: "+fmt.Sprintf(format, args...)) }

	tables, err := catalog.TenantTables(ctx, q, g)
	if err != nil {
		return nil, err
	}
	partitions, err := strs(ctx, q, `SELECT n.nspname || '.' || c.relname FROM pg_catalog.pg_class c
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace WHERE c.relispartition`)
	if err != nil {
		return nil, err
	}
	listed := map[string]string{} // qualified name -> manifest key
	for name := range a.Audited {
		listed[qualify(name)] = name
	}
	for name := range a.Exempt {
		listed[qualify(name)] = name
	}
	tenant := map[string]bool{}
	for _, t := range tables {
		full := t.Schema + "." + t.Name
		if slices.Contains(partitions, full) {
			continue
		}
		tenant[full] = true
		// A table under platform: is covered: it has its own, stricter
		// manifest section (A3-10), checked by checkPlatform.
		_, onPlatform := a.Platform[t.Name]
		if _, ok := listed[full]; !ok && !onPlatform {
			bad("tenant table %s is neither audited nor exempt in db/audited-tables.yaml", full)
		}
	}
	for full, name := range listed {
		if !tenant[full] {
			bad("db/audited-tables.yaml lists %s, which is not a tenant table", name)
		}
	}

	runtime := []string{}
	for _, r := range m.RoleNames() {
		if r != m.Owner() {
			runtime = append(runtime, r)
		}
	}
	for _, name := range a.TableNames() {
		p, err := a.checkTable(ctx, q, name, runtime)
		if err != nil {
			return nil, err
		}
		for _, s := range p {
			bad("%s", s)
		}
	}
	p, err := a.checkFKActions(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, s := range p {
		bad("%s", s)
	}
	p, err = a.checkTriggers(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, s := range p {
		bad("%s", s)
	}
	p, err = checkFunctionConfig(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, s := range p {
		bad("%s", s)
	}
	p, err = a.checkWriters(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, s := range p {
		bad("%s", s)
	}

	p, err = a.checkPlatform(ctx, q, runtime)
	if err != nil {
		return nil, err
	}
	for _, s := range p {
		bad("%s", s)
	}

	p, err = checkDiffReaders(ctx, q, runtime)
	if err != nil {
		return nil, err
	}
	for _, s := range p {
		bad("%s", s)
	}

	left, err := strs(ctx, q, `SELECT schemaname || '.' || tablename || '.' || policyname FROM pg_catalog.pg_policies
		WHERE $1 = ANY (roles) AND schemaname !~ '^pg_' AND schemaname <> 'information_schema'`, m.Owner())
	if err != nil {
		return nil, err
	}
	for _, l := range left {
		bad("policy %s is left over for %s (R26.3)", l, m.Owner())
	}
	slices.Sort(problems)
	return slices.Compact(problems), nil
}

func (a *Manifest) checkTable(ctx context.Context, q catalog.Querier, name string, runtime []string) ([]string, error) {
	t := a.Audited[name]
	full := qualify(name)
	var out []string
	cols := map[string]string{} // column -> type
	rows, err := q.Query(ctx, `SELECT a.attname::text, pg_catalog.format_type(a.atttypid, a.atttypmod)
		FROM pg_catalog.pg_attribute a WHERE a.attrelid = pg_catalog.to_regclass($1) AND a.attnum > 0 AND NOT a.attisdropped`, full)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var c, typ string
		if err := rows.Scan(&c, &typ); err != nil {
			return nil, err
		}
		cols[c] = typ
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(cols) == 0 {
		return []string{fmt.Sprintf("audited table %s does not exist", name)}, nil
	}
	if cols["tenant_id"] != "uuid" {
		out = append(out, fmt.Sprintf("audited table %s has no uuid tenant_id", name))
	}
	if cols[t.SubjectIDColumn] != "uuid" {
		out = append(out, fmt.Sprintf("audited table %s: subject_id_column %s is not a uuid column", name, t.SubjectIDColumn))
	}
	for _, c := range t.AuditedColumns {
		if _, ok := cols[c]; !ok {
			out = append(out, fmt.Sprintf("audited table %s: audited column %s does not exist", name, c))
		}
	}
	writers, err := strs(ctx, q, `SELECT r FROM unnest($2::text[]) r
		WHERE pg_catalog.has_any_column_privilege(r, $1, 'INSERT')
		   OR pg_catalog.has_any_column_privilege(r, $1, 'UPDATE')
		   OR pg_catalog.has_table_privilege(r, $1, 'DELETE')
		ORDER BY 1`, full, runtime)
	if err != nil {
		return nil, err
	}
	declared := slices.Sorted(slices.Values(t.WriterRoles))
	if !slices.Equal(writers, declared) {
		out = append(out, fmt.Sprintf("audited table %s: writer_roles %v, but the catalogue lets %v write it", name, declared, writers))
	}
	updatable, err := strs(ctx, q, `SELECT DISTINCT a.attname::text
		FROM pg_catalog.pg_attribute a CROSS JOIN unnest($2::text[]) r
		WHERE a.attrelid = pg_catalog.to_regclass($1) AND a.attnum > 0 AND NOT a.attisdropped
		  AND pg_catalog.has_column_privilege(r, a.attrelid, a.attnum, 'UPDATE')
		ORDER BY 1`, full, runtime)
	if err != nil {
		return nil, err
	}
	derived := a.DerivedColumns(name)
	for _, c := range derived {
		if _, ok := cols[c]; !ok {
			out = append(out, fmt.Sprintf("audited table %s: derived column %s does not exist", name, c))
		}
	}
	for _, c := range updatable {
		if !slices.Contains(t.AuditedColumns, c) && !slices.Contains(derived, c) {
			out = append(out, fmt.Sprintf("audited table %s: column %s may be updated but is not in audited_columns", name, c))
		}
	}
	// The commit check is a row trigger, and TRUNCATE fires no row trigger:
	// a runtime role holding it could empty the table with no entry
	// (TICK-428 review, carried to TICK-452).
	truncaters, err := strs(ctx, q, `SELECT r FROM unnest($2::text[]) r
		WHERE pg_catalog.has_table_privilege(r, $1, 'TRUNCATE') ORDER BY 1`, full, runtime)
	if err != nil {
		return nil, err
	}
	for _, r := range truncaters {
		out = append(out, fmt.Sprintf("audited table %s: runtime role %s holds TRUNCATE, which the commit-check trigger does not see", name, r))
	}
	return out, nil
}

// r29Query is ADR-004-E5's R29 query verbatim, with $1 the audited tables:
// every foreign key on one of them whose delete or update action is not NO
// ACTION (a) or RESTRICT (r). conparentid = 0 keeps a partition's inherited
// copy out, so a partitioned table is checked once, on its parent.
const r29Query = `SELECT c.conrelid::regclass, c.conname, c.confdeltype, c.confupdtype
  FROM pg_constraint c
 WHERE c.contype = 'f' AND c.conparentid = 0
   AND c.conrelid = ANY ($1::regclass[])
   AND (c.confdeltype NOT IN ('a','r') OR c.confupdtype NOT IN ('a','r'))`

// fkAction names a pg_constraint confdeltype / confupdtype code.
func fkAction(code string) string {
	switch code {
	case "a":
		return "NO ACTION"
	case "r":
		return "RESTRICT"
	case "c":
		return "CASCADE"
	case "n":
		return "SET NULL"
	case "d":
		return "SET DEFAULT"
	}
	return code
}

// checkFKActions is R29 (ADR-004-E5 D3). An audited table that does not
// exist is checkTable's report; it is left out of the list here, because a
// regclass cast of a missing name would fail the whole check.
func (a *Manifest) checkFKActions(ctx context.Context, q catalog.Querier) ([]string, error) {
	var names []string
	for _, name := range a.TableNames() {
		names = append(names, qualify(name))
	}
	existing, err := strs(ctx, q, `SELECT n FROM unnest($1::text[]) n WHERE pg_catalog.to_regclass(n) IS NOT NULL ORDER BY 1`, names)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT conrelid::text, conname::text, confdeltype::text, confupdtype::text
		FROM (`+r29Query+`) r ORDER BY 1, 2`, existing)
	if err != nil {
		return nil, err
	}
	type fk struct{ table, name, del, upd string }
	fks, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (fk, error) {
		var f fk
		return f, r.Scan(&f.table, &f.name, &f.del, &f.upd)
	})
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range fks {
		out = append(out, fmt.Sprintf("audited table %s: foreign key %s has ON DELETE %s ON UPDATE %s; R29 allows only NO ACTION or RESTRICT",
			f.table, f.name, fkAction(f.del), fkAction(f.upd)))
	}
	return out, nil
}

// trigger is one audit_commit_check trigger as the catalogue holds it.
type trigger struct {
	table, name              string
	tgtype                   int16
	deferrable, initDeferred bool
	constraint               bool
	enabled                  string
	columns, args            []string
}

// pg_trigger.tgtype bits (src/include/catalog/pg_trigger.h).
const (
	tgRow      = 1 << 0
	tgBefore   = 1 << 1
	tgInsert   = 1 << 2
	tgDelete   = 1 << 3
	tgUpdate   = 1 << 4
	tgTruncate = 1 << 5
	tgInstead  = 1 << 6
)

func (a *Manifest) checkTriggers(ctx context.Context, q catalog.Querier) ([]string, error) {
	rows, err := q.Query(ctx, `
		SELECT n.nspname || '.' || c.relname, t.tgname::text, t.tgtype, t.tgdeferrable, t.tginitdeferred,
		       t.tgconstraint <> 0, t.tgenabled::text,
		       ARRAY(SELECT a.attname::text FROM unnest(t.tgattr::int2[]) u(attnum)
		             JOIN pg_catalog.pg_attribute a ON a.attrelid = t.tgrelid AND a.attnum = u.attnum ORDER BY 1),
		       pg_catalog.string_to_array(pg_catalog.encode(t.tgargs, 'escape'), '\000')
		FROM pg_catalog.pg_trigger t
		JOIN pg_catalog.pg_proc p ON p.oid = t.tgfoid
		JOIN pg_catalog.pg_class c ON c.oid = t.tgrelid
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE p.proname = $1 AND NOT t.tgisinternal
		ORDER BY 1, 2`, TriggerFunction)
	if err != nil {
		return nil, err
	}
	trigs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (trigger, error) {
		var tr trigger
		err := r.Scan(&tr.table, &tr.name, &tr.tgtype, &tr.deferrable, &tr.initDeferred, &tr.constraint, &tr.enabled, &tr.columns, &tr.args)
		// tgargs ends with a NUL, so the split ends with an empty element.
		if n := len(tr.args); n > 0 && tr.args[n-1] == "" {
			tr.args = tr.args[:n-1]
		}
		return tr, err
	})
	if err != nil {
		return nil, err
	}
	byTable := map[string][]trigger{}
	for _, tr := range trigs {
		byTable[tr.table] = append(byTable[tr.table], tr)
	}
	var out []string
	attached := map[string]bool{}
	for _, name := range a.TableNames() {
		t := a.Audited[name]
		full := qualify(name)
		if !t.Attached {
			continue
		}
		attached[full] = true
		got := byTable[full]
		if len(got) != 1 {
			out = append(out, fmt.Sprintf("%s is attached: true but has %d %s triggers, want 1", name, len(got), TriggerFunction))
			continue
		}
		out = append(out, checkTrigger(name, t, got[0])...)
	}
	for table, ts := range byTable {
		if attached[table] {
			continue
		}
		for _, tr := range ts {
			out = append(out, fmt.Sprintf("trigger %s on %s calls %s, but the table is not attached: true in db/audited-tables.yaml", tr.name, table, TriggerFunction))
		}
	}
	return out, nil
}

func checkTrigger(name string, t Table, tr trigger) []string {
	var out []string
	bad := func(format string, args ...any) {
		out = append(out, fmt.Sprintf("trigger %s on %s: ", tr.name, name)+fmt.Sprintf(format, args...))
	}
	want := int16(tgRow | tgInsert | tgDelete)
	if len(t.AuditedColumns) > 0 {
		want |= tgUpdate
	}
	if tr.tgtype != want {
		bad("events %s, want %s", events(tr.tgtype), events(want))
	}
	if !tr.constraint || !tr.deferrable || !tr.initDeferred {
		bad("must be a CONSTRAINT TRIGGER, DEFERRABLE INITIALLY DEFERRED")
	}
	if tr.enabled != "O" && tr.enabled != "A" {
		bad("is not enabled (tgenabled %q)", tr.enabled)
	}
	cols := slices.Sorted(slices.Values(t.AuditedColumns))
	if !slices.Equal(tr.columns, cols) {
		bad("UPDATE OF %v, want exactly the audited columns %v", tr.columns, cols)
	}
	if wantArgs := []string{t.SubjectType, t.SubjectIDColumn}; !slices.Equal(tr.args, wantArgs) {
		bad("arguments %q, want %q", tr.args, wantArgs)
	}
	return out
}

func events(tgtype int16) string {
	var e []string
	if tgtype&tgBefore != 0 {
		e = append(e, "BEFORE")
	} else if tgtype&tgInstead != 0 {
		e = append(e, "INSTEAD OF")
	} else {
		e = append(e, "AFTER")
	}
	for _, b := range []struct {
		bit  int16
		name string
	}{{tgInsert, "INSERT"}, {tgDelete, "DELETE"}, {tgUpdate, "UPDATE"}, {tgTruncate, "TRUNCATE"}} {
		if tgtype&b.bit != 0 {
			e = append(e, b.name)
		}
	}
	if tgtype&tgRow != 0 {
		e = append(e, "FOR EACH ROW")
	} else {
		e = append(e, "FOR EACH STATEMENT")
	}
	return strings.Join(e, " ")
}

// PlanCacheSetting is the proconfig entry every audit_commit_check function
// must carry (ADR-004-E3 decision 1): plpgsql then plans the probe on every
// call, with its locals as constants, instead of reusing a generic plan
// cached while the partition was young.
const PlanCacheSetting = "plan_cache_mode=force_custom_plan"

// checkFunctionConfig reports every function named TriggerFunction, in any
// schema, whose proconfig lacks PlanCacheSetting, and reports it missing
// when there is none: checkTriggers matches triggers by function name, so a
// copy in another schema could carry the trigger and must carry the clause
// too.
func checkFunctionConfig(ctx context.Context, q catalog.Querier) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT p.oid::regprocedure::text, NOT (coalesce(p.proconfig, '{}') @> ARRAY[$2::text])
		FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
		WHERE p.proname = $1 AND n.nspname !~ '^pg_' AND n.nspname <> 'information_schema'
		ORDER BY 1`, TriggerFunction, PlanCacheSetting)
	if err != nil {
		return nil, err
	}
	type fn struct {
		name    string
		missing bool
	}
	fns, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (fn, error) {
		var f fn
		return f, r.Scan(&f.name, &f.missing)
	})
	if err != nil {
		return nil, err
	}
	if len(fns) == 0 {
		return []string{fmt.Sprintf("function %s() does not exist", TriggerFunction)}, nil
	}
	var out []string
	for _, f := range fns {
		if f.missing {
			out = append(out, fmt.Sprintf("function %s has no SET %s in pg_proc.proconfig (ADR-004-E3)", f.name, PlanCacheSetting))
		}
	}
	return out, nil
}

func (a *Manifest) checkWriters(ctx context.Context, q catalog.Querier) ([]string, error) {
	var out []string
	log := "public." + LogTable
	for _, w := range a.Writers() {
		missing, err := strs(ctx, q, `
			SELECT 'SELECT (' || c || ')' FROM unnest($3::text[]) c WHERE NOT pg_catalog.has_column_privilege($1, $2, c, 'SELECT')
			UNION ALL
			SELECT 'INSERT (' || c || ')' FROM unnest($4::text[]) c WHERE NOT pg_catalog.has_column_privilege($1, $2, c, 'INSERT')
			UNION ALL
			SELECT want_cmd || ' policy' FROM unnest(ARRAY['SELECT', 'INSERT']) want_cmd
			WHERE NOT EXISTS (SELECT 1 FROM pg_catalog.pg_policies p
			                  WHERE p.schemaname = 'public' AND p.tablename = $5 AND p.cmd = want_cmd AND $1 = ANY (p.roles))
			ORDER BY 1`, w, log, ProbeColumns(), a.insertColumns(), LogTable)
		if err != nil {
			return nil, err
		}
		for _, m := range missing {
			out = append(out, fmt.Sprintf("writer role %s cannot run the commit check or append: no %s on %s", w, m, log))
		}
	}
	return out, nil
}

// checkDiffReaders is A1-9. Runtime roles are every manifest role but the
// owner, which owns audit_log and so holds every privilege. A partition
// inherits no grant from its parent, so a grant on one is reported even when
// it names no diff column: queried directly, a partition is outside the
// parent's grants and the reader's pool alike.
func checkDiffReaders(ctx context.Context, q catalog.Querier, runtime []string) ([]string, error) {
	var out []string
	readers, err := strs(ctx, q, `WITH RECURSIVE tree(oid) AS (
			SELECT pg_catalog.to_regclass($1)::oid
			UNION SELECT i.inhrelid FROM pg_catalog.pg_inherits i JOIN tree ON i.inhparent = tree.oid)
		SELECT 'runtime role ' || r || ' holds SELECT on ' || n.nspname || '.' || c.relname || '.' || a.attname
		       || '; only ' || $4 || ' may read it (ADR-004-A1 A1-9)'
		FROM tree JOIN pg_catalog.pg_class c ON c.oid = tree.oid
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_catalog.pg_attribute a ON a.attrelid = c.oid AND a.attname = ANY ($3::text[]) AND NOT a.attisdropped
		CROSS JOIN unnest($2::text[]) r
		WHERE r <> $4 AND pg_catalog.has_column_privilege(r, c.oid, a.attnum, 'SELECT')
		ORDER BY 1`, "public."+LogTable, runtime, DiffColumns(), ReaderRole)
	if err != nil {
		return nil, err
	}
	out = append(out, readers...)
	direct, err := strs(ctx, q, `SELECT 'runtime role ' || r || ' holds a privilege directly on partition ' || n.nspname || '.' || c.relname
		       || ' (ADR-004-A1 A1-9)'
		FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		CROSS JOIN unnest($1::text[]) r
		WHERE c.relispartition
		  AND (pg_catalog.has_table_privilege(r, c.oid, 'SELECT, INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER')
		       OR pg_catalog.has_any_column_privilege(r, c.oid, 'SELECT, INSERT, UPDATE, REFERENCES'))
		ORDER BY 1`, runtime)
	if err != nil {
		return nil, err
	}
	out = append(out, direct...)
	rows, err := q.Query(ctx, `SELECT coalesce((SELECT ARRAY(SELECT CASE WHEN r = 0 THEN 'public' ELSE pg_catalog.pg_get_userbyid(r)::text END
		FROM unnest(p.polroles) r ORDER BY 1)
		FROM pg_catalog.pg_policy p WHERE p.polrelid = pg_catalog.to_regclass($1) AND p.polname = $2), '{}'::text[])`,
		"public."+LogTable, SelectPolicy)
	if err != nil {
		return nil, err
	}
	got, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[[]string])
	if err != nil {
		return nil, err
	}
	if want := SelectPolicyRoles(); !slices.Equal(got, want) {
		out = append(out, fmt.Sprintf("policy %s on %s is TO %v, want exactly %v (ADR-004-A1 A1-3, A1-9)", SelectPolicy, LogTable, got, want))
	}
	return out, nil
}

func qualify(name string) string {
	s, t, err := grants.SplitTable(name)
	if err != nil {
		return name
	}
	return s + "." + t
}

func strs(ctx context.Context, q catalog.Querier, sql string, args ...any) ([]string, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// platformTrigger is one platform_audit_commit_check trigger as the
// catalogue holds it.
type platformTrigger struct {
	trigger
	when string
}

// PlatformWriter is the one role that may hold a write privilege a platform
// commit check covers (A3-10 rule (i)): only it can INSERT the entry the
// check looks for.
const PlatformWriter = "nava_onboard"

// checkPlatform is CI-A3 for the platform: section (ADR-004-A3 A3-10).
// runtime are the roles other than the owner.
func (a *Manifest) checkPlatform(ctx context.Context, q catalog.Querier, runtime []string) ([]string, error) {
	var out []string
	for _, name := range a.PlatformTableNames() {
		t := a.Platform[name]
		var exists, keyed bool
		rows, err := q.Query(ctx, `SELECT pg_catalog.to_regclass($1) IS NOT NULL,
			EXISTS (SELECT 1 FROM pg_catalog.pg_attribute WHERE attrelid = pg_catalog.to_regclass($1)
			        AND attname = $2 AND attnum > 0 AND NOT attisdropped)`, qualify(name), t.KeyColumn)
		if err != nil {
			return nil, err
		}
		if err := pgxScanOne(rows, &exists, &keyed); err != nil {
			return nil, err
		}
		switch {
		case !exists:
			out = append(out, fmt.Sprintf("platform table %s does not exist", name))
		case !keyed:
			out = append(out, fmt.Sprintf("platform table %s: key_column %s does not exist", name, t.KeyColumn))
		}
		if exists {
			w, err := a.checkPlatformWrites(ctx, q, name, runtime)
			if err != nil {
				return nil, err
			}
			out = append(out, w...)
		}
	}
	rows, err := q.Query(ctx, `
		SELECT n.nspname || '.' || c.relname, t.tgname::text, t.tgtype, t.tgdeferrable, t.tginitdeferred,
		       t.tgconstraint <> 0, t.tgenabled::text,
		       ARRAY(SELECT a.attname::text FROM unnest(t.tgattr::int2[]) u(attnum)
		             JOIN pg_catalog.pg_attribute a ON a.attrelid = t.tgrelid AND a.attnum = u.attnum ORDER BY 1),
		       pg_catalog.string_to_array(pg_catalog.encode(t.tgargs, 'escape'), '\000'),
		       CASE WHEN t.tgqual IS NULL THEN ''
		            ELSE coalesce(substring(pg_catalog.pg_get_triggerdef(t.oid) FROM ' WHEN \((.*)\) EXECUTE '), '?') END
		FROM pg_catalog.pg_trigger t
		JOIN pg_catalog.pg_proc p ON p.oid = t.tgfoid
		JOIN pg_catalog.pg_class c ON c.oid = t.tgrelid
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE p.proname = $1 AND NOT t.tgisinternal
		ORDER BY 1, 2`, PlatformTriggerFunction)
	if err != nil {
		return nil, err
	}
	trigs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (platformTrigger, error) {
		var tr platformTrigger
		err := r.Scan(&tr.table, &tr.name, &tr.tgtype, &tr.deferrable, &tr.initDeferred, &tr.constraint, &tr.enabled,
			&tr.columns, &tr.args, &tr.when)
		if n := len(tr.args); n > 0 && tr.args[n-1] == "" {
			tr.args = tr.args[:n-1]
		}
		return tr, err
	})
	if err != nil {
		return nil, err
	}
	byTable := map[string][]platformTrigger{}
	for _, tr := range trigs {
		byTable[tr.table] = append(byTable[tr.table], tr)
	}
	attached := map[string]bool{}
	for _, name := range a.PlatformTableNames() {
		t := a.Platform[name]
		if !t.Attached {
			continue
		}
		full := qualify(name)
		attached[full] = true
		var want, got []string
		for _, tr := range t.Triggers {
			want = append(want, tr.signature(t))
		}
		for _, tr := range byTable[full] {
			got = append(got, tr.signature())
			if !tr.constraint || !tr.deferrable || !tr.initDeferred {
				out = append(out, fmt.Sprintf("trigger %s on %s: must be a CONSTRAINT TRIGGER, DEFERRABLE INITIALLY DEFERRED", tr.name, name))
			}
			if tr.enabled != "O" && tr.enabled != "A" {
				out = append(out, fmt.Sprintf("trigger %s on %s: is not enabled (tgenabled %q)", tr.name, name, tr.enabled))
			}
		}
		slices.Sort(want)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			out = append(out, fmt.Sprintf("platform table %s: %s triggers %q, want exactly %q (db/audited-tables.yaml platform:)",
				name, PlatformTriggerFunction, got, want))
		}
	}
	for table, ts := range byTable {
		if attached[table] {
			continue
		}
		for _, tr := range ts {
			out = append(out, fmt.Sprintf("trigger %s on %s calls %s, but the table is not attached: true under platform: in db/audited-tables.yaml",
				tr.name, table, PlatformTriggerFunction))
		}
	}
	return out, nil
}

// checkPlatformWrites is A3-10 rules (i) and (ii) for one existing platform
// table. Per runtime role it finds the write privileges held: INSERT on any
// column, DELETE, and UPDATE on any column (with the columns it covers). A
// privilege is checked when some manifest trigger has its event and, for
// UPDATE, either no UPDATE OF list or a column of it the role may update.
// Rule (i): a checked privilege held by a role other than PlatformWriter
// fails. Rule (ii): an unchecked privilege needs a mirror_exempt entry for
// that role and privilege with a reason (the manifest load requires a
// reason, and the entry here also refuses an empty one). An UPDATE entry
// covers only the columns in its columns: list (none listed covers every
// column), so a later UPDATE grant on another unchecked column fails until
// the manifest names it. TRUNCATE fires no row trigger, so any runtime role
// holding it is refused and no mirror_exempt entry can excuse it.
func (a *Manifest) checkPlatformWrites(ctx context.Context, q catalog.Querier, name string, runtime []string) ([]string, error) {
	t := a.Platform[name]
	full := qualify(name)
	var out []string
	for _, role := range runtime {
		updCols, err := strs(ctx, q, `SELECT a.attname::text FROM pg_catalog.pg_attribute a
			WHERE a.attrelid = pg_catalog.to_regclass($1) AND a.attnum > 0 AND NOT a.attisdropped
			  AND pg_catalog.has_column_privilege($2, a.attrelid, a.attnum, 'UPDATE') ORDER BY 1`, full, role)
		if err != nil {
			return nil, err
		}
		var ins, del, trunc bool
		rows, err := q.Query(ctx, `SELECT pg_catalog.has_any_column_privilege($1, $2, 'INSERT'),
			pg_catalog.has_table_privilege($1, $2, 'DELETE'),
			pg_catalog.has_table_privilege($1, $2, 'TRUNCATE')`, role, full)
		if err != nil {
			return nil, err
		}
		if err := pgxScanOne(rows, &ins, &del, &trunc); err != nil {
			return nil, err
		}
		// TRUNCATE fires no row trigger, so no runtime role may hold it, the
		// PlatformWriter included.
		if trunc {
			out = append(out, fmt.Sprintf("platform table %s: runtime role %s holds TRUNCATE, which no row trigger sees (A3-10)", name, role))
		}
		// UPDATE is judged per column: a column is checked only when a trigger
		// fires on it; the rest fall under rule (ii).
		var checkedCols, uncheckedCols []string
		for _, c := range updCols {
			if t.checks("UPDATE", []string{c}) {
				checkedCols = append(checkedCols, c)
			} else {
				uncheckedCols = append(uncheckedCols, c)
			}
		}
		for _, priv := range platformEvents {
			switch priv {
			case "INSERT", "DELETE":
				if (priv == "INSERT" && !ins) || (priv == "DELETE" && !del) {
					continue
				}
				if t.checks(priv, nil) {
					if role != PlatformWriter {
						out = append(out, fmt.Sprintf("platform table %s: role %s holds %s, which a %s trigger checks; only %s may (A3-10 rule (i))",
							name, role, priv, PlatformTriggerFunction, PlatformWriter))
					}
				} else if !t.mirrorExempt(role, priv) {
					out = append(out, fmt.Sprintf("platform table %s: role %s holds %s, which no %s trigger checks, and db/audited-tables.yaml has no mirror_exempt entry with a reason for it (A3-10 rule (ii))",
						name, role, priv, PlatformTriggerFunction))
				}
			case "UPDATE":
				if len(checkedCols) > 0 && role != PlatformWriter {
					out = append(out, fmt.Sprintf("platform table %s: role %s holds UPDATE, which a %s trigger checks; only %s may (A3-10 rule (i))",
						name, role, PlatformTriggerFunction, PlatformWriter))
				}
				if bare := t.unexemptedUpdateCols(role, uncheckedCols); len(bare) > 0 {
					out = append(out, fmt.Sprintf("platform table %s: role %s holds UPDATE, which no %s trigger checks on column(s) %s, and db/audited-tables.yaml has no mirror_exempt entry with a reason for it (A3-10 rule (ii))",
						name, role, PlatformTriggerFunction, strings.Join(bare, ", ")))
				}
			}
		}
	}
	return out, nil
}

// checks reports whether one of t's triggers fires on priv by a role that may
// update updCols: an UPDATE OF trigger fires only if the role can update one
// of its columns.
func (t PlatformTable) checks(priv string, updCols []string) bool {
	if !t.Attached {
		return false
	}
	for _, tr := range t.Triggers {
		if !slices.Contains(tr.Events, priv) {
			continue
		}
		if priv != "UPDATE" || len(tr.UpdateOf) == 0 {
			return true
		}
		for _, c := range tr.UpdateOf {
			if slices.Contains(updCols, c) {
				return true
			}
		}
	}
	return false
}

// mirrorExempt reports whether t lists (role, priv) with a reason.
func (t PlatformTable) mirrorExempt(role, priv string) bool {
	return slices.ContainsFunc(t.MirrorExempt, func(e MirrorExemption) bool {
		return e.Role == role && e.Privilege == priv && strings.TrimSpace(e.Reason) != ""
	})
}

// unexemptedUpdateCols returns the columns of cols that no reasoned UPDATE
// mirror_exempt entry for role covers. An entry with no columns: list covers
// every column.
func (t PlatformTable) unexemptedUpdateCols(role string, cols []string) []string {
	var bare []string
	for _, c := range cols {
		if !slices.ContainsFunc(t.MirrorExempt, func(e MirrorExemption) bool {
			return e.Role == role && e.Privilege == "UPDATE" && strings.TrimSpace(e.Reason) != "" &&
				(len(e.Columns) == 0 || slices.Contains(e.Columns, c))
		}) {
			bare = append(bare, c)
		}
	}
	return bare
}

// signature is the catalogue trigger's shape in PlatformTrigger.signature's
// form; a BEFORE, INSTEAD OF, statement-level or TRUNCATE trigger never
// matches one.
func (tr platformTrigger) signature() string {
	if tr.tgtype&(tgBefore|tgInstead|tgTruncate) != 0 || tr.tgtype&tgRow == 0 {
		return events(tr.tgtype)
	}
	var ev []string
	for _, b := range []struct {
		bit  int16
		name string
	}{{tgInsert, "INSERT"}, {tgDelete, "DELETE"}, {tgUpdate, "UPDATE"}} {
		if tr.tgtype&b.bit != 0 {
			ev = append(ev, b.name)
		}
	}
	return triggerSignature(ev, tr.columns, tr.when, tr.args)
}

func pgxScanOne(rows pgx.Rows, dst ...any) error {
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return err
		}
		return pgx.ErrNoRows
	}
	if err := rows.Scan(dst...); err != nil {
		return err
	}
	rows.Close()
	return rows.Err()
}
