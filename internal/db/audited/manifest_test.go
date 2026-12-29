package audited_test

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/catalog"
	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
)

func grantManifest(t *testing.T) *grants.Manifest {
	t.Helper()
	m, err := grants.Parse(db.Grants())
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// The real manifest parses, and the effective grant manifest gives every
// writer exactly the R12 columns on audit_log, keeping nava_worker's sealer
// SELECT and giving nothing to a role that writes no audited table.
func TestLoadRealManifest(t *testing.T) {
	m, a, err := audited.Load(db.Grants(), db.AuditedTables())
	if err != nil {
		t.Fatal(err)
	}
	if got, want := a.Writers(), []string{"nava_app", "nava_onboard", "nava_worker"}; !slices.Equal(got, want) {
		t.Fatalf("writers = %v, want %v", got, want)
	}
	for _, w := range a.Writers() {
		log := m.Roles[w].Tables[audited.LogTable]
		if !sameSet(log["INSERT"], audited.InsertColumns()) {
			t.Errorf("%s INSERT on audit_log = %v, want the R10 columns", w, log["INSERT"])
		}
		for _, c := range audited.SelectColumns() {
			if !slices.Contains(log["SELECT"], c) {
				t.Errorf("%s SELECT on audit_log lacks %s", w, c)
			}
		}
	}
	// ADR-004-A1 A1-2 (inverted from P5-17): nava_app reads every reader
	// column but diff and diff_salt, which only nava_audit_reader holds
	// (A1-1). The merge still adds the commit-check columns to nava_app's.
	got := m.Roles["nava_app"].Tables[audited.LogTable]["SELECT"]
	for _, c := range audited.SelectColumns() {
		if !slices.Contains(got, c) {
			t.Errorf("nava_app SELECT on audit_log lacks %s: %v", c, got)
		}
	}
	for _, name := range m.RoleNames() {
		sel := m.Roles[name].Tables[audited.LogTable]["SELECT"]
		holds := slices.Contains(sel, "diff") || slices.Contains(sel, "diff_salt")
		if want := name == "nava_audit_reader"; holds != want {
			t.Errorf("%s SELECT on audit_log names diff or diff_salt = %v, want %v (A1-1, A1-2): %v", name, holds, want, sel)
		}
	}
	reader := m.Roles["nava_audit_reader"]
	if !sameSet(reader.Tables[audited.LogTable]["SELECT"], audited.ReaderColumns()) || len(reader.Tables[audited.LogTable]) != 1 {
		t.Errorf("nava_audit_reader on audit_log = %v, want SELECT on exactly the A1-1 columns", reader.Tables[audited.LogTable])
	}
	if slices.Contains(audited.ReaderColumns(), "txid") {
		t.Errorf("the A1-1 reader columns name txid")
	}
	if got := reader.Tables["entity_definition_versions"]; len(got) != 1 || !sameSet(got["SELECT"], []string{"tenant_id", "definition_id", "schema"}) {
		t.Errorf("nava_audit_reader on entity_definition_versions = %v, want SELECT (tenant_id, definition_id, schema)", got)
	}
	if len(reader.Tables) != 2 || len(reader.Functions) != 0 || !reader.PgBouncerLogin || !slices.Equal(reader.Attributes, []string{"LOGIN"}) {
		t.Errorf("nava_audit_reader = %+v, want LOGIN, pgbouncer_login and two tables only", reader)
	}
	if got := m.Roles["nava_onboard"].Tables[audited.LogTable]["SELECT"]; !sameSet(got, audited.SelectColumns()) {
		t.Errorf("nava_onboard SELECT on audit_log = %v, want exactly the commit-check columns", got)
	}
	if got := m.Roles["nava_onboard"].Tables[audited.LogTable]; len(got) != 2 {
		t.Errorf("nava_onboard on audit_log = %v, want INSERT and SELECT only", got)
	}
	raw := grantManifest(t)
	if w := raw.Roles["nava_worker"].Tables[audited.LogTable]; len(m.Roles["nava_worker"].Tables[audited.LogTable]["SELECT"]) != len(w["SELECT"]) {
		t.Errorf("nava_worker's sealer SELECT changed in the merge")
	}
	for _, r := range []string{"nava_groupsync", "nava_relay", "nava_purge", "nava_erasure", "nava_audit_reader", "nava_tenant_list", "nava_portal", "nava_rekey"} {
		if !reflect.DeepEqual(m.Roles[r], raw.Roles[r]) {
			t.Errorf("%s writes no audited table, but the merge changed its grants", r)
		}
	}
	// db/grants.yaml itself names no writer's R10 INSERT: it is generated.
	for _, w := range a.Writers() {
		if cols := raw.Roles[w].Tables[audited.LogTable]["INSERT"]; len(cols) > 0 {
			t.Errorf("db/grants.yaml lists %s INSERT on audit_log; it is generated from db/audited-tables.yaml", w)
		}
	}
}

// Merging leaves its input alone and is idempotent.
func TestMergeGrantsIdempotent(t *testing.T) {
	raw := grantManifest(t)
	before := grantManifest(t)
	a, err := audited.Parse(db.AuditedTables(), raw)
	if err != nil {
		t.Fatal(err)
	}
	once, err := a.MergeGrants(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(raw, before) {
		t.Fatal("MergeGrants modified its input")
	}
	twice, err := a.MergeGrants(once)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(once, twice) {
		t.Fatal("merging twice differs from merging once")
	}
}

// A table-level grant in db/grants.yaml stays table-level.
func TestMergeGrantsKeepsTableLevel(t *testing.T) {
	raw := grantManifest(t)
	r := raw.Roles["nava_app"]
	tables := map[string]map[string][]string{}
	maps.Copy(tables, r.Tables)
	tables[audited.LogTable] = map[string][]string{"SELECT": {}}
	r.Tables = tables
	raw.Roles["nava_app"] = r
	a, err := audited.Parse(db.AuditedTables(), raw)
	if err != nil {
		t.Fatal(err)
	}
	m, err := a.MergeGrants(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Roles["nava_app"].Tables[audited.LogTable]["SELECT"]; len(got) != 0 {
		t.Errorf("table-level SELECT became %v", got)
	}
}

func TestParseRejects(t *testing.T) {
	const good = `
audited:
  records:
    writer_roles: [nava_app]
    audited_columns: [data]
    subject_type: record
    subject_id_column: id
    attached: false
exempt:
  outbox: { reason: "transport" }
`
	if _, err := audited.Parse([]byte(good), grantManifest(t)); err != nil {
		t.Fatalf("good manifest: %v", err)
	}
	for name, tc := range map[string]struct{ yaml, want string }{
		"empty reason": {strings.Replace(good, `"transport"`, `"  "`, 1), "reason is required"},
		"unknown role": {strings.Replace(good, "[nava_app]", "[nava_nobody]", 1), "not a role in db/grants.yaml"},
		"owner writer": {strings.Replace(good, "[nava_app]", "[nava_migrator]", 1), "is the owner"},
		"no writers":   {strings.Replace(good, "[nava_app]", "[]", 1), "writer_roles is empty"},
		"repeated":     {strings.Replace(good, "[nava_app]", "[nava_app, nava_app]", 1), "writer_roles repeat"},
		"subject type": {strings.Replace(good, "subject_type: record", "subject_type: ticket", 1), "not registered"},
		"bad column":   {strings.Replace(good, "[data]", "[Data]", 1), "not a lower-case identifier"},
		"both lists":   {strings.Replace(good, "outbox:", "records:", 1), "also listed under exempt"},
		"the log":      {strings.Replace(good, "  records:", "  audit_log:", 1), "cannot audit itself"},
		"unknown key":  {strings.Replace(good, "attached: false", "attached: false\n    attach: true", 1), "attach"},
		"no audited":   {"audited: {}\nexempt:\n  outbox: { reason: \"transport\" }\n", "no audited tables"},
		"bad name":     {strings.Replace(good, "  records:", "  a.b.c:", 1), "audited: "},
		"dup columns":  {strings.Replace(good, "[data]", "[data, data]", 1), "audited_columns repeat"},
		"subject col":  {strings.Replace(good, "subject_id_column: id", "subject_id_column: Id", 1), `subject_id_column "Id"`},
		"bad exempt":   {strings.Replace(good, "outbox:", "a.b.c:", 1), "exempt: "},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := audited.Parse([]byte(tc.yaml), grantManifest(t))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

// The onboard pair is exactly the catalogue gate's pinned form, and the
// canonical pair names every other writer.
func TestPolicies(t *testing.T) {
	_, a, err := audited.Load(db.Grants(), db.AuditedTables())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]catalog.Policy{}
	for _, p := range a.Policies() {
		got[p.Name] = p.Policy
	}
	canonical := catalog.TenantPred("tenant_id")
	pinned := catalog.PinnedTenantPolicies()
	want := map[string]catalog.Policy{
		"audit_log_writer_insert":  {Cmd: "INSERT", Roles: "nava_app,nava_worker", Check: canonical},
		"audit_log_writer_select":  {Cmd: "SELECT", Roles: "nava_app,nava_worker", Qual: canonical},
		"audit_log_onboard_insert": pinned["public.audit_log.audit_log_onboard_insert"],
		"audit_log_onboard_select": pinned["public.audit_log.audit_log_onboard_select"],
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("policies = %v\nwant %v", got, want)
	}
}

func sameSet(a, b []string) bool {
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

// Load fails on either manifest it cannot parse.
func TestLoadRejectsBadInput(t *testing.T) {
	if _, _, err := audited.Load([]byte("roles: ["), db.AuditedTables()); err == nil {
		t.Error("Load accepted a grants manifest that is not YAML")
	}
	if _, _, err := audited.Load(db.Grants(), []byte("audited: {}")); err == nil || !strings.Contains(err.Error(), "no audited tables") {
		t.Errorf("Load of an empty audited manifest: %v", err)
	}
}

// TICK-1170: a column in AbsentLogColumns is left out of every writer's
// generated INSERT, so a run that stops before the migration adding it grants
// only columns that exist. With none listed the merge is unchanged.
func TestMergeGrantsAbsentLogColumns(t *testing.T) {
	m, err := grants.Parse(db.Grants())
	if err != nil {
		t.Fatal(err)
	}
	a, err := audited.Parse(db.AuditedTables(), m)
	if err != nil {
		t.Fatal(err)
	}
	// The writers' own lists from db/grants.yaml would put it back; strip
	// them as the test helper does.
	for name, r := range m.Roles {
		if privs, ok := r.Tables[audited.LogTable]; ok {
			tables := maps.Clone(r.Tables)
			p := make(map[string][]string, len(privs))
			for priv, cols := range privs {
				p[priv] = slices.DeleteFunc(slices.Clone(cols), func(c string) bool { return c == "diff_nul_escaped" })
			}
			tables[audited.LogTable] = p
			r.Tables = tables
			m.Roles[name] = r
		}
	}
	a.AbsentLogColumns = []string{"diff_nul_escaped"}
	merged, err := a.MergeGrants(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range a.Writers() {
		ins := merged.Roles[w].Tables[audited.LogTable]["INSERT"]
		if slices.Contains(ins, "diff_nul_escaped") {
			t.Errorf("%s INSERT names an absent column: %v", w, ins)
		}
		if !slices.Contains(ins, "diff_truncated") {
			t.Errorf("%s INSERT lost a present column: %v", w, ins)
		}
	}
}

// TICK-1216 (ADR-006-A3 U4, I3; E4-1 (a)): the derived class. A derived
// column is rebuilt from another column of its table, so a role may UPDATE it
// with no audit entry; it must therefore never be an audited column (it would
// enter the commit check's UPDATE OF list and the audit diff) nor a column the
// record payload reads (it would enter every entry's content and diff).
func TestParseDerived(t *testing.T) {
	const good = `
audited:
  records:
    writer_roles: [nava_worker]
    audited_columns: [data]
    subject_type: record
    subject_id_column: id
    attached: false
derived:
  records:
    columns: [px_num_1]
    reason: "rebuilt from data"
exempt:
  outbox: { reason: "transport" }
`
	a, err := audited.Parse([]byte(good), grantManifest(t))
	if err != nil {
		t.Fatalf("good manifest: %v", err)
	}
	if got := a.DerivedColumns("records"); !slices.Equal(got, []string{"px_num_1"}) {
		t.Errorf("DerivedColumns(records) = %v, want [px_num_1]", got)
	}
	if got := a.DerivedColumns("outbox"); len(got) != 0 {
		t.Errorf("DerivedColumns(outbox) = %v, want none", got)
	}
	for name, tc := range map[string]struct{ yaml, want string }{
		"in audit diff":   {strings.Replace(good, "audited_columns: [data]", "audited_columns: [data, px_num_1]", 1), "derived column px_num_1 is in audited_columns"},
		"in payload":      {strings.Replace(good, "columns: [px_num_1]", "columns: [px_num_1, state]", 1), "derived column state is a record payload column"},
		"data in payload": {strings.Replace(good, "columns: [px_num_1]", "columns: [data]", 1), "derived column data"},
		"no reason":       {strings.Replace(good, `"rebuilt from data"`, `" "`, 1), "derived.records: reason is required"},
		"no columns":      {strings.Replace(good, "columns: [px_num_1]", "columns: []", 1), "derived.records: columns is empty"},
		"repeat":          {strings.Replace(good, "columns: [px_num_1]", "columns: [px_num_1, px_num_1]", 1), "derived.records: columns repeat"},
		"bad column":      {strings.Replace(good, "columns: [px_num_1]", "columns: [Px]", 1), `derived column "Px" is not a lower-case identifier`},
		"not audited":     {strings.Replace(good, "derived:\n  records:", "derived:\n  outbox:", 1), "derived.outbox: not an audited table"},
		"unknown key":     {strings.Replace(good, `reason: "rebuilt from data"`, "reason: \"rebuilt from data\"\n    why: x", 1), "why"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := audited.Parse([]byte(tc.yaml), grantManifest(t))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

// TICK-1216: the real manifest's derived class is exactly records' promoted
// slots and their sort column (ADR-006-E4 E4-1 (a)), and db/grants.yaml lets
// only nava_worker UPDATE them (A3 U4).
func TestRealDerivedIsThePromotedSlots(t *testing.T) {
	m, a, err := audited.Load(db.Grants(), db.AuditedTables())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"px_list_at", "px_num_1", "px_num_2", "px_text_1", "px_text_2", "px_ts_1"}
	if got := slices.Sorted(slices.Values(a.DerivedColumns("records"))); !slices.Equal(got, want) {
		t.Errorf("derived columns of records = %v, want %v", got, want)
	}
	for _, name := range m.RoleNames() {
		upd := m.Roles[name].Tables["records"]["UPDATE"]
		for _, c := range want {
			if has := slices.Contains(upd, c); has != (name == "nava_worker") {
				t.Errorf("%s UPDATE (%s) on records = %v, want %v", name, c, has, name == "nava_worker")
			}
		}
	}
}

// ADR-004-A3 A3-10 (TICK-1266): the platform: section, and the real one.
func TestParsePlatform(t *testing.T) {
	const good = `
audited:
  records:
    writer_roles: [nava_app]
    audited_columns: [data]
    subject_type: record
    subject_id_column: id
    attached: false
platform:
  tenants:
    subject_type: tenant
    key_column: id
    attached: true
    triggers:
      - events: [INSERT]
      - events: [UPDATE]
        update_of: [state]
        when: "(old.state IS DISTINCT FROM new.state)"
    mirror_exempt:
      - { role: nava_app, privilege: UPDATE, columns: [time_zone], reason: "time_zone is not a lifecycle column" }
`
	a, err := audited.Parse([]byte(good), grantManifest(t))
	if err != nil {
		t.Fatalf("good manifest: %v", err)
	}
	if got := a.Platform["tenants"].Triggers[1]; got.When != "(old.state IS DISTINCT FROM new.state)" || !slices.Equal(got.UpdateOf, []string{"state"}) {
		t.Errorf("second trigger = %+v", got)
	}
	for name, tc := range map[string]struct{ yaml, want string }{
		"subject type":             {strings.Replace(good, "subject_type: tenant", "subject_type: record", 1), "not a platform subject type"},
		"key column":               {strings.Replace(good, "key_column: id", "key_column: Id", 1), `key_column "Id"`},
		"no triggers":              {good[:strings.Index(good, "    triggers:")] + "    triggers: []\n", "triggers is empty"},
		"no events":                {strings.Replace(good, "events: [INSERT]", "events: []", 1), "events is empty"},
		"bad event":                {strings.Replace(good, "events: [INSERT]", "events: [TRUNCATE]", 1), `event "TRUNCATE"`},
		"repeated event":           {strings.Replace(good, "events: [INSERT]", "events: [INSERT, INSERT]", 1), "events repeat"},
		"update_of alone":          {strings.Replace(good, "events: [UPDATE]", "events: [DELETE]", 1), "update_of without an UPDATE"},
		"update_of ident":          {strings.Replace(good, "[state]", "[State]", 1), `update_of column "State"`},
		"update_of repeat":         {strings.Replace(good, "[state]", "[state, state]", 1), "update_of repeats"},
		"when space":               {strings.Replace(good, `when: "(old`, `when: " (old`, 1), "surrounding space"},
		"same trigger":             {strings.Replace(good, "      - events: [INSERT]\n", "      - events: [INSERT]\n      - events: [INSERT]\n", 1), "repeats another trigger"},
		"exempt role":              {strings.Replace(good, "role: nava_app", "role: nava_nobody", 1), `role "nava_nobody"`},
		"exempt priv":              {strings.Replace(good, "privilege: UPDATE", "privilege: SELECT", 1), `privilege "SELECT"`},
		"exempt reason":            {strings.Replace(good, `"time_zone is not a lifecycle column"`, `" "`, 1), "reason is required"},
		"exempt no columns":        {strings.Replace(good, "columns: [time_zone], ", "", 1), "UPDATE entry needs columns"},
		"exempt empty columns":     {strings.Replace(good, "columns: [time_zone]", "columns: []", 1), "UPDATE entry needs columns"},
		"exempt column ident":      {strings.Replace(good, "[time_zone]", "[Time_Zone]", 1), `columns entry "Time_Zone"`},
		"exempt columns on DELETE": {strings.Replace(good, "privilege: UPDATE", "privilege: DELETE", 1), "columns is only allowed on an UPDATE"},
		"also audited":             {strings.Replace(good, "  tenants:", "  records:", 1), "also listed under audited"},
		"bad name":                 {strings.Replace(good, "  tenants:", "  a.b.c:", 1), "platform: "},
		"unknown key":              {strings.Replace(good, "attached: true", "attached: true\n    attach: true", 1), "attach"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := audited.Parse([]byte(tc.yaml), grantManifest(t))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
	exempt := good + "exempt:\n  tenants: { reason: \"x\" }\n"
	if _, err := audited.Parse([]byte(exempt), grantManifest(t)); err == nil || !strings.Contains(err.Error(), "also listed under exempt") {
		t.Errorf("platform and exempt: err = %v", err)
	}
}

func TestRealPlatformIsTheRegistry(t *testing.T) {
	_, a, err := audited.Load(db.Grants(), db.AuditedTables())
	if err != nil {
		t.Fatal(err)
	}
	wantTables := []string{"embedding_client_registry", "portal_address", "tenant_admin_group", "tenant_auditor_group", "tenant_email_domain", "tenant_identity_binding", "tenants"}
	if got := a.PlatformTableNames(); !slices.Equal(got, wantTables) {
		t.Fatalf("platform tables = %v, want %v (A3-11)", got, wantTables)
	}
	for _, name := range wantTables[1:] {
		p := a.Platform[name]
		if p.SubjectType != "tenant" || !p.Attached || len(p.Triggers) == 0 {
			t.Errorf("%s = %+v, want an attached tenant-subject table with triggers", name, p)
		}
		if _, exempt := a.Exempt[name]; exempt {
			t.Errorf("%s is under platform: and exempt:", name)
		}
	}
	if _, ok := a.Exempt["pending_invite"]; !ok {
		t.Error("pending_invite must stay exempt (A3-11)")
	}
	ten := a.Platform["tenants"]
	if ten.KeyColumn != "id" || len(ten.Triggers) != 2 || !slices.Equal(ten.Triggers[1].UpdateOf, []string{"state"}) ||
		ten.Triggers[1].When != "(old.state IS DISTINCT FROM new.state)" || len(ten.MirrorExempt) != 2 || ten.MirrorExempt[1].Role != "nava_onboard" ||
		ten.MirrorExempt[0].Role != "nava_app" || ten.MirrorExempt[0].Privilege != "UPDATE" {
		t.Errorf("tenants = %+v, want INSERT and UPDATE OF state WHEN changed, keyed by id, nava_app and nava_onboard UPDATE exempt", ten)
	}
	for _, name := range []string{"tenant_admin_group", "tenant_auditor_group"} {
		if me := a.Platform[name].MirrorExempt; len(me) != 1 || me[0].Role != "nava_groupsync" || me[0].Privilege != "DELETE" {
			t.Errorf("%s mirror_exempt = %+v, want nava_groupsync DELETE", name, me)
		}
	}
	// TICK-1534 (ADR-017-E2 E2-2): created and retired, never deleted.
	addr := a.Platform["portal_address"]
	if addr.KeyColumn != "tenant_id" || len(addr.MirrorExempt) != 0 || len(addr.Triggers) != 1 ||
		!slices.Equal(addr.Triggers[0].Events, []string{"INSERT", "UPDATE"}) || !slices.Equal(addr.Triggers[0].UpdateOf, []string{"retired_at"}) {
		t.Errorf("portal_address = %+v, want INSERT and UPDATE OF retired_at keyed by tenant_id", addr)
	}
	p := a.Platform["embedding_client_registry"]
	if p.SubjectType != "embedding_client_registry" || p.KeyColumn != "client_id" || !p.Attached || len(p.MirrorExempt) != 0 ||
		len(p.Triggers) != 1 || !slices.Equal(p.Triggers[0].Events, []string{"INSERT", "UPDATE", "DELETE"}) ||
		len(p.Triggers[0].UpdateOf) != 0 || p.Triggers[0].When != "" {
		t.Errorf("registry entry = %+v, want A3-11's INSERT, UPDATE, DELETE keyed by client_id", p)
	}
}
