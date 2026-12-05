//go:build identitystack && acceptance

package kittenants

// The S33 acceptance walk (TICK-1271; ADR-004-A3 A3-6, A3-11, A3-14, A3-15).
// Run it through scripts/acceptance/platform-audit.sh on a fresh compose
// stack; it skips unless NAVA_PLATFORM_AUDIT_LOG names the transcript file.
//
// It onboards "Kit P" through nava-onboard and walks the four criteria of
// story S33 (TICK-1268), printing each platform_audit_log row read as
// nava_onboard and one PASS or FAIL line per criterion:
//
//	AC1  onboarding writes exactly create, update (bind), update per group
//	     pointer, state_change: subject tenant, key = Kit P's id.
//	AC2  an onboarding replay and the auditors reconcile on the linked tenant
//	     write nothing.
//	AC3  nava_app (and nava_audit_reader) SELECT is refused with 42501, and
//	     Kit P's auditor's GET /api/v1/audit/entries and :export hold no
//	     platform entry.
//	AC4  deleting Kit P's admins group in Keycloak, then a group sync, removes
//	     the tenant_admin_group pointer and writes no platform entry.
//
// A failed criterion is reported and the walk goes on to the next one; only
// a broken setup step stops it. It needs a stack where Kit P was never
// onboarded (AC1 counts every row for the tenant, and AC4 deletes its admins
// group), so a second run on the same stack fails at the precondition.

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// platformRow is one platform_audit_log row as the kit prints it.
type platformRow struct {
	ID          string          `json:"id"`
	OccurredAt  string          `json:"occurred_at"`
	Action      string          `json:"action"`
	SubjectType string          `json:"subject_type"`
	SubjectKey  string          `json:"subject_key"`
	ActorSystem string          `json:"actor_system"`
	Source      string          `json:"source"`
	Detail      json.RawMessage `json:"detail"`
}

type walk struct {
	*fixture
	tenantID string
	failed   []string
}

func (w *walk) verdict(ac string, ok bool, why string) {
	if ok {
		w.logf("%s: PASS (%s)", ac, why)
		return
	}
	w.logf("%s: FAIL (%s)", ac, why)
	w.failed = append(w.failed, ac)
}

func (w *walk) step(format string, a ...any) { w.logf("\n== "+format, a...) }

func TestPlatformAudit(t *testing.T) {
	logPath := os.Getenv("NAVA_PLATFORM_AUDIT_LOG")
	if logPath == "" {
		t.Skip("NAVA_PLATFORM_AUDIT_LOG is not set; run scripts/acceptance/platform-audit.sh")
	}
	lf, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	defer lf.Close()
	f := newFixture(t, lf)
	s := PlatformAuditSpec()
	op := f.operatorToken()
	sub, _ := claims(t, op)["sub"].(string)
	if sub == "" {
		t.Fatal("operator token has no sub")
	}
	ten := Derive(sub, s)
	w := &walk{fixture: f, tenantID: ten.TenantID}
	if _, err := uuid.Parse(w.tenantID); err != nil {
		t.Fatalf("tenant id %q: %v", w.tenantID, err)
	}
	w.logf("Kit P: tenant %s, domain %s, key %s", ten.TenantID, s.Domain, s.Key)

	w.step("precondition: Kit P was never onboarded on this stack")
	if n := len(w.rows()); n != 0 {
		t.Fatalf("Kit P already has %d platform_audit_log rows: run on a fresh stack (scripts/acceptance/fresh-stack.sh)", n)
	}
	w.logf("platform_audit_log rows for Kit P: 0")

	// AC1 -------------------------------------------------------------------
	w.step("AC1: onboard Kit P through nava-onboard (POST /api/v1/operator/tenants)")
	code := w.onboard(op, s, ten.TenantID)
	if code != http.StatusCreated {
		t.Fatalf("first onboarding answered %d, want 201", code)
	}
	after1 := w.rows()
	w.printRows("platform_audit_log for Kit P, read as nava_onboard", after1)
	var acts []string
	ok, why := true, ""
	for _, r := range after1 {
		acts = append(acts, r.Action)
		switch {
		case r.SubjectType != "tenant" || r.SubjectKey != ten.TenantID:
			ok, why = false, fmt.Sprintf("row %s has subject %s/%s", r.ID, r.SubjectType, r.SubjectKey)
		case r.ActorSystem != "onboarding" || r.Source != "onboarding":
			ok, why = false, fmt.Sprintf("row %s has actor %s source %s, want onboarding", r.ID, r.ActorSystem, r.Source)
		case strings.Contains(string(r.Detail), "@"):
			ok, why = false, fmt.Sprintf("row %s detail holds an address", r.ID)
		}
	}
	if ok && !slices.Equal(acts, WantOnboardingActions()) {
		ok, why = false, fmt.Sprintf("actions %v, want %v", acts, WantOnboardingActions())
	}
	if ok {
		why = fmt.Sprintf("%d entries %s, all subject tenant/%s, actor and source onboarding", len(after1), strings.Join(acts, ","), ten.TenantID)
	}
	w.verdict("AC1", ok, why)

	// AC2 -------------------------------------------------------------------
	w.step("AC2: replay the onboarding (same key and body), then the auditors reconcile twice")
	code = w.onboard(op, s, ten.TenantID)
	afterReplay := len(w.rows())
	w.logf("replay answered %d; platform_audit_log rows for Kit P: %d -> %d", code, len(after1), afterReplay)
	for i := 1; i <= 2; i++ {
		out, err := f.compose("", "exec", "-T", "nava-onboard", "nava-onboard", "reconcile-auditors", ten.TenantID)
		if err != nil {
			t.Fatalf("nava-onboard reconcile-auditors: %v\n%s", err, out)
		}
		w.logf("reconcile-auditors #%d: %s", i, reconcileSummary(out))
	}
	afterReconcile := w.rows()
	w.logf("platform_audit_log rows for Kit P after the reconciles: %d", len(afterReconcile))
	w.verdict("AC2", code == http.StatusOK && afterReplay == len(after1) && len(afterReconcile) == len(after1),
		fmt.Sprintf("replay %d, rows %d -> %d -> %d", code, len(after1), afterReplay, len(afterReconcile)))

	// AC3 -------------------------------------------------------------------
	w.step("AC3: SELECT on platform_audit_log as tenant-facing roles")
	refused := true
	for _, role := range []string{"nava_app", "nava_audit_reader"} {
		out, err := w.psql("\\set VERBOSITY verbose\nSET ROLE " + role + ";\nSELECT count(*) FROM platform_audit_log;\n")
		msg := firstLine(errText(err))
		if err == nil || !strings.Contains(msg, "42501") {
			refused = false
			w.logf("as %s: NOT refused: %q %s", role, strings.TrimSpace(out), msg)
			continue
		}
		w.logf("as %s: %s", role, msg)
	}

	w.step("AC3: Kit P's auditor reads and exports the tenant audit log")
	w.ensureIdPRealm(s)
	up := w.ensureUser(s.Realm, s.AuditorUser(), s.Password(), "Auditor")
	w.pointIdP(ten.IdPHint, s.Realm)
	orgID := w.orgID(ten.OrganizationAlias)
	root := w.groupID("/t/" + ten.TenantID)
	auditors := w.groupID("/t/" + ten.TenantID + "/auditors")
	w.ensureMember(s, ten, orgID, s.AuditorUser(), up, []string{root, auditors})
	w.syncUntil("the auditor is a principal in Kit P's auditors group", func() bool {
		return w.psqlSuper(fmt.Sprintf(`SELECT count(*) FROM principals p
  JOIN group_members m ON m.tenant_id = p.tenant_id AND m.principal_id = p.id
  JOIN tenant_auditor_group a ON a.tenant_id = m.tenant_id AND a.group_id = m.group_id
 WHERE p.tenant_id = '%s' AND p.email = '%s'`, ten.TenantID, s.AuditorUser())) == "1"
	})
	tok := w.signIn(s, ten, s.AuditorUser())
	read := w.auditRead(tok)
	export := w.auditExport(tok)
	platformIDs := idsOf(w.rows())
	readOK := w.noPlatformEntry("read", read, platformIDs)
	exportOK := w.noPlatformEntry("export", export, platformIDs)
	w.verdict("AC3", refused && readOK && exportOK && len(read) > 0,
		fmt.Sprintf("tenant roles refused %v; auditor read %d entries, export %d entries, none a platform entry", refused, len(read), len(export)))

	// AC4 -------------------------------------------------------------------
	w.step("AC4: delete Kit P's admins group in Keycloak, then group sync")
	before := len(w.rows())
	pointer := func() string {
		return w.psqlSuper(fmt.Sprintf("SELECT count(*) FROM tenant_admin_group WHERE tenant_id = '%s'", ten.TenantID))
	}
	w.logf("tenant_admin_group rows for Kit P: %s; platform_audit_log rows: %d", pointer(), before)
	admins := w.groupID("/t/" + ten.TenantID + "/admins")
	w.mustAdmin(http.StatusNoContent, "nava", http.MethodDelete, "/groups/"+admins, nil)
	w.logf("deleted Keycloak group /t/%s/admins (%s)", ten.TenantID, admins)
	w.syncUntil("Kit P's admins pointer is gone", func() bool { return pointer() == "0" })
	tomb := w.psqlSuper(fmt.Sprintf("SELECT count(*) FROM groups WHERE tenant_id = '%s' AND deleted_at IS NOT NULL", ten.TenantID))
	afterDel := len(w.rows())
	w.logf("tenant_admin_group rows for Kit P: %s; tombstoned groups: %s; platform_audit_log rows: %d -> %d", pointer(), tomb, before, afterDel)
	w.verdict("AC4", pointer() == "0" && afterDel == before,
		fmt.Sprintf("pointer deleted by group sync, platform rows %d -> %d", before, afterDel))

	w.step("final platform_audit_log for Kit P, read as nava_onboard")
	w.printRows("", w.rows())
	if len(w.failed) > 0 {
		w.logf("\nplatform-audit: FAIL %v", w.failed)
		t.Fatalf("criteria failed: %v", w.failed)
	}
	w.logf("\nplatform-audit: PASS (AC1 AC2 AC3 AC4)")
}

// psql runs sql (stdin) as the superuser in the postgres container, tuples only.
func (w *walk) psql(sql string) (string, error) {
	return w.compose(sql, "exec", "-T", "postgres", "sh", "-c",
		`PGPASSWORD=$(cat /run/pg_superuser_password) exec psql -X -q -t -A -v ON_ERROR_STOP=1 -U pgadmin -d nava`)
}

// rows are Kit P's platform_audit_log rows, read as nava_onboard (the one
// role with a SELECT policy, A3-6) in a read-only transaction.
func (w *walk) rows() []platformRow {
	out, err := w.psql(fmt.Sprintf(`BEGIN READ ONLY;
SET LOCAL ROLE nava_onboard;
SELECT json_build_object('id', id, 'occurred_at', occurred_at, 'action', action, 'subject_type', subject_type,
       'subject_key', subject_key, 'actor_system', actor_system, 'source', source, 'detail', detail)
  FROM platform_audit_log WHERE subject_type = 'tenant' AND subject_key = '%s'
 ORDER BY occurred_at, txid;
ROLLBACK;
`, w.tenantID))
	if err != nil {
		w.t.Fatalf("read platform_audit_log as nava_onboard: %v", err)
	}
	var rs []platformRow
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var r platformRow
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			w.t.Fatalf("platform row %q: %v", line, err)
		}
		rs = append(rs, r)
	}
	return rs
}

func (w *walk) printRows(title string, rs []platformRow) {
	if title != "" {
		w.logf("%s:", title)
	}
	w.logf("  %-12s | %-6s | %-36s | %-10s | %-10s | detail", "action", "type", "subject_key", "actor", "source")
	for _, r := range rs {
		w.logf("  %-12s | %-6s | %-36s | %-10s | %-10s | %s", r.Action, r.SubjectType, r.SubjectKey, r.ActorSystem, r.Source, r.Detail)
	}
	w.logf("  (%d rows)", len(rs))
}

// syncUntil runs nava-groupsync --once until done holds (bounded, as
// syncUntilPrincipals: a running cycle can hold the tenant's lock).
func (w *walk) syncUntil(what string, done func() bool) {
	for round := 1; round <= 5; round++ {
		if done() {
			w.logf("groupsync: %s (after %d --once cycles)", what, round-1)
			return
		}
		if out, err := w.compose("", "run", "--rm", "--no-deps", "-T", "nava-groupsync", "--once"); err != nil {
			w.t.Fatalf("nava-groupsync --once: %v\n%s", err, out)
		}
	}
	if !done() {
		w.t.Fatalf("after 5 nava-groupsync --once cycles: not yet %s", what)
	}
	w.logf("groupsync: %s (after 5 --once cycles)", what)
}

// auditEntry is what the kit reads of an entry, from the list or the export.
type auditEntry struct {
	ID          string `json:"id"`
	SubjectType string `json:"subject_type"`
	Action      string `json:"action"`
}

func (w *walk) get(tok, pathQuery string) (int, []byte) {
	req, _ := http.NewRequestWithContext(w.t.Context(), http.MethodGet, w.core+pathQuery, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	code, b, _ := w.do(&http.Client{Timeout: 2 * time.Minute}, req)
	return code, b
}

// auditRead pages GET /api/v1/audit/entries to the end.
func (w *walk) auditRead(tok string) []auditEntry {
	var all []auditEntry
	q := url.Values{"limit": {"500"}}
	for page := 1; ; page++ {
		code, b := w.get(tok, "/api/v1/audit/entries?"+q.Encode())
		var p struct {
			Items         []auditEntry `json:"items"`
			NextPageToken *string      `json:"next_page_token"`
		}
		if code != http.StatusOK || json.Unmarshal(b, &p) != nil {
			w.t.Fatalf("GET /api/v1/audit/entries (page %d) as the auditor: %d %.300s", page, code, b)
		}
		all = append(all, p.Items...)
		if p.NextPageToken == nil || *p.NextPageToken == "" {
			w.logf("GET /api/v1/audit/entries as %s: 200, %d entries in %d page(s)", "the auditor", len(all), page)
			return all
		}
		q.Set("page_token", *p.NextPageToken)
	}
}

// auditExport reads GET /api/v1/audit/entries:export (JSONL) and returns its
// entry lines.
func (w *walk) auditExport(tok string) []auditEntry {
	code, b := w.get(tok, "/api/v1/audit/entries:export")
	if code != http.StatusOK {
		w.t.Fatalf("GET /api/v1/audit/entries:export as the auditor: %d %.300s", code, b)
	}
	var out []auditEntry
	kinds := map[string]int{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 1<<20), 16<<20)
	for sc.Scan() {
		var l struct {
			Kind     string     `json:"kind"`
			Envelope auditEntry `json:"envelope"`
		}
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			w.t.Fatalf("export line %.200q: %v", sc.Text(), err)
		}
		kinds[l.Kind]++
		if l.Kind == "entry" {
			out = append(out, l.Envelope)
		}
	}
	if err := sc.Err(); err != nil {
		w.t.Fatalf("export: %v", err)
	}
	w.logf("GET /api/v1/audit/entries:export as the auditor: 200, lines by kind %v", kinds)
	return out
}

// noPlatformEntry checks that no entry is a platform entry: no platform
// subject type, no platform row id, and every id is one of Kit P's own
// audit_log rows.
func (w *walk) noPlatformEntry(what string, es []auditEntry, platformIDs []string) bool {
	ok := true
	var ids []string
	types := map[string]int{}
	for _, e := range es {
		types[e.SubjectType+"/"+e.Action]++
		if e.SubjectType == "tenant" || e.SubjectType == "embedding_client_registry" {
			w.logf("%s: entry %s has platform subject type %s", what, e.ID, e.SubjectType)
			ok = false
		}
		if slices.Contains(platformIDs, e.ID) {
			w.logf("%s: entry %s is a platform_audit_log row", what, e.ID)
			ok = false
		}
		if _, err := uuid.Parse(e.ID); err != nil {
			w.logf("%s: entry id %q is not a uuid", what, e.ID)
			ok = false
			continue
		}
		ids = append(ids, e.ID)
	}
	own := "0"
	if len(ids) > 0 {
		// Ids parsed as uuids above: no user text reaches the SQL.
		own = w.psqlSuper(fmt.Sprintf("SELECT count(*) FROM audit_log WHERE tenant_id = '%s' AND id IN ('%s')", w.tenantID, strings.Join(ids, "','")))
	}
	if own != fmt.Sprint(len(ids)) {
		w.logf("%s: only %s of %d entries are Kit P's audit_log rows", what, own, len(ids))
		ok = false
	}
	w.logf("%s: %d entries (subject_type/action: %v); %s of them are Kit P's audit_log rows; platform ids present: %v",
		what, len(es), types, own, !ok)
	return ok
}

func idsOf(rs []platformRow) []string {
	ids := make([]string, len(rs))
	for i, r := range rs {
		ids[i] = r.ID
	}
	return ids
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// firstLine is the psql ERROR line of a compose error.
func firstLine(s string) string {
	if i := strings.Index(s, "ERROR:"); i >= 0 {
		s = s[i:]
	}
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// reconcileSummary is the job's closing log line (created/unchanged/failed).
func reconcileSummary(out string) string {
	sc := bufio.NewScanner(strings.NewReader(out))
	last := ""
	for sc.Scan() {
		if strings.Contains(sc.Text(), "auditors group reconcile done") {
			last = sc.Text()
		}
	}
	if last == "" {
		return strings.TrimSpace(out)
	}
	var m map[string]any
	if json.Unmarshal([]byte(last), &m) == nil {
		return fmt.Sprintf("created=%v unchanged=%v failed=%v", m["created"], m["unchanged"], m["failed"])
	}
	return last
}

