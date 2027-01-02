//go:build integration

// TICK-1647 (S80 P19-16, ADR-019 D12 and CI-9): GET
// /api/v1/records/{entity}/{id}/decisions against a real PostgreSQL, through
// the real handler, and that no other route shows an action's inputs.

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/erasetest"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/read"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/verify"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
)

type deInput struct {
	Name   string          `json:"name"`
	Value  json.RawMessage `json:"value"`
	Hidden *bool           `json:"hidden"`
}

type deItem struct {
	At              string    `json:"at"`
	ActorID         *string   `json:"actor_id"`
	Source          string    `json:"source"`
	Action          *string   `json:"action"`
	DocumentVersion *int      `json:"document_version"`
	RecordVersion   int64     `json:"record_version"`
	Outcome         *string   `json:"outcome"`
	Inputs          []deInput `json:"inputs"`
	InputsTruncated bool      `json:"inputs_truncated"`
}

// shown is an item's inputs as "name=value", or "name hidden".
func (d deItem) shown(t *testing.T) string {
	t.Helper()
	out := make([]string, len(d.Inputs))
	for i, in := range d.Inputs {
		switch {
		case in.Hidden == nil && in.Value != nil:
			out[i] = in.Name + "=" + string(in.Value)
		case in.Hidden != nil && *in.Hidden && in.Value == nil:
			out[i] = in.Name + " hidden"
		default:
			t.Fatalf("input %+v is neither shown nor hidden", in)
		}
	}
	return strings.Join(out, ", ")
}

type dePage struct {
	Items []deItem `json:"items"`
	Next  string   `json:"next_cursor"`
}

func (e *arEnv) decide(t *testing.T, token, entity, id, query string) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(t, http.MethodGet, "/api/v1/records/"+entity+"/"+id+"/decisions"+query, token, "", "")
}

// decisions wants a 200 whose body has nothing but what the contract names.
func (e *arEnv) decisions(t *testing.T, token, entity, id, query string) (dePage, string) {
	t.Helper()
	w := e.decide(t, token, entity, id, query)
	var p dePage
	dec := json.NewDecoder(strings.NewReader(w.Body.String()))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); w.Code != http.StatusOK || err != nil || p.Items == nil {
		t.Fatalf("decisions as %s = %d %s (%v), want 200", token, w.Code, w.Body, err)
	}
	return p, w.Body.String()
}

// wantShown wants one item, with these inputs, and the hidden text nowhere.
func (e *arEnv) wantShown(t *testing.T, token, entity, id, want string, never ...string) {
	t.Helper()
	p, body := e.decisions(t, token, entity, id, "")
	if len(p.Items) != 1 || p.Items[0].shown(t) != want {
		t.Errorf("%s sees %s, want one item with %q", token, body, want)
	}
	for _, s := range never {
		if strings.Contains(body, s) {
			t.Errorf("%s gets %q: %s", token, s, body)
		}
	}
}

// covers: listRecordDecisions 200
func TestDecisionsListWhatRan(t *testing.T) {
	e := newAREnv(t)
	r := e.job(t, "")
	if _, body := e.decisions(t, "user-a", "job", r.ID, ""); strings.TrimSpace(body) != `{"items":[]}` {
		t.Errorf("no action ran: %s, want an empty list", body)
	}
	e.ran(t, arReq{id: r.ID, action: "rename", body: `{"inputs": {"text": "scanner", "note": "a \u003cb\u003e"}}`})
	e.actions(t, e.a.id, "job", arDoc(""))
	e.ran(t, arReq{token: "lookalike-a", id: r.ID, action: "price", ifMatch: `W/"2"`, body: `{"inputs": {"cost": 12.50}}`})
	e.ran(t, arReq{id: r.ID, action: "no_hold", ifMatch: `W/"3"`})

	p, body := e.decisions(t, "user-a", "job", r.ID, "")
	if len(p.Items) != 3 || p.Next != "" {
		t.Fatalf("decisions = %s, want 3 and no cursor", body)
	}
	for i, want := range []struct {
		action   string
		document int
		version  int64
		actor    uuid.UUID
		inputs   string
	}{
		{"no_hold", 2, 4, e.a.user.PrincipalID, ""},
		{"price", 2, 3, e.a.lookalike.PrincipalID, "cost=12.50"},
		{"rename", 1, 2, e.a.user.PrincipalID, `note="a <b>", text="scanner"`},
	} {
		got := p.Items[i]
		if got.Action == nil || *got.Action != want.action || got.DocumentVersion == nil || *got.DocumentVersion != want.document ||
			got.RecordVersion != want.version || got.ActorID == nil || *got.ActorID != want.actor.String() || got.Source != "user" ||
			got.Outcome == nil || *got.Outcome != "ran" || got.InputsTruncated || got.Inputs == nil || got.At == "" {
			t.Errorf("item %d = %+v, want %+v", i, got, want)
		}
		if s := strings.NewReplacer(`\u003c`, "<", `\u003e`, ">").Replace(got.shown(t)); s != want.inputs {
			t.Errorf("item %d: inputs %s, want %s", i, s, want.inputs)
		}
	}
}

// covers: listRecordDecisions 400 401 403 404
func TestDecisionsRefusals(t *testing.T) {
	e := newAREnv(t)
	x := e.addOutsideToken(t)
	r, other, chore := e.job(t, ""), e.job(t, ""), e.mustCreateRec(t, "admin-a", "chore", "de-chore", `{"short_description": "c"}`)
	for v := 1; v <= 2; v++ {
		e.ran(t, arReq{id: r.ID, action: "no_hold", ifMatch: etag1(int64(v))})
	}
	p, _ := e.decisions(t, "user-a", "job", r.ID, "?limit=1")
	if p.Next == "" {
		t.Fatal("control: no cursor")
	}
	for name, c := range map[string]struct {
		token, id, query string
		status           int
		code             string
	}{
		"no token":                     {"", r.ID, "", http.StatusUnauthorized, "invalid_token"},
		"a forged cursor":              {"user-a", r.ID, "?cursor=AAAA.BBBB", http.StatusBadRequest, "invalid_cursor"},
		"another record's cursor":      {"user-a", other.ID, "?cursor=" + url.QueryEscape(p.Next), http.StatusBadRequest, "invalid_cursor"},
		"another person's cursor":      {"admin-a", r.ID, "?cursor=" + url.QueryEscape(p.Next), http.StatusBadRequest, "invalid_cursor"},
		"a history cursor's neighbour": {"user-a", r.ID, "?limit=0", http.StatusBadRequest, "validation_failed"},
	} {
		if w := e.decide(t, c.token, "job", c.id, c.query); w.Code != c.status || patchProblemCode(t, w) != c.code {
			t.Errorf("%s = %d %s, want %d %s", name, w.Code, w.Body, c.status, c.code)
		}
	}

	// An outside user, also on a record they may read.
	e.policy(t, []authz.Rule{acltest.AllowUsers(e.a.admin.PrincipalID, x)}, nil)
	e.setExternalAccess(t, `{"enabled": true, "types": {"job": {"read": ["short_description", "state", "requester", "note"], "write": ["short_description"]}}}`)
	mine := e.mustCreateRec(t, "outside-a", "job", "de-x", `{"short_description": "mine"}`)
	if w := e.decide(t, "outside-a", "job", mine.ID, ""); w.Code != http.StatusForbidden || patchProblemCode(t, w) != "external_not_allowed" {
		t.Errorf("an outside user = %d %s, want 403 external_not_allowed", w.Code, w.Body)
	}

	// user-a can no longer read a job. Every reason is one 404.
	want := arSame(t, e.decide(t, "admin-a", "job", uuid.NewString(), ""))
	if !strings.HasPrefix(want, "404 ") {
		t.Fatalf("an unknown record = %s", want)
	}
	for name, c := range map[string][3]string{
		"unreadable":         {"user-a", "job", r.ID},
		"another tenant's":   {"admin-b", "job", r.ID},
		"of another type":    {"admin-a", "job", chore.ID},
		"an unknown type":    {"admin-a", "nothing", r.ID},
		"not a record's id":  {"admin-a", "job", "x"},
		"an impossible type": {"admin-a", strings.Repeat("a", 200), r.ID},
	} {
		if got := arSame(t, e.decide(t, c[0], c[1], c[2], "")); got != want {
			t.Errorf("%s:\n%s\nwant\n%s", name, got, want)
		}
	}
	if w := e.decide(t, "admin-a", "job", r.ID, ""); w.Code != http.StatusOK {
		t.Errorf("control: a reader = %d", w.Code)
	}
}

// Pages neither overlap nor skip, also when entries share their time.
//
// covers: listRecordDecisions 200
func TestDecisionsPages(t *testing.T) {
	e := newAREnv(t)
	r := e.job(t, "")
	const runs = 7
	for v := 1; v <= runs; v++ {
		e.ran(t, arReq{id: r.ID, action: "rename", ifMatch: etag1(int64(v)), body: fmt.Sprintf(`{"inputs": {"text": "t%d"}}`, v)})
	}
	walk := func() (versions []int64) {
		t.Helper()
		query := "?limit=2"
		for range runs {
			p, body := e.decisions(t, "user-a", "job", r.ID, query)
			if len(p.Items) > 2 {
				t.Fatalf("a page of %d: %s", len(p.Items), body)
			}
			for _, it := range p.Items {
				versions = append(versions, it.RecordVersion)
			}
			if p.Next == "" {
				return versions
			}
			query = "?limit=2&cursor=" + url.QueryEscape(p.Next)
		}
		t.Fatal("the walk does not end")
		return nil
	}
	want := []int64{8, 7, 6, 5, 4, 3, 2}
	if got := walk(); !slices.Equal(got, want) {
		t.Errorf("walk = %v, want %v", got, want)
	}
	e.noTriggers(t, func() {
		e.superExec(t, "UPDATE audit_log SET occurred_at = date_trunc('second', now()) WHERE subject_type = 'action_run' AND subject_id = $1", r.ID)
	})
	got := walk()
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("one shared time: the walk gives versions %v, want each of %v once", got, want)
	}
}

// CI-9: each reader's own masks decide, an administrator's too.
//
// covers: listRecordDecisions 200
func TestDecisionsHideWhatTheReaderMayNotSee(t *testing.T) {
	e := newAREnv(t)
	e.actions(t, e.a.id, "job", arDoc(`, "both": {"params": {"type": "object", "additionalProperties": false, "properties": {
		"text": {"type": "string"}, "plain": {"type": "string"}}},
		"edits": [{"set": {"field": "short_description", "param": "text"}}, {"set": {"field": "note", "param": "text"}},
			{"set": {"field": "flag", "value": true}}]}`))
	priced, both, nothing := e.job(t, ""), e.job(t, ""), e.job(t, "")
	e.ran(t, arReq{id: priced.ID, action: "price", body: `{"inputs": {"cost": 987654}}`})
	e.ran(t, arReq{id: both.ID, action: "both", body: `{"inputs": {"text": "sensitive"}}`})
	e.ran(t, arReq{id: nothing.ID, action: "rename", body: `{"inputs": {"text": "open", "reason": "whispered"}}`})
	e.wantShown(t, "user-a", "job", priced.ID, "cost=987654")

	// A mask published after the run counts from the next read.
	e.masks(t, e.hidden("cost"), e.hidden("note"))
	for _, token := range []string{"user-a", "admin-a"} {
		e.wantShown(t, token, "job", priced.ID, "cost hidden", "987654")
		e.wantShown(t, token, "job", both.ID, "text hidden", "sensitive")
		// An input that sets nothing is hidden from everyone.
		e.wantShown(t, token, "job", nothing.ID, `reason hidden, text="open"`, "whispered")
	}
	e.wantShown(t, "lookalike-a", "job", priced.ID, "cost=987654")
	e.wantShown(t, "lookalike-a", "job", both.ID, `text="sensitive"`)
	e.wantShown(t, "lookalike-a", "job", nothing.ID, `reason hidden, text="open"`, "whispered")
}

// A category's field has no mask of its own: it is hidden with the category.
//
// covers: listRecordDecisions 200
func TestDecisionsHideAFieldHiddenWithItsCategory(t *testing.T) {
	c := newCCEnv(t, "")
	e := &arEnv{etEnv: c.etEnv}
	e.actions(t, e.a.id, "incident", `{"format": "nava.actions/v1", "actions": {"buy": {"params": {"type": "object", "additionalProperties": false,
		"properties": {"from": {"type": "string"}}}, "edits": [{"set": {"field": "vendor", "param": "from"}}]}}}`)
	r := e.mustCreateRec(t, "user-a", "incident", "de-cat", `{"short_description": "x", "category": "hardware", "device_model": "m"}`)
	e.ran(t, arReq{entity: "incident", id: r.ID, action: "buy", body: `{"inputs": {"from": "acme"}}`})
	e.wantShown(t, "admin-a", "incident", r.ID, `from="acme"`)
	c.hide(t, "category")
	e.wantShown(t, "admin-a", "incident", r.ID, "from hidden", "acme")
	e.wantShown(t, "lookalike-a", "incident", r.ID, `from="acme"`)
}

// What the log's cut leaves is still masked.
//
// covers: listRecordDecisions 200
func TestDecisionsOfACutEntry(t *testing.T) {
	e := newAREnv(t)
	r := e.job(t, "")
	e.ran(t, arReq{id: r.ID, action: "rename", body: `{"inputs": {"note": "secretive", "reason": "` + strings.Repeat("x", 70_000) + `", "text": "t"}}`})
	e.masks(t, e.hidden("note"))
	for token, want := range map[string]string{"lookalike-a": `note="secretive"`, "admin-a": "note hidden"} {
		e.wantShown(t, token, "job", r.ID, want, "xxx")
		p, _ := e.decisions(t, token, "job", r.ID, "")
		if it := p.Items[0]; !it.InputsTruncated || it.Action == nil || *it.Action != "rename" {
			t.Errorf("%s: %+v, want the action, inputs_truncated", token, it)
		}
	}
}

// CI-9: no other route shows an input, for an administrator without a mask
// too, and the export still verifies. An erased entry is shown by none.
//
// covers: listRecordDecisions 200
// covers: listAuditEntries 200
// covers: exportAuditEntries 200
// covers: getRecordHistory 200
func TestNoOtherRouteShowsAnActionsInputs(t *testing.T) {
	x := newExportEnv(t)
	e := &arEnv{etEnv: x.etEnv}
	e.actions(t, e.a.id, "job", arDoc(""))
	// The value is only an input: its field no longer holds it.
	r := x.mustCreateRec(t, "user-a", "job", "de-ex", `{"short_description": "one"}`)
	e.ran(t, arReq{id: r.ID, action: "rename", body: `{"inputs": {"text": "two", "reason": "canary-7731"}}`})
	x.sealAll(t)

	const redacted = `{"redacted":"diff"}`
	list := func(want string) {
		t.Helper()
		for _, query := range []string{"?subject_id=" + r.ID, "?subject_type=action_run", "?limit=500"} {
			w, p := e.auditGet(t, "admin-a", query)
			if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "canary-7731") {
				t.Errorf("audit list %s = %d %s, want no input", query, w.Code, w.Body)
			}
			n := 0
			for _, it := range p.Items {
				if it.Action != "run" {
					continue
				}
				n++
				if string(it.Diff) != want || it.DiffRedacted != (want != "") || it.DiffSalt != "" || it.DiffSHA256 == "" {
					t.Errorf("audit list %s: %+v, want diff %q and no salt", query, it, want)
				}
			}
			if n != 1 {
				t.Errorf("audit list %s: %d action_run entries, want 1", query, n)
			}
		}
	}
	export := func(want string) {
		t.Helper()
		for _, query := range []string{"", "?subject_id=" + r.ID + "&stubs=false", "?subject_type=action_run", "?format=csv"} {
			w := x.export(t, "admin-a", query)
			body := w.Body.String()
			if w.Code != http.StatusOK || strings.Contains(body, "canary-7731") {
				t.Errorf("export %s = %d %s, want no input", query, w.Code, body)
			}
			if query == "?format=csv" {
				continue
			}
			if got := strings.Contains(body, `"diff":"{\"redacted\":\"diff\"}","diff_salt":null`); got != (want != "") {
				t.Errorf("export %s: a redacted diff %t, want %t: %s", query, got, want != "", body)
			}
			if rep := report(t, []byte(body)); rep.Outcome == verify.OutcomeTampered || query == "" && rep.Outcome != verify.OutcomePass {
				t.Errorf("export %s: outcome %s, %+v", query, rep.Outcome, rep.Failure)
			}
		}
	}
	history := func() {
		t.Helper()
		w := e.do(t, http.MethodGet, "/api/v1/records/job/"+r.ID+"/history", "admin-a", "", "")
		var p struct {
			Items []json.RawMessage `json:"items"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || w.Code != http.StatusOK || len(p.Items) != 2 || strings.Contains(w.Body.String(), "canary-7731") {
			t.Errorf("history = %d %s, want the create and the save only", w.Code, w.Body)
		}
	}
	list(redacted)
	export(redacted)
	history()
	if p, body := e.decisions(t, "admin-a", "job", r.ID, ""); len(p.Items) != 1 || !strings.Contains(body, `"two"`) {
		t.Errorf("control: decisions = %s", body)
	}

	var id uuid.UUID
	if err := e.super.QueryRow(t.Context(), "SELECT id FROM audit_log WHERE subject_type = 'action_run' AND subject_id = $1", r.ID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := erasetest.Erase(t.Context(), x.rolePool(t, erasetest.Role), e.a.id, uuid.New(), []uuid.UUID{id}); err != nil {
		t.Fatal(err)
	}
	x.sealAll(t)
	list("")
	export("")
	history()
	p, body := e.decisions(t, "admin-a", "job", r.ID, "")
	if len(p.Items) != 1 {
		t.Fatalf("erased: decisions = %s, want the entry to stay", body)
	}
	if it := p.Items[0]; it.Action != nil || it.DocumentVersion != nil || it.Outcome != nil || !it.InputsTruncated ||
		it.Inputs == nil || len(it.Inputs) != 0 || it.RecordVersion != 2 || it.ActorID == nil || strings.Contains(body, `"two"`) {
		t.Errorf("erased: %s", body)
	}
}

// The audit list and the export filter by the two subject types of S80.
//
// covers: listAuditEntries 200
// covers: exportAuditEntries 200
func TestAuditFiltersByActionSubjectTypes(t *testing.T) {
	x := newExportEnv(t)
	e := &arEnv{etEnv: x.etEnv}
	const doc = `{"format": "nava.actions/v1", "actions": {"rename": {
  "params": {"type": "object", "additionalProperties": false, "required": ["text"], "properties": {"text": {"type": "string", "maxLength": 200}}},
  "edits": [{"set": {"field": "short_description", "param": "text"}}]}}}`
	if w := e.access(t, http.MethodPut, "/api/v1/entity-types/job/actions", "admin-a", "af-publish", `W/"0"`, doc); w.Code != http.StatusOK {
		t.Fatalf("publish = %d %s", w.Code, w.Body)
	}
	r := x.mustCreateRec(t, "user-a", "job", "af-1", `{"short_description": "one"}`)
	e.ran(t, arReq{id: r.ID, action: "rename", body: `{"inputs": {"text": "two"}}`})
	x.sealAll(t)

	for subject, action := range map[string]string{"entity_actions": "publish", "action_run": "run"} {
		query := "?subject_type=" + subject
		w, p := e.auditGet(t, "admin-a", query)
		if w.Code != http.StatusOK || len(p.Items) != 1 || p.Items[0].Action != action {
			t.Errorf("audit list %s = %d %s, want the one %s entry", query, w.Code, w.Body, action)
		}
		w = x.export(t, "admin-a", query)
		if w.Code != http.StatusOK {
			t.Errorf("export %s = %d %s", query, w.Code, w.Body)
			continue
		}
		n := 0
		for l := range strings.Lines(w.Body.String()) {
			if !strings.HasPrefix(l, `{"kind":"entry"`) {
				continue
			}
			n++
			if !strings.Contains(l, `"subject_type":"`+subject+`"`) {
				t.Errorf("export %s: another entry: %s", query, l)
			}
		}
		if n != 1 {
			t.Errorf("export %s: %d entries, want 1", query, n)
		}
		if rep := report(t, w.Body.Bytes()); rep.Outcome != verify.OutcomePass {
			t.Errorf("export %s: outcome %s, %+v", query, rep.Outcome, rep.Failure)
		}
	}
}

// 500 action_run entries don't count towards the history's cap of 500.
//
// covers: getRecordHistory 200
func TestActionEntriesDoNotFillARecordsHistory(t *testing.T) {
	e := newAREnv(t)
	r := e.job(t, "")
	e.ran(t, arReq{id: r.ID, action: "no_hold"})
	e.noTriggers(t, func() {
		e.superExec(t, `INSERT INTO audit_log SELECT (jsonb_populate_record(a, jsonb_build_object('id', gen_random_uuid(), 'version_after', 1000 + n))).*
			FROM audit_log a, generate_series(1, 500) n WHERE a.subject_type = 'action_run' AND a.subject_id = $1`, r.ID)
	})
	if n := len(e.entries(t, "action_run", r.ID)); n != 501 {
		t.Fatalf("control: %d action_run entries", n)
	}
	w := e.do(t, http.MethodGet, "/api/v1/records/job/"+r.ID+"/history", "user-a", "", "")
	if w.Code != http.StatusOK || strings.Count(w.Body.String(), `"action":`) != 2 {
		t.Errorf("history = %d %s, want the create and the save", w.Code, w.Body)
	}
}

// Tenant B reaches none of A's entries by A's record id: not through the
// route, and not as the audit reader's role.
//
// covers: listRecordDecisions 404
func TestDecisionsNeverCrossTenants(t *testing.T) {
	e := newAREnv(t)
	mine := e.job(t, "")
	e.actions(t, e.b.id, "job", arDoc(""))
	theirs := e.mustCreateRec(t, "admin-b", "job", "de-b", `{"short_description": "b"}`)
	e.ran(t, arReq{id: mine.ID, action: "rename", body: `{"inputs": {"text": "only-a"}}`})
	e.ran(t, arReq{token: "admin-b", id: theirs.ID, action: "rename", body: `{"inputs": {"text": "only-b"}}`})

	got, unknown := e.decide(t, "admin-b", "job", mine.ID, ""), e.decide(t, "admin-b", "job", uuid.NewString(), "")
	if got.Code != http.StatusNotFound || arSame(t, got) != arSame(t, unknown) {
		t.Errorf("tenant B on A's record = %d %s, an unknown one %s", got.Code, got.Body, unknown.Body)
	}
	e.wantShown(t, "admin-b", "job", theirs.ID, `text="only-b"`, "only-a")

	r := read.Reader{Pool: etAuditReader(t, e.pool), Masker: read.StaticMasker{}}
	id := uuid.MustParse(mine.ID)
	for name, tenant := range map[string]uuid.UUID{"A": e.a.id, "B": e.b.id} {
		want := map[string]int{"A": 1}[name]
		entries, err := r.RawActionRuns(t.Context(), tenant, id, read.ActionRunFilter{Workflow: true, Erased: true}, nil, 10)
		if err != nil || len(entries) != want {
			t.Errorf("the reader in tenant %s: %d entries, %v; want %d", name, len(entries), err, want)
		}
	}
}
