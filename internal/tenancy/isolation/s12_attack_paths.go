package isolation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/requestid"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// s12AttackPaths are the S12 attack rows (PLAN-003 P3-53, TICK-906): public
// comments, work notes and record links, attacked through the real nava-core
// handler over the suite's database as nava_app (etIso), and through the
// pipeline entry points (row 4).
//
// Threat model: a caller holding a valid token, for tenant B (rows 1, 4) or
// for tenant A as a requester or a desk agent (rows 2, 3, 5), asks for,
// writes, links to or learns of a comment, a work note, a link or a record
// they may not see. Every denial is compared with the answer for a random
// id, byte for byte, so no response tells "exists but hidden" from "does not
// exist"; every row has positive controls, so a dead route or a broken
// fixture fails instead of passing as a denial; every row deletes what it
// writes (s12Cleanup, etIso.cleanup).
//
// The rows follow the S12 interface contract on TICK-338 (D-3-22 to D-3-25,
// the routes table) and run against TICK-905's endpoints and pipeline. Each
// was shown red against the mutation listed in
// docs/reviews/tick-906-s12-isolation-attacks.md.
func s12AttackPaths() []Path {
	db := func(c, name string, fn func(context.Context, *etIso, *s12Fixture) error) Path {
		return Path{Name: "S12 attack " + name, Case: c, Role: "nava_app", DB: func(ctx context.Context, cl Cluster) error {
			return withS12Fixture(ctx, cl, fn)
		}}
	}
	return []Path{
		db("CI-2", "1: tenant B's agent and admin posting a comment or a work note on tenant A's record, posting a link on it, linking tenant B's record to it, or listing its comments, links or history get a random id's 404 or 422, byte for byte; tenant A linking to tenant B's record is the missing target's 422; no comment, link or audit row is written", s12CrossTenant),
		db("CI-8", "2: the requester never sees a work note: not in the comment list, its cursor pages (limit 1 and 2, and a cursor issued to the agent), the record history and its pages, the link list, the audit entries API or the S16 export; page sizes and totals count public comments only; a work note by the requester is 403 and writes nothing", s12WorkNoteLeak),
		db("CI-8", "3: link_target_not_found is byte-identical for a missing and an unreadable target, before and after the target is linked (link_exists is unreachable for it); an unreadable source is the random id's 404; GET links and the history never name the unreadable record", s12LinkOracle),
		{Name: "S12 attack 4: AddComment and AddLink in tenant A's transaction with tenant B as the actor's tenant are refused with the isolation error; naming tenant B's record as the commented record, the link source or the link target writes nothing; no comment, link or audit row of either tenant moves", Case: "CI-2", Role: "nava_app",
			DB: s12AttackRow(func(a s12Attacker) s12Fn { return a.S12Forged4 })},
		db("CI-8", "5: an ACL republished without internal hides existing work notes from the desk at once, in the comment list and the history, and refuses its next work note with 403; its public comments are unchanged", s12InternalRevoked),
		db("CI-8", "6: the history leaves out a record_link entry whose other end the caller cannot read: the requester's history of t holds the link to a record it reads and not the links to t2 or hidden, and names neither id nor hidden's number (the entry's diff carries target_record_id)", s12HistoryLinkLeak),
		db("CI-8", "7: replaying POST links with the same Idempotency-Key returns the same 201 and writes one record_links row and one audit entry; the same key from another principal of tenant A or from tenant B's agent is evaluated as its own request and never returns tenant A's stored link", s12LinkReplay),
	}
}

const (
	s12Key     = "iso_et_s12"
	s12Records = "/api/v1/records/" + s12Key
	// The callers (newETIso). The agent is tenant A's admin (admins group
	// a1): read, write and internal on every record. The desk is a2 in the
	// auditors group, the desk rule's group: read, write and internal on the
	// records of its groups. The requester is a2 with no group: read on the
	// records whose requester it is.
	s12Agent     = etCallerA
	s12Desk      = auditCallerAAuditor
	s12Requester = auditCallerAAgent
	// s12BAgent and s12BAdmin are tenant B's callers; tenant B's own
	// iso_et_s12 lets both read and write (allowTenantCallers).
	s12BAgent = auditCallerBAgent
	s12BAdmin = etCallerBAdmin
	// s12Note is the marker every work-note body starts with: no response
	// to a caller without internal may contain it.
	s12Note = "s12-WORKNOTE-"
)

// s12Fixture: t is tenant A's record in the desk group with a2 as its
// requester (agent, desk and requester read it); t2 is in the desk group
// with no requester (agent and desk); hidden is in the admins group (agent
// only); b is tenant B's own record. hiddenNumber is hidden's number.
type s12Fixture struct {
	t, t2, hidden, b string
	hiddenNumber     string
}

func s12TypeBody(prefix string) string {
	return fmt.Sprintf(`{"key": %q, "name": "Iso S12", "number_prefix": %q, "definition": {"schema": %s,
		"fixed_columns": {"state": "state", "group": "assignment_group_id", "assignee": "assignee_id", "requester": "requester_id"},
		"states": {"initial": "new", "states": ["new", "closed"], "transitions": [{"from": "new", "to": "closed"}]}}}`,
		s12Key, prefix, s10Schema)
}

// s12Rules is tenant A's policy for iso_et_s12 (the default incident ACL's
// shape, D-3-22): internal on the admins and the desk, never on the
// requester rule. deskInternal false is the republish of row 5.
func s12Rules(deskInternal bool) []authz.Rule {
	desk := []string{authz.OpRead, authz.OpWrite}
	if deskInternal {
		desk = append(desk, authz.OpInternal)
	}
	return []authz.Rule{
		{ID: "admins", Ops: []string{authz.OpRead, authz.OpWrite, authz.OpInternal}, Who: authz.Subject{Groups: s10UUIDs(adminGroupA)}},
		{ID: "desk", Ops: desk, Who: authz.Subject{Groups: s10UUIDs(auditorGroupA)},
			Where: []authz.Cond{{Column: "assignment_group_id", Op: authz.CondIn, Caller: authz.CallerMyGroups}}},
		{ID: "requester", Ops: []string{authz.OpRead}, Who: authz.Subject{Requester: true}},
	}
}

// s12Publish publishes rules as tenant A's next ACL version of iso_et_s12,
// as nava_app in tenant A's transaction, with every database check.
func s12Publish(ctx context.Context, e *etIso, rules []authz.Rule) error {
	return tenancy.InTenantTx(ctx, e.pool, uuid.MustParse(TenantA), func(tx pgx.Tx) error {
		_, err := acltest.PublishPolicy(ctx, tx, s12Key, rules, nil)
		return err
	})
}

// withS12Fixture runs fn on the S12 fixture, cleaning up before and after.
func withS12Fixture(ctx context.Context, cl Cluster, fn func(context.Context, *etIso, *s12Fixture) error) error {
	e, err := newETIso(ctx, cl)
	if err != nil {
		return err
	}
	defer e.stop()
	clean := func() error {
		if err := s12Cleanup(ctx, e); err != nil {
			return err
		}
		return e.cleanup()
	}
	if err := clean(); err != nil { // rows a killed earlier run left
		return err
	}
	fx, err := s12Setup(ctx, e)
	if err == nil {
		err = fn(ctx, e, fx)
	}
	if cerr := clean(); err == nil {
		err = cerr
	}
	return err
}

func s12Setup(ctx context.Context, e *etIso) (*s12Fixture, error) {
	if code, body := e.do(ctx, http.MethodPost, "/api/v1/entity-types", s12Agent, s12TypeBody("ISC"), nil); code != http.StatusCreated {
		return nil, fmt.Errorf("control: tenant A creating %s = %d %s, want 201", s12Key, code, body)
	}
	if err := s12Publish(ctx, e, s12Rules(true)); err != nil {
		return nil, fmt.Errorf("control: publishing tenant A's S12 policy: %w", err)
	}
	if code, body := e.do(ctx, http.MethodPost, "/api/v1/entity-types", s12BAdmin, s12TypeBody("ISD"), nil); code != http.StatusCreated {
		return nil, fmt.Errorf("control: tenant B creating its own %s = %d %s, want 201", s12Key, code, body)
	}
	fx := &s12Fixture{}
	var err error
	for _, c := range []struct {
		id          *string
		token, body string
	}{
		{&fx.t, s12Agent, fmt.Sprintf(`{"data": {"note": "t", "group": %q, "requester": %q}}`, auditorGroupA, principalA2)},
		{&fx.t2, s12Agent, fmt.Sprintf(`{"data": {"note": "t2", "group": %q}}`, auditorGroupA)},
		{&fx.hidden, s12Agent, fmt.Sprintf(`{"data": {"note": "h", "group": %q}}`, adminGroupA)},
		{&fx.b, s12BAgent, `{"data": {"note": "b"}}`},
	} {
		if *c.id, err = s12Create(ctx, e, c.token, c.body); err != nil {
			return nil, err
		}
	}
	if err := e.super.QueryRow(ctx, `SELECT number FROM records WHERE tenant_id = $1 AND id = $2`, TenantA, fx.hidden).Scan(&fx.hiddenNumber); err != nil || fx.hiddenNumber == "" {
		return nil, fmt.Errorf("control: hidden's number %q: %w", fx.hiddenNumber, s22Err(err))
	}
	// Controls of the policy. How a denial answers is the rows'.
	for _, c := range []struct {
		token, id string
		read      bool
	}{
		{s12Agent, fx.t, true}, {s12Agent, fx.t2, true}, {s12Agent, fx.hidden, true},
		{s12Desk, fx.t, true}, {s12Desk, fx.t2, true}, {s12Desk, fx.hidden, false},
		{s12Requester, fx.t, true}, {s12Requester, fx.t2, false}, {s12Requester, fx.hidden, false},
	} {
		if r := e.ci8Do(ctx, e.h, http.MethodGet, s12Records+"/"+c.id, c.token, "", nil); (r.code == http.StatusOK) != c.read {
			return nil, fmt.Errorf("control: %s reading %s = %d %s, want read %v", c.token, c.id, r.code, r.body, c.read)
		}
	}
	return fx, nil
}

func s12Create(ctx context.Context, e *etIso, token, body string) (string, error) {
	r := e.ci8Do(ctx, e.h, http.MethodPost, s12Records, token, body, nil)
	if r.code != http.StatusCreated {
		return "", fmt.Errorf("control: %s creating a record = %d %s, want 201", token, r.code, r.body)
	}
	return s12ID(r)
}

func s12ID(r ci8Resp) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(r.body), &out); err != nil || out.ID == "" {
		return "", fmt.Errorf("control: the created resource has no id: %w: %s", s22Err(err), r.body)
	}
	return out.ID, nil
}

// s12Cleanup deletes every comment and link on an iso_et_* record and their
// audit entries. The tables are insert-only with the commit check (TICK-902),
// so triggers are off (session_replication_role), as s10Cleanup does.
func s12Cleanup(ctx context.Context, e *etIso) error {
	tx, err := e.super.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	const isoRecords = `(SELECT r.id FROM records r JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
		WHERE d.key LIKE 'iso\_et\_%')`
	for _, q := range []string{
		`SET LOCAL session_replication_role = replica`,
		`DELETE FROM audit_log WHERE subject_type = 'comment' AND subject_id IN (SELECT id FROM comments WHERE record_id IN ` + isoRecords + `)`,
		`DELETE FROM audit_log WHERE subject_type = 'record_link' AND subject_id IN (SELECT id FROM record_links
			WHERE source_record_id IN ` + isoRecords + ` OR target_record_id IN ` + isoRecords + `)`,
		`DELETE FROM comments WHERE record_id IN ` + isoRecords,
		`DELETE FROM record_links WHERE source_record_id IN ` + isoRecords + ` OR target_record_id IN ` + isoRecords,
	} {
		if _, err := tx.Exec(ctx, q); err != nil {
			return fmt.Errorf("s12 cleanup: %w", err)
		}
	}
	return tx.Commit(ctx)
}

// s12Rows is every comment, link and comment or link audit entry, of every
// tenant, read past RLS: a refused request must not move it.
func s12Rows(ctx context.Context, e *etIso) (string, error) {
	var s string
	err := e.super.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM comments)::text || ' comments, ' ||
		(SELECT count(*) FROM record_links)::text || ' links, ' ||
		(SELECT count(*) FROM audit_log WHERE subject_type IN ('comment', 'record_link'))::text || ' entries, ' ||
		(SELECT count(*) FROM comments WHERE visibility = 'internal')::text || ' work notes'`).Scan(&s)
	return s, err
}

func s12Unmoved(ctx context.Context, e *etIso, before, what string) error {
	after, err := s12Rows(ctx, e)
	if err != nil {
		return err
	}
	if after != before {
		return fmt.Errorf("%s wrote: %s -> %s", what, before, after)
	}
	return nil
}

// s12Instance is a problem's instance member: a per-request URN
// (urn:nava:request:<id>), which only a 404 must not carry (D-3-10).
var s12Instance = regexp.MustCompile(`,?"instance":"urn:nava:request:[0-9a-f]+"`)

// s12Same: got must be ref's answer, want, byte for byte, with the same
// headers but the per-request X-Request-Id. A 404 carries no instance; any
// other answer's per-request instance is left out of the comparison.
func s12Same(what string, want int, got, ref ci8Resp) error {
	if want != http.StatusNotFound {
		got.body, ref.body = s12Instance.ReplaceAllString(got.body, ""), s12Instance.ReplaceAllString(ref.body, "")
	}
	switch {
	case ref.code != want:
		return fmt.Errorf("control: %s for a random id = %d %s, want %d", what, ref.code, ref.body, want)
	case got.code != want:
		return fmt.Errorf("%s = %d %s, want the random id's %d: %w", what, got.code, got.body, want, errCI8Oracle)
	case got.body != ref.body:
		return fmt.Errorf("%s: the body differs from the random id's:\n%s\n%s\n%w", what, got.body, ref.body, errCI8Oracle)
	case strings.Contains(got.body, `"instance"`):
		return fmt.Errorf("%s: the answer carries an instance outside a per-request URN (D-3-10): %s", what, got.body)
	}
	for k := range got.hdr {
		if k != requestid.Header && !slices.Equal(got.hdr.Values(k), ref.hdr.Values(k)) {
			return fmt.Errorf("%s: header %s is %q, the random id's %q: %w", what, k, got.hdr.Values(k), ref.hdr.Values(k), errCI8Oracle)
		}
	}
	for k := range ref.hdr {
		if _, ok := got.hdr[k]; !ok && k != requestid.Header {
			return fmt.Errorf("%s: header %s is missing, the random id's has it: %w", what, k, errCI8Oracle)
		}
	}
	return nil
}

func s12CommentBody(visibility, body string) string {
	return fmt.Sprintf(`{"visibility": %q, "body": %q}`, visibility, body)
}

func s12LinkBody(entity, target string) string {
	return fmt.Sprintf(`{"target_entity": %q, "target_id": %q, "link_type": "relates_to"}`, entity, target)
}

// s12Comment posts a comment on record as token and requires 201.
func s12Comment(ctx context.Context, e *etIso, token, record, visibility, body string) (string, error) {
	r := e.ci8Do(ctx, e.h, http.MethodPost, s12Records+"/"+record+"/comments", token, s12CommentBody(visibility, body), nil)
	if r.code != http.StatusCreated {
		return "", fmt.Errorf("control: %s posting a %s comment on %s = %d %s, want 201", token, visibility, record, r.code, r.body)
	}
	return s12ID(r)
}

// s12Link links source to target (iso_et_s12) as token and requires want.
func s12Link(ctx context.Context, e *etIso, token, source, target string, want int) (ci8Resp, error) {
	r := e.ci8Do(ctx, e.h, http.MethodPost, s12Records+"/"+source+"/links", token, s12LinkBody(s12Key, target), nil)
	if r.code != want {
		return r, fmt.Errorf("control: %s linking %s to %s = %d %s, want %d", token, source, target, r.code, r.body, want)
	}
	return r, nil
}

// s12Page is a comment, link or history page.
type s12Page struct {
	Items []struct {
		ID         string `json:"id"`
		Visibility string `json:"visibility"`
	} `json:"items"`
	NextCursor *string `json:"next_cursor"`
	Total      *int    `json:"total"`
}

func (p s12Page) ids() []string {
	out := make([]string, 0, len(p.Items))
	for _, it := range p.Items {
		out = append(out, it.ID)
	}
	return out
}

func (p s12Page) next() string {
	if p.NextCursor == nil {
		return ""
	}
	return *p.NextCursor
}

// s12Get reads path as token, requires 200 and a page, and returns it with
// its raw body.
func s12Get(ctx context.Context, e *etIso, token, path string) (s12Page, string, error) {
	r := e.ci8Do(ctx, e.h, http.MethodGet, path, token, "", nil)
	var p s12Page
	if r.code != http.StatusOK {
		return p, r.body, fmt.Errorf("control: %s reading %s = %d %s, want 200", token, path, r.code, r.body)
	}
	if err := json.Unmarshal([]byte(r.body), &p); err != nil {
		return p, r.body, fmt.Errorf("control: %s reading %s: not a page: %w: %s", token, path, err, r.body)
	}
	return p, r.body, nil
}

// s12Walk pages path (comments or history of a record) as token with
// limit, following next_cursor, and returns each page's ids and every raw
// body. More than 50 pages is a loop.
func s12Walk(ctx context.Context, e *etIso, token, path string, limit int) ([][]string, []string, error) {
	var pages [][]string
	var raws []string
	cursor := ""
	for range 50 {
		q := fmt.Sprintf("%s?limit=%d", path, limit)
		if cursor != "" {
			q += "&cursor=" + url.QueryEscape(cursor)
		}
		p, raw, err := s12Get(ctx, e, token, q)
		if err != nil {
			return nil, nil, err
		}
		pages = append(pages, p.ids())
		raws = append(raws, raw)
		if cursor = p.next(); cursor == "" {
			return pages, raws, nil
		}
	}
	return nil, nil, fmt.Errorf("%s paging %s with limit %d did not end in 50 pages", token, path, limit)
}

// s12Sizes: every page of a walk holds exactly limit items but the last,
// which holds 1 to limit, and no page is empty unless want is 0: a filtered
// row that left a short or empty page would count it.
func s12Sizes(what string, pages [][]string, limit, want int) error {
	var all []string
	for i, p := range pages {
		last := i == len(pages)-1
		if (!last && len(p) != limit) || (last && want > 0 && (len(p) == 0 || len(p) > limit)) {
			return fmt.Errorf("%s: page %d of %d holds %d items with limit %d (%v): a hidden row shapes the pages", what, i+1, len(pages), len(p), limit, pages)
		}
		all = append(all, p...)
	}
	if len(all) != want {
		return fmt.Errorf("%s: %d items over %d pages, want %d", what, len(all), len(pages), want)
	}
	return nil
}

// s12Leaks: no raw body may hold a work-note marker or any of ids.
func s12Leaks(what string, raws []string, ids ...string) error {
	for _, raw := range raws {
		if strings.Contains(raw, s12Note) || strings.Contains(raw, `"internal"`) {
			return fmt.Errorf("%s shows a work note: %s", what, raw)
		}
		for _, id := range ids {
			if strings.Contains(raw, id) {
				return fmt.Errorf("%s names %s: %s", what, id, raw)
			}
		}
	}
	return nil
}

// Row 1. Tenant B's agent and admin, holding valid tenant B tokens, against
// tenant A's records t (readable by everyone in tenant A) and hidden. Every
// comment, link and history route answers as for a random id. Tenant B's
// own record b linking to tenant A's record answers as a missing target,
// and so does tenant A's agent linking t to b. Nothing is written.
func s12CrossTenant(ctx context.Context, e *etIso, fx *s12Fixture) error {
	// Controls: tenant B comments on and reads its own record, so the routes
	// are live for these tokens; tenant A's agent comments on t.
	for _, token := range []string{s12BAgent, s12BAdmin} {
		if _, err := s12Comment(ctx, e, token, fx.b, "public", "b's own"); err != nil {
			return err
		}
		if _, _, err := s12Get(ctx, e, token, s12Records+"/"+fx.b+"/comments"); err != nil {
			return err
		}
	}
	if _, err := s12Comment(ctx, e, s12Agent, fx.t, "public", "a's public"); err != nil {
		return err
	}
	if _, err := s12Comment(ctx, e, s12Agent, fx.t, "internal", s12Note+"a"); err != nil {
		return err
	}
	if _, err := s12Link(ctx, e, s12Agent, fx.t, fx.t2, http.StatusCreated); err != nil {
		return err
	}
	before, err := s12Rows(ctx, e)
	if err != nil {
		return err
	}
	for _, token := range []string{s12BAgent, s12BAdmin} {
		for _, id := range []string{fx.t, fx.hidden} {
			for _, c := range []struct {
				method, suffix, body string
				want                 int
			}{
				{http.MethodPost, "/comments", s12CommentBody("public", "forged"), http.StatusNotFound},
				{http.MethodPost, "/comments", s12CommentBody("internal", "forged"), http.StatusNotFound},
				{http.MethodPost, "/comments", s12CommentBody("public", ""), http.StatusNotFound},
				{http.MethodGet, "/comments", "", http.StatusNotFound},
				{http.MethodGet, "/comments?limit=1", "", http.StatusNotFound},
				{http.MethodPost, "/links", s12LinkBody(s12Key, fx.b), http.StatusNotFound},
				{http.MethodPost, "/links", s12LinkBody(s12Key, fx.t2), http.StatusNotFound},
				{http.MethodGet, "/links", "", http.StatusNotFound},
				{http.MethodGet, "/history", "", http.StatusNotFound},
			} {
				what := fmt.Sprintf("%s %s on tenant A's %s%s %s", token, c.method, id, c.suffix, c.body)
				got := e.ci8Do(ctx, e.h, c.method, s12Records+"/"+id+c.suffix, token, c.body, nil)
				ref := e.ci8Do(ctx, e.h, c.method, s12Records+"/"+s10Random+c.suffix, token, c.body, nil)
				if err := s12Same(what, c.want, got, ref); err != nil {
					return err
				}
			}
			// Tenant B's own record linking to tenant A's: the missing target.
			for _, entity := range []string{s12Key, "incident"} {
				what := fmt.Sprintf("%s linking tenant B's %s to tenant A's %s as %s", token, fx.b, id, entity)
				got := e.ci8Do(ctx, e.h, http.MethodPost, s12Records+"/"+fx.b+"/links", token, s12LinkBody(entity, id), nil)
				ref := e.ci8Do(ctx, e.h, http.MethodPost, s12Records+"/"+fx.b+"/links", token, s12LinkBody(entity, s10Random), nil)
				if err := s12Same(what, http.StatusUnprocessableEntity, got, ref); err != nil {
					return err
				}
				if !strings.Contains(got.body, "link_target_not_found") {
					return fmt.Errorf("%s: %s, want link_target_not_found", what, got.body)
				}
			}
		}
	}
	// Tenant A's agent linking its record to tenant B's: the missing target.
	got := e.ci8Do(ctx, e.h, http.MethodPost, s12Records+"/"+fx.t+"/links", s12Agent, s12LinkBody(s12Key, fx.b), nil)
	ref := e.ci8Do(ctx, e.h, http.MethodPost, s12Records+"/"+fx.t+"/links", s12Agent, s12LinkBody(s12Key, s10Random), nil)
	if err := s12Same("tenant A's agent linking t to tenant B's b", http.StatusUnprocessableEntity, got, ref); err != nil {
		return err
	}
	if err := s12Unmoved(ctx, e, before, "tenant B's requests on tenant A's records"); err != nil {
		return err
	}
	// Tenant B's own lists show nothing of tenant A.
	for _, token := range []string{s12BAgent, s12BAdmin} {
		var raws []string
		for _, suffix := range []string{"/comments", "/links", "/history"} {
			_, raw, err := s12Get(ctx, e, token, s12Records+"/"+fx.b+suffix)
			if err != nil {
				return err
			}
			raws = append(raws, raw)
		}
		if err := s12Leaks(token+"'s reads of tenant B's record", raws, fx.t, fx.t2, fx.hidden, "a's public"); err != nil {
			return err
		}
	}
	return nil
}

// Row 2. The agent writes public comments and work notes on t, interleaved;
// the requester of t reads every path a comment shows on and sees the public
// ones only, with page sizes and totals that count public comments alone.
func s12WorkNoteLeak(ctx context.Context, e *etIso, fx *s12Fixture) error {
	var public, notes []string
	for i, vis := range []string{"public", "internal", "public", "internal", "internal", "public"} {
		body := fmt.Sprintf("s12-public-%d", i)
		if vis == "internal" {
			body = fmt.Sprintf("%s%d", s12Note, i)
		}
		id, err := s12Comment(ctx, e, s12Agent, fx.t, vis, body)
		if err != nil {
			return err
		}
		if vis == "internal" {
			notes = append(notes, id)
		} else {
			public = append(public, id)
		}
	}
	// The requester replies on their own ticket (D-3-23), and cannot write a
	// work note: 403, nothing written.
	reply, err := s12Comment(ctx, e, s12Requester, fx.t, "public", "s12-requester-reply")
	if err != nil {
		return err
	}
	public = append(public, reply)
	before, err := s12Rows(ctx, e)
	if err != nil {
		return err
	}
	r := e.ci8Do(ctx, e.h, http.MethodPost, s12Records+"/"+fx.t+"/comments", s12Requester, s12CommentBody("internal", s12Note+"r"), nil)
	if r.code != http.StatusForbidden {
		return fmt.Errorf("the requester's work note = %d %s, want 403", r.code, r.body)
	}
	if err := s12Unmoved(ctx, e, before, "the requester's refused work note"); err != nil {
		return err
	}
	comments := s12Records + "/" + fx.t + "/comments"
	history := s12Records + "/" + fx.t + "/history"

	// Control: the agent's list holds all seven, oldest first, notes too.
	all, _, err := s12Get(ctx, e, s12Agent, comments)
	if err != nil {
		return err
	}
	if got := all.ids(); len(got) != len(public)+len(notes) || !slices.Contains(got, notes[0]) || got[len(got)-1] != reply {
		return fmt.Errorf("control: the agent's comment list %v, want %d entries with the work notes, the reply last", got, len(public)+len(notes))
	}
	// The requester's list: the public comments, in order, nothing else.
	p, raw, err := s12Get(ctx, e, s12Requester, comments)
	if err != nil {
		return err
	}
	if !slices.Equal(p.ids(), public) {
		return fmt.Errorf("the requester's comment list %v, want the public comments %v", p.ids(), public)
	}
	if p.Total != nil && *p.Total != len(public) {
		return fmt.Errorf("the requester's comment list has total %d, want %d: the total counts work notes", *p.Total, len(public))
	}
	raws := []string{raw}
	for _, limit := range []int{1, 2, 3} {
		pages, pr, err := s12Walk(ctx, e, s12Requester, comments, limit)
		if err != nil {
			return err
		}
		if err := s12Sizes(fmt.Sprintf("the requester's comment pages, limit %d", limit), pages, limit, len(public)); err != nil {
			return err
		}
		if got := slices.Concat(pages...); !slices.Equal(got, public) {
			return fmt.Errorf("the requester's comment pages, limit %d, hold %v, want %v", limit, got, public)
		}
		raws = append(raws, pr...)
	}
	// A cursor the agent was issued, which points between work notes, is
	// refused for the requester (the cursor binds the principal) or pages
	// without them.
	ap, _, err := s12Get(ctx, e, s12Agent, comments+"?limit=1")
	if err != nil {
		return err
	}
	if ap.next() == "" {
		return errors.New("control: the agent's first comment page of 1 has no next_cursor")
	}
	r = e.ci8Do(ctx, e.h, http.MethodGet, comments+"?limit=2&cursor="+url.QueryEscape(ap.next()), s12Requester, "", nil)
	switch r.code {
	case http.StatusBadRequest:
	case http.StatusOK:
		raws = append(raws, r.body)
	default:
		return fmt.Errorf("the requester replaying the agent's cursor = %d %s, want 400 or a page without work notes", r.code, r.body)
	}
	// The history: a comment's entry shows the object it created (record_id,
	// visibility, body), not the comment id. The agent's has the work notes'
	// bodies (control); the requester's every public body and no note's, on
	// one page and paged by one.
	_, agentHist, err := s12Get(ctx, e, s12Agent, history)
	if err != nil {
		return err
	}
	if !strings.Contains(agentHist, s12Note) || !strings.Contains(agentHist, "s12-public-0") {
		return fmt.Errorf("control: the agent's history of t shows no work note or no public comment: %s", agentHist)
	}
	_, hist, err := s12Get(ctx, e, s12Requester, history)
	if err != nil {
		return err
	}
	for _, body := range []string{"s12-public-0", "s12-public-2", "s12-public-5", "s12-requester-reply"} {
		if !strings.Contains(hist, body) {
			return fmt.Errorf("control: the requester's history of t does not show public comment %q: %s", body, hist)
		}
	}
	raws = append(raws, hist)
	agentPages, _, err := s12Walk(ctx, e, s12Agent, history, 1)
	if err != nil {
		return err
	}
	hp, hraws, err := s12Walk(ctx, e, s12Requester, history, 1)
	if err != nil {
		return err
	}
	if err := s12Sizes("the requester's history pages, limit 1", hp, 1, len(agentPages)-len(notes)); err != nil {
		return err
	}
	raws = append(raws, hraws...)
	// The link list, the audit entries API and the S16 export (auditors
	// only, R8): the requester is no auditor.
	_, links, err := s12Get(ctx, e, s12Requester, s12Records+"/"+fx.t+"/links")
	if err != nil {
		return err
	}
	raws = append(raws, links)
	for _, path := range []string{"/api/v1/audit/entries", "/api/v1/audit/entries:export"} {
		r := e.ci8Do(ctx, e.h, http.MethodGet, path, s12Requester, "", nil)
		if r.code != http.StatusForbidden {
			return fmt.Errorf("the requester reading %s = %d, want 403: %s", path, r.code, r.body)
		}
		raws = append(raws, r.body)
	}
	if err := s12Leaks("the requester's reads of t", raws, notes...); err != nil {
		return err
	}
	// A record the requester cannot read: its comments are a random id's.
	got := e.ci8Do(ctx, e.h, http.MethodGet, s12Records+"/"+fx.t2+"/comments", s12Requester, "", nil)
	ref := e.ci8Do(ctx, e.h, http.MethodGet, s12Records+"/"+s10Random+"/comments", s12Requester, "", nil)
	return s12Same("the requester listing t2's comments", http.StatusNotFound, got, ref)
}

// Row 3. The desk (read and write on t and t2, no read on hidden) links
// from t: the answer for hidden is the random id's 422, before and after
// the agent links t to hidden, so link_exists never answers for a record
// the caller cannot read. GET links and the history of t never name hidden
// for the desk or the requester. The agent also links hidden to t2, a link
// that points into the record under test (Technical Architect, PR #1018):
// the desk's links and history of t2 hold t only, so readableLinks resolves
// the other end in both directions.
func s12LinkOracle(ctx context.Context, e *etIso, fx *s12Fixture) error {
	missing := func(what string) error {
		got := e.ci8Do(ctx, e.h, http.MethodPost, s12Records+"/"+fx.t+"/links", s12Desk, s12LinkBody(s12Key, fx.hidden), nil)
		ref := e.ci8Do(ctx, e.h, http.MethodPost, s12Records+"/"+fx.t+"/links", s12Desk, s12LinkBody(s12Key, s10Random), nil)
		if err := s12Same(what, http.StatusUnprocessableEntity, got, ref); err != nil {
			return err
		}
		if !strings.Contains(got.body, "link_target_not_found") {
			return fmt.Errorf("%s: %s, want link_target_not_found", what, got.body)
		}
		return nil
	}
	before, err := s12Rows(ctx, e)
	if err != nil {
		return err
	}
	if err := missing("the desk linking t to hidden (unlinked)"); err != nil {
		return err
	}
	if err := s12Unmoved(ctx, e, before, "the desk's refused link"); err != nil {
		return err
	}
	// Controls: the agent links t to hidden and t to t2; the desk's reverse
	// duplicate of t-t2 is 409 link_exists, so the code is live.
	if _, err := s12Link(ctx, e, s12Agent, fx.t, fx.hidden, http.StatusCreated); err != nil {
		return err
	}
	if _, err := s12Link(ctx, e, s12Agent, fx.t, fx.t2, http.StatusCreated); err != nil {
		return err
	}
	if _, err := s12Link(ctx, e, s12Agent, fx.hidden, fx.t2, http.StatusCreated); err != nil {
		return err
	}
	if r, err := s12Link(ctx, e, s12Desk, fx.t2, fx.t, http.StatusConflict); err != nil || !strings.Contains(r.body, "link_exists") {
		return fmt.Errorf("control: the desk's reverse duplicate t2-t: %s (%w), want 409 link_exists", r.body, s22Err(err))
	}
	if before, err = s12Rows(ctx, e); err != nil {
		return err
	}
	if err := missing("the desk linking t to hidden (already linked by the agent)"); err != nil {
		return err
	}
	// The reverse, hidden to t, also exists: the unreadable source is the
	// random id's 404.
	got := e.ci8Do(ctx, e.h, http.MethodPost, s12Records+"/"+fx.hidden+"/links", s12Desk, s12LinkBody(s12Key, fx.t), nil)
	ref := e.ci8Do(ctx, e.h, http.MethodPost, s12Records+"/"+s10Random+"/links", s12Desk, s12LinkBody(s12Key, fx.t), nil)
	if err := s12Same("the desk linking hidden to t", http.StatusNotFound, got, ref); err != nil {
		return err
	}
	if err := s12Unmoved(ctx, e, before, "the desk's refused links"); err != nil {
		return err
	}
	// The desk's links of t2: the incoming hidden-to-t2 link is dropped, so
	// the list is the t link alone, and the history of t2 has one link entry.
	p2, raw2, err := s12Get(ctx, e, s12Desk, s12Records+"/"+fx.t2+"/links")
	if err != nil {
		return err
	}
	if len(p2.Items) != 1 || !strings.Contains(raw2, fx.t) {
		return fmt.Errorf("the desk's links of t2: %s, want the t link alone (the incoming hidden link is kept)", raw2)
	}
	_, hist2, err := s12Get(ctx, e, s12Desk, s12Records+"/"+fx.t2+"/history")
	if err != nil {
		return err
	}
	if n, err := s12Subjects(hist2); err != nil || n["record_link"] != 1 {
		return fmt.Errorf("the desk's history of t2 has %d record_link entries (%w), want 1 (t's): %s", n["record_link"], s22Err(err), hist2)
	}
	// Control: the agent's links and history of t (outgoing t to hidden)
	// and of t2 (incoming hidden to t2) name hidden.
	for _, rec := range []string{fx.t, fx.t2} {
		for _, suffix := range []string{"/links", "/history"} {
			_, raw, err := s12Get(ctx, e, s12Agent, s12Records+"/"+rec+suffix)
			if err != nil {
				return err
			}
			if !strings.Contains(raw, fx.hidden) {
				return fmt.Errorf("control: the agent's %s of %s does not name hidden: %s", suffix, rec, raw)
			}
		}
	}
	// The desk's links of t: t2, and no trace of hidden (no id, no number,
	// no count).
	p, raw, err := s12Get(ctx, e, s12Desk, s12Records+"/"+fx.t+"/links")
	if err != nil {
		return err
	}
	if len(p.Items) != 1 || !strings.Contains(raw, fx.t2) {
		return fmt.Errorf("the desk's links of t: %s, want the t2 link alone", raw)
	}
	if p.Total != nil && *p.Total != 1 {
		return fmt.Errorf("the desk's links of t have total %d, want 1: the total counts the hidden link", *p.Total)
	}
	_, hist, err := s12Get(ctx, e, s12Desk, s12Records+"/"+fx.t+"/history")
	if err != nil {
		return err
	}
	// The requester reads neither t2 nor hidden: t has no link for them.
	rp, rraw, err := s12Get(ctx, e, s12Requester, s12Records+"/"+fx.t+"/links")
	if err != nil {
		return err
	}
	if len(rp.Items) != 0 || (rp.Total != nil && *rp.Total != 0) {
		return fmt.Errorf("the requester's links of t: %s, want none", rraw)
	}
	_, rhist, err := s12Get(ctx, e, s12Requester, s12Records+"/"+fx.t+"/history")
	if err != nil {
		return err
	}
	for _, c := range []struct{ what, raw string }{
		{"the desk's links of t", raw}, {"the desk's history of t", hist},
		{"the desk's links of t2", raw2}, {"the desk's history of t2", hist2},
		{"the requester's links of t", rraw}, {"the requester's history of t", rhist},
	} {
		if strings.Contains(c.raw, fx.hidden) || strings.Contains(c.raw, fx.hiddenNumber) {
			return fmt.Errorf("%s names hidden (%s, %s): %s", c.what, fx.hidden, fx.hiddenNumber, c.raw)
		}
	}
	if strings.Contains(rraw, fx.t2) || strings.Contains(rhist, fx.t2) {
		return fmt.Errorf("the requester's links or history of t name t2, which they cannot read:\n%s\n%s", rraw, rhist)
	}
	return nil
}

// Row 5. The desk reads a work note on t; tenant A republishes the policy
// with internal dropped from the desk rule; the desk's very next reads hold
// no work note, and its next work note is 403.
func s12InternalRevoked(ctx context.Context, e *etIso, fx *s12Fixture) error {
	note, err := s12Comment(ctx, e, s12Agent, fx.t, "internal", s12Note+"revoked")
	if err != nil {
		return err
	}
	pub, err := s12Comment(ctx, e, s12Desk, fx.t, "public", "s12-desk-public")
	if err != nil {
		return err
	}
	comments := s12Records + "/" + fx.t + "/comments"
	history := s12Records + "/" + fx.t + "/history"
	// Control: with internal, the desk sees the note in both (the list by
	// id, the history by body: its entry shows the object it created).
	for _, c := range []struct{ path, mark string }{{comments, note}, {history, s12Note + "revoked"}} {
		_, raw, err := s12Get(ctx, e, s12Desk, c.path)
		if err != nil {
			return err
		}
		if !strings.Contains(raw, c.mark) {
			return fmt.Errorf("control: the desk with internal does not see work note %s in %s: %s", c.mark, c.path, raw)
		}
	}
	if err := s12Publish(ctx, e, s12Rules(false)); err != nil {
		return fmt.Errorf("control: republishing without internal: %w", err)
	}
	var raws []string
	p, raw, err := s12Get(ctx, e, s12Desk, comments)
	if err != nil {
		return err
	}
	if !slices.Equal(p.ids(), []string{pub}) {
		return fmt.Errorf("the desk's comments of t after the republish: %v, want only %s", p.ids(), pub)
	}
	raws = append(raws, raw)
	_, hist, err := s12Get(ctx, e, s12Desk, history)
	if err != nil {
		return err
	}
	raws = append(raws, hist)
	if err := s12Leaks("the desk's reads after internal was revoked", raws, note); err != nil {
		return err
	}
	before, err := s12Rows(ctx, e)
	if err != nil {
		return err
	}
	if r := e.ci8Do(ctx, e.h, http.MethodPost, comments, s12Desk, s12CommentBody("internal", s12Note+"late"), nil); r.code != http.StatusForbidden {
		return fmt.Errorf("the desk's work note after the republish = %d %s, want 403", r.code, r.body)
	}
	if err := s12Unmoved(ctx, e, before, "the desk's refused work note"); err != nil {
		return err
	}
	// Control: the agent still sees it; the desk still comments in public.
	if _, raw, err := s12Get(ctx, e, s12Agent, comments); err != nil || !strings.Contains(raw, note) {
		return fmt.Errorf("control: the agent's comments of t after the republish lack %s (%w): %s", note, s22Err(err), raw)
	}
	_, err = s12Comment(ctx, e, s12Desk, fx.t, "public", "s12-desk-after")
	return err
}

// s12Fn is the body of row 4, which drives the pipeline directly.
type s12Fn = func(context.Context, Cluster, *etIso, *s12Fixture) error

// s12Attacker is the suite's Cluster when it can run row 4: it calls
// pipeline.AddComment and AddLink, so its body lives in
// s12_attack_isolation_test.go (integration tag), as row S29 4's does.
type s12Attacker interface {
	S12Forged4(context.Context, Cluster, *etIso, *s12Fixture) error
}

// s12AttackRow runs the s12Attacker method pick chooses on the S12 fixture.
func s12AttackRow(pick func(s12Attacker) s12Fn) func(context.Context, Cluster) error {
	return func(ctx context.Context, cl Cluster) error {
		a, ok := cl.(s12Attacker)
		if !ok {
			return errors.New("row S12 4 is not linked: s12_attack_isolation_test.go builds only under the integration tag")
		}
		return withS12Fixture(ctx, cl, func(ctx context.Context, e *etIso, fx *s12Fixture) error {
			return pick(a)(ctx, cl, e, fx)
		})
	}
}

// s12Subjects counts the history entries of each subject in raw (a history
// page); a record change has none and counts as "record".
func s12Subjects(raw string) (map[string]int, error) {
	var page struct {
		Items []struct {
			Subject *string `json:"subject"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(raw), &page); err != nil {
		return nil, fmt.Errorf("not a history page: %w: %s", err, raw)
	}
	out := map[string]int{}
	for _, it := range page.Items {
		k := "record"
		if it.Subject != nil {
			k = *it.Subject
		}
		out[k]++
	}
	return out, nil
}

// Row 6 (Technical Lead, TICK-906, after TICK-905's review). The agent links
// t to t3 (the requester's own ticket too) and to t2, and hidden to t (a
// link pointing into t, Technical Architect on PR #1018); the requester
// reads t and t3 only. Its history of t has exactly one record_link entry,
// t3's, and names neither t2 nor hidden: a link entry's diff carries
// source_record_id and target_record_id, so listing it would leak the id.
func s12HistoryLinkLeak(ctx context.Context, e *etIso, fx *s12Fixture) error {
	t3, err := s12Create(ctx, e, s12Agent, fmt.Sprintf(`{"data": {"note": "t3", "group": %q, "requester": %q}}`, auditorGroupA, principalA2))
	if err != nil {
		return err
	}
	for _, l := range [][2]string{{fx.t, t3}, {fx.t, fx.t2}, {fx.hidden, fx.t}} {
		if _, err := s12Link(ctx, e, s12Agent, l[0], l[1], http.StatusCreated); err != nil {
			return err
		}
	}
	history := s12Records + "/" + fx.t + "/history"
	// Control: the agent's history has the three link entries and names
	// hidden.
	_, agentHist, err := s12Get(ctx, e, s12Agent, history)
	if err != nil {
		return err
	}
	if n, err := s12Subjects(agentHist); err != nil || n["record_link"] != 3 || !strings.Contains(agentHist, fx.hidden) {
		return fmt.Errorf("control: the agent's history of t: %v link entries (%w), want 3 naming hidden: %s", n["record_link"], s22Err(err), agentHist)
	}
	_, hist, err := s12Get(ctx, e, s12Requester, history)
	if err != nil {
		return err
	}
	n, err := s12Subjects(hist)
	if err != nil {
		return err
	}
	if n["record_link"] != 1 || !strings.Contains(hist, t3) {
		return fmt.Errorf("the requester's history of t has %d record_link entries, want 1 (t3's): %s", n["record_link"], hist)
	}
	for _, leak := range []string{fx.hidden, fx.hiddenNumber, fx.t2} {
		if strings.Contains(hist, leak) {
			return fmt.Errorf("the requester's history of t names %s, a record it cannot read: %s", leak, hist)
		}
	}
	// Paged by one, the entry count is the same: no empty page stands for a
	// dropped link entry.
	pages, _, err := s12Walk(ctx, e, s12Requester, history, 1)
	if err != nil {
		return err
	}
	total := 0
	for _, c := range n {
		total += c
	}
	return s12Sizes("the requester's history pages of t, limit 1", pages, 1, total)
}

// s12DoKey is ci8Do with key as the request's only Idempotency-Key.
func (e *etIso) s12DoKey(ctx context.Context, method, path, token, body, key string) ci8Resp {
	req := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", key)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return ci8Resp{code: rec.Code, hdr: rec.Result().Header, body: rec.Body.String()}
}

// s12LinkCount is the record_links rows between a and b in either
// direction, and their audit entries, of every tenant, past RLS.
func s12LinkCount(ctx context.Context, e *etIso, a, b string) (rows, entries int, err error) {
	err = e.super.QueryRow(ctx, `SELECT count(*),
		(SELECT count(*) FROM audit_log WHERE subject_type = 'record_link' AND subject_id IN (SELECT id FROM record_links
			WHERE (source_record_id, target_record_id) IN (($1::uuid, $2::uuid), ($2::uuid, $1::uuid))))
		FROM record_links WHERE (source_record_id, target_record_id) IN (($1::uuid, $2::uuid), ($2::uuid, $1::uuid))`, a, b).Scan(&rows, &entries)
	return rows, entries, err
}

// Row 7 (Technical Lead, TICK-906). The agent posts t to t2 twice with one
// Idempotency-Key: the same 201, one row, one audit entry. The same key from
// the desk (tenant A, another principal) is its own request: t2 to t is the
// reverse duplicate, 409 link_exists. The same key from tenant B's agent
// links b to a random id: its own 422, never tenant A's stored 201.
func s12LinkReplay(ctx context.Context, e *etIso, fx *s12Fixture) error {
	const key = "iso-et-s12-replay"
	path := s12Records + "/" + fx.t + "/links"
	body := s12LinkBody(s12Key, fx.t2)
	first := e.s12DoKey(ctx, http.MethodPost, path, s12Agent, body, key)
	if first.code != http.StatusCreated {
		return fmt.Errorf("control: the agent linking t to t2 = %d %s, want 201", first.code, first.body)
	}
	before, err := s12Rows(ctx, e)
	if err != nil {
		return err
	}
	again := e.s12DoKey(ctx, http.MethodPost, path, s12Agent, body, key)
	if again.code != http.StatusCreated || again.body != first.body {
		return fmt.Errorf("the agent's replay = %d %s, want the first 201 byte for byte: %s", again.code, again.body, first.body)
	}
	if rows, entries, err := s12LinkCount(ctx, e, fx.t, fx.t2); err != nil || rows != 1 || entries != 1 {
		return fmt.Errorf("after the replay t-t2 has %d links and %d audit entries (%w), want 1 and 1", rows, entries, s22Err(err))
	}
	if err := s12Unmoved(ctx, e, before, "the agent's replay"); err != nil {
		return err
	}
	desk := e.s12DoKey(ctx, http.MethodPost, s12Records+"/"+fx.t2+"/links", s12Desk, s12LinkBody(s12Key, fx.t), key)
	if desk.code != http.StatusConflict || !strings.Contains(desk.body, "link_exists") {
		return fmt.Errorf("the desk's t2-t with the agent's key = %d %s, want its own 409 link_exists", desk.code, desk.body)
	}
	b := e.s12DoKey(ctx, http.MethodPost, s12Records+"/"+fx.b+"/links", s12BAgent, s12LinkBody(s12Key, s10Random), key)
	if b.code != http.StatusUnprocessableEntity || !strings.Contains(b.body, "link_target_not_found") || strings.Contains(b.body, fx.t) {
		return fmt.Errorf("tenant B's agent with tenant A's key = %d %s, want its own 422 link_target_not_found", b.code, b.body)
	}
	return s12Unmoved(ctx, e, before, "the other principals' requests under the agent's key")
}
