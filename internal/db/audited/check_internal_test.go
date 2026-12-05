package audited

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

// events spells every trigger type CI-A3 can report, so a wrong trigger is
// named in the problem as PostgreSQL would declare it.
func TestEvents(t *testing.T) {
	for tgtype, want := range map[int16]string{
		tgRow | tgInsert | tgDelete | tgUpdate:      "AFTER INSERT DELETE UPDATE FOR EACH ROW",
		tgBefore | tgRow | tgInsert:                 "BEFORE INSERT FOR EACH ROW",
		tgInstead | tgRow | tgUpdate:                "INSTEAD OF UPDATE FOR EACH ROW",
		tgTruncate:                                  "AFTER TRUNCATE FOR EACH STATEMENT",
		tgInsert | tgDelete | tgUpdate | tgTruncate: "AFTER INSERT DELETE UPDATE TRUNCATE FOR EACH STATEMENT",
	} {
		if got := events(tgtype); got != want {
			t.Errorf("events(%d) = %q, want %q", tgtype, got, want)
		}
	}
}

func TestFKAction(t *testing.T) {
	for code, want := range map[string]string{
		"a": "NO ACTION", "r": "RESTRICT", "c": "CASCADE", "n": "SET NULL", "d": "SET DEFAULT", "x": "x",
	} {
		if got := fkAction(code); got != want {
			t.Errorf("fkAction(%q) = %q, want %q", code, got, want)
		}
	}
}

// A trigger that departs from the manifest in each way CI-A3 checks is
// reported once per departure; the expected trigger reports nothing.
func TestCheckTrigger(t *testing.T) {
	table := Table{AuditedColumns: []string{"data", "state"}, SubjectType: "record", SubjectIDColumn: "id"}
	good := trigger{
		table: "public.records", name: "records_audit_commit_check",
		tgtype: tgRow | tgInsert | tgDelete | tgUpdate, deferrable: true, initDeferred: true, constraint: true,
		enabled: "O", columns: []string{"data", "state"}, args: []string{"record", "id"},
	}
	if p := checkTrigger("records", table, good); len(p) != 0 {
		t.Fatalf("the expected trigger: %v", p)
	}
	always := good
	always.enabled = "A"
	if p := checkTrigger("records", table, always); len(p) != 0 {
		t.Fatalf("an ENABLE ALWAYS trigger: %v", p)
	}
	// With no audited columns the trigger must not fire on UPDATE.
	insertOnly := good
	insertOnly.tgtype, insertOnly.columns = tgRow|tgInsert|tgDelete, nil
	if p := checkTrigger("records", Table{SubjectType: "record", SubjectIDColumn: "id"}, insertOnly); len(p) != 0 {
		t.Fatalf("an insert/delete trigger for a table with no audited columns: %v", p)
	}

	bad := good
	bad.tgtype = tgBefore | tgRow | tgInsert
	bad.deferrable = false
	bad.enabled = "D"
	bad.columns = []string{"data"}
	bad.args = []string{"record"}
	p := checkTrigger("records", table, bad)
	wants := []string{
		"events BEFORE INSERT FOR EACH ROW, want AFTER INSERT DELETE UPDATE FOR EACH ROW",
		"must be a CONSTRAINT TRIGGER, DEFERRABLE INITIALLY DEFERRED",
		`is not enabled (tgenabled "D")`,
		"UPDATE OF [data], want exactly the audited columns [data state]",
		`arguments ["record"], want ["record" "id"]`,
	}
	if len(p) != len(wants) {
		t.Fatalf("problems %q, want %d", p, len(wants))
	}
	for i, w := range wants {
		if !strings.HasPrefix(p[i], "trigger records_audit_commit_check on records: ") || !strings.HasSuffix(p[i], w) {
			t.Errorf("problem %d = %q, want it to end with %q", i, p[i], w)
		}
	}
}

// qualify adds the public schema, and leaves a name it cannot split alone
// (Validate has already reported it).
func TestQualify(t *testing.T) {
	got := []string{qualify("records"), qualify("public.records"), qualify("a.b.c")}
	if want := []string{"public.records", "public.records", "a.b.c"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("qualify = %q, want %q", got, want)
	}
}

// A3-10: a catalogue trigger and its manifest entry give the same signature,
// whatever order the manifest lists events in; a BEFORE, statement-level or
// TRUNCATE trigger never does.
func TestPlatformTriggerSignature(t *testing.T) {
	t.Parallel()
	pt := PlatformTable{SubjectType: "tenant", KeyColumn: "id"}
	cases := []struct {
		man PlatformTrigger
		cat platformTrigger
	}{
		{PlatformTrigger{Events: []string{"UPDATE", "DELETE", "INSERT"}},
			platformTrigger{trigger: trigger{tgtype: tgRow | tgInsert | tgDelete | tgUpdate, args: []string{"tenant", "id"}}}},
		{PlatformTrigger{Events: []string{"UPDATE"}, UpdateOf: []string{"state"}, When: "(old.state IS DISTINCT FROM new.state)"},
			platformTrigger{trigger: trigger{tgtype: tgRow | tgUpdate, columns: []string{"state"}, args: []string{"tenant", "id"}},
				when: "(old.state IS DISTINCT FROM new.state)"}},
	}
	for _, c := range cases {
		if m, g := c.man.signature(pt), c.cat.signature(); m != g {
			t.Errorf("manifest %q != catalogue %q", m, g)
		}
	}
	want := PlatformTrigger{Events: []string{"INSERT"}}.signature(pt)
	for _, tg := range []int16{tgRow | tgBefore | tgInsert, tgInsert, tgRow | tgInsert | tgTruncate} {
		if got := (platformTrigger{trigger: trigger{tgtype: tg, args: []string{"tenant", "id"}}}).signature(); got == want {
			t.Errorf("tgtype %d matches %q", tg, want)
		}
	}
	if got := (platformTrigger{trigger: trigger{tgtype: tgRow | tgInsert, args: []string{"tenant", "tenant_id"}}}).signature(); got == want {
		t.Errorf("other key column matches %q", want)
	}
}

func TestUnexemptedUpdateCols(t *testing.T) {
	entry := func(role, priv, reason string, cols ...string) MirrorExemption {
		return MirrorExemption{Role: role, Privilege: priv, Reason: reason, Columns: cols}
	}
	cases := []struct {
		name   string
		exempt []MirrorExemption
		role   string
		cols   []string
		want   []string
	}{
		{"listed column is covered", []MirrorExemption{entry("r", "UPDATE", "why", "a")}, "r", []string{"a", "b"}, []string{"b"}},
		{"no columns list covers every column", []MirrorExemption{entry("r", "UPDATE", "why")}, "r", []string{"a", "b"}, nil},
		{"blank reason covers nothing", []MirrorExemption{entry("r", "UPDATE", " ", "a")}, "r", []string{"a"}, []string{"a"}},
		{"other role covers nothing", []MirrorExemption{entry("x", "UPDATE", "why", "a")}, "r", []string{"a"}, []string{"a"}},
		{"DELETE entry covers no UPDATE column", []MirrorExemption{entry("r", "DELETE", "why")}, "r", []string{"a"}, []string{"a"}},
		{"two entries add up", []MirrorExemption{entry("r", "UPDATE", "why", "a"), entry("r", "UPDATE", "why", "b")}, "r", []string{"a", "b", "c"}, []string{"c"}},
	}
	for _, c := range cases {
		got := PlatformTable{MirrorExempt: c.exempt}.unexemptedUpdateCols(c.role, c.cols)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
