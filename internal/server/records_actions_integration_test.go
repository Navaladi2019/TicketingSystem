//go:build integration

// TICK-1646 (S80 P19-15, ADR-019-A3): POST
// /api/v1/records/{entity}/{id}/actions/{key} against a real PostgreSQL,
// through the real handler. What the route can't show (an outside user, a run
// inside a cascade) calls actionrun.Runner on the same database.

package server_test

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/records/actionrun"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The save, its two audit entries and the answer.
//
// covers: runRecordAction 200
func TestActionRunsInOneAuditedSave(t *testing.T) {
	e := newAREnv(t)
	r := e.job(t, `, "note": "old"`)
	got := e.ran(t, arReq{id: r.ID, action: "rename", body: `{"inputs": {"text": "scanner", "reason": "moved"}}`})
	if got.Version != 2 || got.DocumentVersion != 1 {
		t.Errorf("result = %+v, want version 2 from document 1", got)
	}
	if d := e.data(t, r.ID); d["short_description"] != "scanner" || d["note"] != "old" {
		t.Errorf("data = %v: want the text set, and note, whose input wasn't given, untouched", d)
	}
	saves, runs := e.entries(t, "record", r.ID), e.entries(t, "action_run", r.ID)
	if len(saves) != 2 || len(runs) != 1 {
		t.Fatalf("%d record entries, %d action_run entries; want 2 (create, action) and 1", len(saves), len(runs))
	}
	save, run := saves[1], runs[0]
	if run.Action != "run" || run.Source != "user" || run.Actor != e.a.user.PrincipalID.String() || run.Before != 1 || run.After != 2 {
		t.Errorf("action_run = %+v", run)
	}
	if run.Causation == "" || run.Causation != save.Causation || run.Depth != save.Depth || save.After != run.After {
		t.Errorf("action_run belongs to cause %s:%d, the save to %s:%d", run.Causation, run.Depth, save.Causation, save.Depth)
	}
	want := `[{"op":"add","path":"/action_run","value":{"action":"rename","document_version":1,"outcome":"ran","started":[],"refused":[],"inputs":{}}},` +
		`{"op":"add","path":"/action_run/inputs/reason","value":{"value":"moved","fields":[]}},` +
		`{"op":"add","path":"/action_run/inputs/text","value":{"value":"scanner","fields":["short_description"]}}]`
	if run.Diff != want {
		t.Errorf("diff = %s\nwant   %s", run.Diff, want)
	}

	// No body and a body without inputs both mean none.
	for i, body := range []string{"", `{}`, `{"inputs": {}}`} {
		if got := e.ran(t, arReq{id: r.ID, action: "no_hold", ifMatch: etag1(int64(i + 2)), body: body}); got.Version != int64(i+3) {
			t.Errorf("body %q: version %d", body, got.Version)
		}
	}
}

// An audit entry over 64 KiB loses inputs, never what ran.
//
// covers: runRecordAction 200
func TestActionEntryKeepsWhatRanWhenInputsAreCut(t *testing.T) {
	e := newAREnv(t)
	r := e.job(t, "")
	e.ran(t, arReq{id: r.ID, action: "rename", body: `{"inputs": {"text": "scanner", "reason": "` + strings.Repeat("x", 70_000) + `"}}`})
	runs := e.entries(t, "action_run", r.ID)
	if len(runs) != 1 || !runs[0].Truncated || strings.Contains(runs[0].Diff, "xxx") ||
		!strings.Contains(runs[0].Diff, `"action":"rename","document_version":1,"outcome":"ran"`) {
		t.Errorf("entries = %.300v, want one, truncated, that still says what ran", runs)
	}
}

// covers: runRecordAction 400 401 412 422 428 429
func TestActionRefusalsWriteNothing(t *testing.T) {
	e := newAREnv(t)
	r := e.job(t, "")
	rename := func(change func(*arReq)) arReq {
		req := arReq{id: r.ID, action: "rename", body: `{"inputs": {"text": "scanner"}}`}
		change(&req)
		return req
	}

	e.refused(t, "no token", rename(func(q *arReq) { q.token = "-" }), http.StatusUnauthorized, "invalid_token")
	if w := e.send(t, rename(func(q *arReq) { q.key = "-" })); w.Code != http.StatusBadRequest {
		t.Errorf("no key = %d %s", w.Code, w.Body)
	}
	// The body's shape comes before the record, and is never echoed.
	w := e.refused(t, "unknown member", rename(func(q *arReq) { q.id, q.body = uuid.NewString(), `{"inputs": {}, "surprise": 1}` }), http.StatusBadRequest, "unknown_field")
	if strings.Contains(w.Body.String(), "surprise") {
		t.Errorf("the unknown member is echoed: %s", w.Body)
	}
	e.refused(t, "no If-Match", rename(func(q *arReq) { q.ifMatch = "-" }), http.StatusPreconditionRequired, "if_match_required")
	e.refused(t, "If-Match *", rename(func(q *arReq) { q.ifMatch = "*" }), http.StatusPreconditionRequired, "if_match_required")
	w = e.refused(t, "stale", rename(func(q *arReq) { q.ifMatch = `W/"7"` }), http.StatusPreconditionFailed, "version_conflict")
	if w.Header().Get("ETag") != `W/"1"` {
		t.Errorf("stale: ETag = %q, want the current one", w.Header().Get("ETag"))
	}

	// A body that is no object never reaches the handler, as for PATCH.
	e.refused(t, "body not object", rename(func(q *arReq) { q.body = `[]` }), http.StatusBadRequest, "validation_failed", "/body type")

	// Inputs: every problem at once, and no value.
	for name, tc := range map[string]struct {
		body string
		want []string
	}{
		"missing":          {`{}`, []string{"/inputs/text required"}},
		"several":          {`{"inputs": {"text": "", "note": 5, "zz": "s3cr3t-value"}}`, []string{"/inputs/note type", "/inputs/text length", "/inputs/zz unknown_input"}},
		"not an object":    {`{"inputs": 5}`, []string{"/inputs type"}},
		"null":             {`{"inputs": null}`, []string{"/inputs type"}},
		"duplicate member": {`{"inputs": {"text": "a", "text": "b"}}`, []string{"/body/inputs/text duplicate"}},
		"long paths": {`{"inputs": {"text": "a", "` + strings.Repeat("k", 32<<10) + `": [` + strings.Repeat("0,", 40) + `0]}}`,
			[]string{"/inputs limit_exceeded"}},
		"a long number": {`{"inputs": {"text": "a", "note": 0.` + strings.Repeat("1", 31) + `}}`, []string{"/inputs/note range"}},
		"a secret": {`{"inputs": {"text": "https://u:s3cr3t-value@example.test/", "reason": "https://u:s3cr3t-value@example.test/"}}`,
			[]string{"/inputs/reason audit_secret_in_diff", "/inputs/text audit_secret_in_diff"}},
	} {
		w := e.refused(t, name, rename(func(q *arReq) { q.body = tc.body }), http.StatusUnprocessableEntity, "action_inputs_invalid", tc.want...)
		if strings.Contains(w.Body.String(), "s3cr3t") {
			t.Errorf("%s: a value is echoed: %s", name, w.Body)
		}
	}

	// The pipeline's own checks answer as for PATCH.
	long := strings.Repeat("x", 161)
	patched := e.patch(t, "user-a", "job", r.ID, `W/"1"`, `{"data": {"short_description": "`+long+`"}}`)
	got := e.refused(t, "a value the type refuses", rename(func(q *arReq) { q.body = `{"inputs": {"text": "` + long + `"}}` }),
		http.StatusUnprocessableEntity, "record_invalid", "/data/short_description maxLength")
	if arSame(t, got) != arSame(t, patched) {
		t.Errorf("a value the type refuses: %s\nPATCH: %s", arSame(t, got), arSame(t, patched))
	}
	e.ran(t, arReq{id: r.ID, action: "close"})
	e.refused(t, "an illegal state change", arReq{id: r.ID, action: "reopen", ifMatch: `W/"2"`},
		http.StatusUnprocessableEntity, "illegal_transition", "/data/state transition")

	e.lim.reset(false)
	e.refused(t, "rate limited", rename(func(*arReq) {}), http.StatusTooManyRequests, "rate_limited")
}

// CI-1: whatever isn't there, or isn't the caller's, is one 404, also without
// If-Match and with inputs that no action takes.
//
// covers: runRecordAction 404
func TestActionNotFoundIsOneAnswer(t *testing.T) {
	e := newAREnv(t)
	r := e.job(t, "")
	chore := e.mustCreateRec(t, "admin-a", "chore", "ar-chore", `{"short_description": "sweep"}`)
	theirs := e.mustCreateRec(t, "admin-b", "job", "ar-theirs", `{"short_description": "theirs"}`)
	missing := ""
	want := func(name string, req arReq) {
		t.Helper()
		got := arSame(t, e.refused(t, name, req, http.StatusNotFound, "not_found"))
		if missing = cmp.Or(missing, got); got != missing {
			t.Errorf("%s: %s\ndiffers from %s", name, got, missing)
		}
	}
	for name, change := range map[string]func(*arReq){
		"no such record":           func(q *arReq) { q.id = uuid.NewString() },
		"an impossible record id":  func(q *arReq) { q.id = "nothing" },
		"another tenant's record":  func(q *arReq) { q.id = theirs.ID },
		"another type's record":    func(q *arReq) { q.id = chore.ID },
		"no such type":             func(q *arReq) { q.entity = "nothing" },
		"a type without a doc":     func(q *arReq) { q.entity, q.id = "chore", chore.ID },
		"no such action":           func(q *arReq) { q.action = "nothing" },
		"an impossible action key": func(q *arReq) { q.action = "%00" },
	} {
		req := arReq{id: r.ID, action: "rename", body: `{"inputs": {"text": "scanner"}}`}
		change(&req)
		want(name, req)
		req.ifMatch, req.body = "-", `{"inputs": 5}`
		want(name+", bare", req)
	}
	// Tenant B has a type "job" too, and no document for it.
	want("tenant A's action on tenant B's record", arReq{token: "admin-b", id: theirs.ID, action: "rename"})

	e.policy(t, []authz.Rule{acltest.AllowUsers(e.a.admin.PrincipalID)}, nil)
	want("a record the caller can't read", arReq{id: r.ID, action: "rename"})
}

// CI-7: no right to write the record, or one field an edit names, is 403
// before the inputs or the criteria say anything.
//
// covers: runRecordAction 403
func TestActionNeedsEveryWriteRight(t *testing.T) {
	e := newAREnv(t)
	r := e.job(t, "")
	forbidden := func(name, action, body string) string {
		t.Helper()
		return arSame(t, e.refused(t, name, arReq{id: r.ID, action: action, body: body}, http.StatusForbidden, "forbidden"))
	}

	// cost is an optional input of price: 403 whether or not it is given, and
	// also when the field is hidden.
	readers := authz.Subject{Users: []uuid.UUID{e.a.user.PrincipalID}, Groups: []uuid.UUID{e.a.lookalikeGroup}}
	for name, mask := range map[string]authz.Mask{
		"hidden":    e.hidden("cost"),
		"read only": {Field: "cost", Read: readers, Write: e.hidden("cost").Write},
	} {
		e.masks(t, mask)
		forbidden(name+", not given", "price", "")
		forbidden(name+", given", "price", `{"inputs": {"cost": 5}}`)
		forbidden(name+", wrong type", "price", `{"inputs": {"cost": "x"}}`)
	}
	all := authz.Subject{Users: []uuid.UUID{e.a.admin.PrincipalID, e.a.user.PrincipalID, e.a.lookalike.PrincipalID}}
	read := authz.Rule{ID: "read", Ops: []string{authz.OpRead}, Who: all}
	e.policy(t, []authz.Rule{read, {ID: "some", Ops: []string{authz.OpWrite}, Fields: []string{"note", "short_description"}, Who: all}}, nil)
	forbidden("a rule without the field", "price", "")

	// May write the record as it is, but not as the action would leave it.
	e.policy(t, []authz.Rule{read, {ID: "new", Ops: []string{authz.OpWrite}, Who: all, Where: []authz.Cond{{Column: "state", Op: authz.CondEq, Values: []string{"new"}}}}}, nil)
	forbidden("out of the caller's reach", "close", "")

	// The same for the edited field alone: "state" only while it is "new". The
	// caller may still write the closed record's note, so the record itself
	// stays in reach, and PATCH would name the field in a 422.
	e.policy(t, []authz.Rule{
		read,
		{ID: "state", Ops: []string{authz.OpWrite}, Fields: []string{"state"}, Who: all, Where: []authz.Cond{{Column: "state", Op: authz.CondEq, Values: []string{"new"}}}},
		{ID: "note", Ops: []string{authz.OpWrite}, Fields: []string{"note"}, Who: all},
	}, nil)
	forbidden("the field out of the caller's reach", "close", "")

	// A reader who may not write: the same for a member and a non-member, so
	// the refusal says nothing about the team (A3-T6).
	e.policy(t, []authz.Rule{read}, nil)
	in := `{"inputs": {"team": "` + e.a.adminGroup.String() + `", "person": "%s"}}`
	member := forbidden("a reader, a member", "assign", fmt.Sprintf(in, e.a.admin.PrincipalID))
	if other := forbidden("a reader, no member", "assign", fmt.Sprintf(in, e.a.user.PrincipalID)); member != other {
		t.Errorf("a reader can tell a member from a non-member:\n%s\n%s", member, other)
	}
}

// CI-8, A3-T5: a criterion on a field the caller can't see refuses, whatever
// the field holds and wherever the criterion stands, and the answer is that
// of an ordinary condition that doesn't hold.
//
// covers: runRecordAction 422
func TestActionCriterionOnAHiddenFieldAlwaysRefuses(t *testing.T) {
	e := newAREnv(t)
	jobs := map[string]string{
		"on hold": e.job(t, `, "legal_hold": true, "flag": true`).ID, "not on hold": e.job(t, `, "legal_hold": false, "flag": true`).ID, "nothing set": e.job(t, `, "flag": true`).ID,
	}
	unmet := func(name string, req arReq) string {
		t.Helper()
		return arSame(t, e.refused(t, name, req, http.StatusUnprocessableEntity, "action_criteria_failed"))
	}
	ordinary := unmet("an ordinary failure", arReq{id: e.job(t, "").ID, action: "flagged"})
	if !strings.Contains(ordinary, `"detail":"This action's conditions aren't met."`) {
		t.Errorf("answer = %s", ordinary)
	}
	if got := unmet("on hold, visible", arReq{id: jobs["on hold"], action: "no_hold"}); got != ordinary {
		t.Errorf("a visible field: %s", got)
	}
	e.masks(t, e.hidden("legal_hold"))
	for name, id := range jobs {
		for _, action := range []string{"no_hold", "no_hold_not", "no_hold_any"} {
			if got := unmet(name+", "+action, arReq{id: id, action: action}); got != ordinary {
				t.Errorf("%s, %s: %s\nwant %s", name, action, got, ordinary)
			}
		}
	}
	// Someone who sees the field gets the real answer.
	e.ran(t, arReq{token: "lookalike-a", id: jobs["not on hold"], action: "no_hold"})
	unmet("seen, on hold", arReq{token: "lookalike-a", id: jobs["on hold"], action: "no_hold"})
}

// A category's field has no mask of its own: it is hidden with the category.
//
// covers: runRecordAction 200 422
func TestActionCriterionOnAFieldHiddenWithItsCategoryRefuses(t *testing.T) {
	c := newCCEnv(t, "")
	e := &arEnv{etEnv: c.etEnv}
	e.actions(t, e.a.id, "incident", `{"format": "nava.actions/v1", "actions": {"go": {`+arNoInputs+`,
		"criteria": {"field": {"path": "/vendor", "op": "ne", "value": "acme"}}, "edits": [{"set": {"field": "short_description", "value": "ran"}}]}}}`)
	r := e.mustCreateRec(t, "user-a", "incident", "ar-cat", `{"short_description": "x", "category": "hardware", "device_model": "m", "vendor": "other"}`)
	e.ran(t, arReq{entity: "incident", id: r.ID, action: "go"})
	c.hide(t, "category")
	e.refused(t, "hidden with its category", arReq{entity: "incident", id: r.ID, action: "go", ifMatch: `W/"2"`}, http.StatusUnprocessableEntity, "action_criteria_failed")
	e.ran(t, arReq{token: "lookalike-a", entity: "incident", id: r.ID, action: "go", ifMatch: `W/"2"`})
}

// A3-T6 and CI-1: "the person is in the team", and ids of nobody here.
//
// covers: runRecordAction 200 422
func TestActionAssignsOnlyAMemberOfTheTeam(t *testing.T) {
	e := newAREnv(t)
	team, gone := e.addGroup(t, e.a, "/desk", false), e.addGroup(t, e.a, "/gone", false)
	person := func(group uuid.UUID, set string) string {
		id := uuid.New()
		e.superExec(t, "INSERT INTO principals (tenant_id, id, keycloak_user_id, enabled, synced_at) VALUES ($1, $2, $3, true, now())", e.a.id, id, "kc-"+id.String())
		if group != uuid.Nil {
			e.superExec(t, "INSERT INTO group_members (tenant_id, group_id, principal_id) VALUES ($1, $2, $3)", e.a.id, group, id)
		}
		if set != "" {
			e.noTriggers(t, func() { e.superExec(t, "UPDATE principals SET "+set+" WHERE id = $1", id) })
		}
		return id.String()
	}
	member, inGone := person(team, ""), person(gone, "")
	e.noTriggers(t, func() { e.superExec(t, "UPDATE groups SET deleted_at = now() WHERE id = $1", gone) }) // its member's row stays
	r := e.job(t, "")
	assign := func(team, person string) arReq {
		return arReq{id: r.ID, action: "assign", body: `{"inputs": {"team": "` + team + `", "person": "` + person + `"}}`}
	}
	const noTeam, noPerson = "/inputs/team unknown_reference", "/inputs/person unknown_reference"
	invalid := func(name string, req arReq, want ...string) string {
		t.Helper()
		return arSame(t, e.refused(t, name, req, http.StatusUnprocessableEntity, "action_inputs_invalid", want...))
	}
	unknown := invalid("ids of nobody", assign(uuid.NewString(), uuid.NewString()), noPerson, noTeam)
	if foreign := invalid("tenant B's ids", assign(e.b.adminGroup.String(), e.b.admin.PrincipalID.String()), noPerson, noTeam); foreign != unknown {
		t.Errorf("tenant B's ids: %s\nunknown ids: %s", foreign, unknown)
	}
	invalid("a removed team", assign(gone.String(), inGone), noTeam)
	invalid("a removed person", assign(team.String(), person(team, "deleted_at = now(), enabled = false")), noPerson)
	e.refused(t, "no member", assign(team.String(), person(uuid.Nil, "")), http.StatusUnprocessableEntity, "action_criteria_failed")
	e.refused(t, "a disabled member", assign(team.String(), person(team, "enabled = false")), http.StatusUnprocessableEntity, "action_criteria_failed")

	// Capitals name the same people; records and the audit log hold lower case.
	e.ran(t, assign(strings.ToUpper(team.String()), strings.ToUpper(member)))
	if d := e.data(t, r.ID); d["group"] != team.String() || d["assignee"] != member {
		t.Errorf("data = %v", d)
	}
	if runs := e.entries(t, "action_run", r.ID); len(runs) != 1 || !strings.Contains(runs[0].Diff, `{"value":"`+member+`","fields":["assignee"]}`) {
		t.Errorf("action_run = %v", runs)
	}
}

// CI-4: a repeated request answers what the first one did and writes nothing,
// whatever has happened since; the key with another request is refused.
//
// covers: runRecordAction 200 409
func TestActionReplaysItsAnswer(t *testing.T) {
	e := newAREnv(t)
	r, other := e.job(t, ""), e.job(t, "")
	req := arReq{id: r.ID, action: "rename", key: "ar-replay", body: `{"inputs": {"text": "scanner"}}`}
	first := e.send(t, req)
	wantRan(t, first, req)
	for name, change := range map[string]func(*arReq){
		"other inputs":   func(q *arReq) { q.body = `{"inputs": {"text": "copier"}}` },
		"other record":   func(q *arReq) { q.id = other.ID },
		"other action":   func(q *arReq) { q.action = "price" },
		"no such record": func(q *arReq) { q.id = "nothing" }, // the key comes before every check
	} {
		q := req
		change(&q)
		e.refused(t, name, q, http.StatusConflict, "idempotency_key_reuse")
	}
	replay := func(when string) {
		t.Helper()
		before := e.state(t)
		w := e.send(t, req)
		if w.Code != http.StatusOK || w.Body.String() != first.Body.String() || w.Header().Get("ETag") != `W/"2"` {
			t.Errorf("replay %s = %d %s %s, want %s", when, w.Code, w.Header().Get("ETag"), w.Body, first.Body)
		}
		if after := e.state(t); !slices.Equal(before, after) {
			t.Errorf("replay %s wrote", when)
		}
	}
	replay("at once")
	if w := e.patch(t, "admin-a", "job", r.ID, `W/"2"`, `{"data": {"note": "later"}}`); w.Code != http.StatusOK {
		t.Fatalf("patch = %d %s", w.Code, w.Body)
	}
	replay("after the record changed")
	e.policy(t, []authz.Rule{acltest.AllowUsers(e.a.admin.PrincipalID)}, nil)
	replay("after the caller lost access")
}

// covers: runRecordAction 200
func TestActionSentSeveralTimesAtOnceRunsOnce(t *testing.T) {
	e := newAREnv(t)
	r := e.job(t, "")
	req := arReq{id: r.ID, action: "rename", body: `{"inputs": {"text": "scanner"}}`}
	const n = 6
	answers := make(chan *httptest.ResponseRecorder, n)
	for range n {
		go func() { answers <- e.post(t, req, "ar-at-once") }()
	}
	ok := 0
	for range n {
		switch w := <-answers; w.Code {
		case http.StatusOK:
			ok++
			if got := wantRan(t, w, req); got.Version != 2 {
				t.Errorf("version = %d", got.Version)
			}
		case http.StatusConflict:
			nfProblem(t, w, http.StatusConflict, "idempotency_in_flight")
		default:
			t.Errorf("answer = %d %s", w.Code, w.Body)
		}
	}
	if saves, runs := e.entries(t, "record", r.ID), e.entries(t, "action_run", r.ID); ok == 0 || len(saves) != 2 || len(runs) != 1 {
		t.Errorf("%d answers 200, %d record entries, %d action_run; want at least 1, 2 (create, action) and 1", ok, len(saves), len(runs))
	}
}

// A save that commits between the criteria check and the action's own save
// makes the action stale: here it puts the record on hold.
//
// covers: runRecordAction 412
func TestActionLosingARaceIsStale(t *testing.T) {
	e := newAREnv(t)
	r := e.job(t, "")
	e.superExec(t, "ALTER TABLE records DISABLE TRIGGER records_audit_commit_check")
	t.Cleanup(func() {
		_, _ = e.super.Exec(context.Background(), "ALTER TABLE records ENABLE TRIGGER records_audit_commit_check")
	})
	watch, err := pgx.ConnectConfig(t.Context(), e.super.Config())
	if err != nil {
		t.Fatal(err)
	}
	defer watch.Close(context.Background())
	tx, err := e.super.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(t.Context(), `UPDATE records SET version = 2, data = data || '{"legal_hold": true}' WHERE id = $1`, r.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- e.post(t, arReq{id: r.ID, action: "no_hold"}, "ar-race") }()
	for deadline, blocked := time.Now().Add(20*time.Second), false; !blocked; time.Sleep(20 * time.Millisecond) {
		if err := watch.QueryRow(t.Context(), `SELECT EXISTS (SELECT FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND pid <> pg_backend_pid())`).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if time.Now().After(deadline) {
			t.Fatal("the action never waited for the record")
		}
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	w := <-done
	nfProblem(t, w, http.StatusPreconditionFailed, "version_conflict")
	if w.Header().Get("ETag") != `W/"2"` {
		t.Errorf("ETag = %q", w.Header().Get("ETag"))
	}
	if saves, runs := e.entries(t, "record", r.ID), e.entries(t, "action_run", r.ID); len(saves) != 1 || len(runs) != 0 {
		t.Errorf("%d record entries, %d action_run; want the create only", len(saves), len(runs))
	}
}

// The start of a workflow: once, on this record, the version that is current
// then, whatever its trigger and "when" say. The action has no edits, and is a
// save all the same.
//
// covers: runRecordAction 200 500
// covers: listRecordRuns 200
// covers: getWorkflowRun 200
func TestActionStartsAWorkflow(t *testing.T) {
	e := newAREnv(t)
	never := `, "when": {"field": {"path": "/note", "op": "eq", "value": "never"}}`
	mustPublishID(t, e.etEnv, "admin-a", "escalate", arWorkflow("record.updated", never))
	code, b := e.wfPublish(t, "admin-a", "escalate", "ar-wf-2", arWorkflow("record.created", never))
	if code != http.StatusCreated {
		t.Fatalf("publish v2 = %d %s", code, b)
	}
	current := wfParse(t, b).VersionID.String()
	e.actions(t, e.a.id, "job", arDoc(arStart("escalate", "missing")+`,
		"escalate_and_reopen": {`+arNoInputs+`, "edits": [], "side_effects": [{"start_workflow": {"workflow": "escalate"}}, {"start_workflow": {"workflow": "missing"}}]}`))
	r := e.job(t, "")
	if got := e.ran(t, arReq{id: r.ID, action: "escalate"}); got.Version != 2 || got.DocumentVersion != 2 {
		t.Errorf("result = %+v", got)
	}
	if got := e.starts(t, r.ID); !slices.Equal(got, []string{current}) {
		t.Errorf("starts = %v, want one of version %s", got, current)
	}
	saves, runs := e.entries(t, "record", r.ID), e.entries(t, "action_run", r.ID)
	if len(saves) != 2 || saves[1].Before != 1 || saves[1].After != 2 || len(runs) != 1 || !strings.Contains(runs[0].Diff, `"started":["escalate"],"refused":[]`) {
		t.Errorf("record entries = %+v\naction_run = %+v", saves, runs)
	}

	// Only people run actions, so no run started this one: its chain of starters
	// is recorded and empty. A chain that isn't recorded hides the run.
	var id uuid.UUID
	var versions, steps string
	if err := e.super.QueryRow(t.Context(), `SELECT outbox_id, coalesce(starter_version_ids::text, 'NULL'), coalesce(starter_step_ids::text, 'NULL') FROM workflow_ref
		WHERE tenant_id = $1 AND record_id = $2`, e.a.id, r.ID).Scan(&id, &versions, &steps); err != nil {
		t.Fatal(err)
	}
	if versions != "{}" || steps != "{}" {
		t.Errorf("chain of starters = %v and %v, want {} and {}", versions, steps)
	}
	if rec := e.do(t, http.MethodGet, "/api/v1/records/job/"+r.ID+"/runs", "user-a", "", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), id.String()) {
		t.Errorf("the record's runs = %d %s, want run %s", rec.Code, rec.Body, id)
	}
	if rec := e.do(t, http.MethodGet, "/api/v1/workflow-runs/"+id.String(), "admin-a", "", ""); rec.Code != http.StatusOK {
		t.Errorf("the run's page = %d %s, want 200", rec.Code, rec.Body)
	}

	// Publish checks that the workflow exists, so a missing one is a defect.
	// It takes the save, and a start made before it, back.
	for _, action := range []string{"missing", "escalate_and_reopen"} {
		e.refused(t, action, arReq{id: r.ID, action: action, ifMatch: `W/"2"`}, http.StatusInternalServerError, "internal_error")
	}
}

// ADR-024 D5: nothing new starts from a workflow that is switched off. The
// action still saves and names it as refused, but this is no loop: no start is
// claimed and there is no cascade_cycle entry. Switched on, it starts, even for
// the same cause.
//
// covers: runRecordAction 200
func TestActionSkipsAWorkflowThatIsSwitchedOff(t *testing.T) {
	e := newAREnv(t)
	never := `, "when": {"field": {"path": "/note", "op": "eq", "value": "never"}}`
	off := mustPublishID(t, e.etEnv, "admin-a", "off", arWorkflow("record.updated", never)).String()
	on := mustPublishID(t, e.etEnv, "admin-a", "on", arWorkflow("record.updated", never)).String()
	e.actions(t, e.a.id, "job", arDoc(arStart("off")+`,
		"both": {`+arNoInputs+`, "edits": [{"set": {"field": "note", "value": "ran"}}], "side_effects": [{"start_workflow": {"workflow": "off"}}, {"start_workflow": {"workflow": "on"}}]}`))
	e.mustState(t, "off", false)

	check := func(id, what, outcome string, claims int, starts ...string) {
		t.Helper()
		runs := e.entries(t, "action_run", id)
		if len(runs) == 0 || !strings.Contains(runs[len(runs)-1].Diff, outcome) {
			t.Errorf("%s: action_run = %+v, want %s", what, runs, outcome)
		}
		if got := e.starts(t, id); !slices.Equal(got, starts) {
			t.Errorf("%s: starts = %v, want %v", what, got, starts)
		}
		var claimed int
		if err := e.super.QueryRow(t.Context(), `SELECT count(*) FROM cascade_start WHERE tenant_id = $1 AND record_id = $2`, e.a.id, id).Scan(&claimed); err != nil {
			t.Fatal(err)
		}
		if cycles := len(e.entries(t, "cascade_key", "")); claimed != claims || cycles != 0 {
			t.Errorf("%s: %d claims and %d cascade_cycle entries, want %d and 0", what, claimed, cycles, claims)
		}
	}

	r := e.job(t, "")
	if got := e.ran(t, arReq{id: r.ID, action: "off"}); got.Version != 2 {
		t.Errorf("result = %+v, want the save", got)
	}
	check(r.ID, "switched off", `"started":[],"refused":["off"]`, 0)

	mixed := e.job(t, "")
	e.ran(t, arReq{id: mixed.ID, action: "both"})
	check(mixed.ID, "one off, one on", `"started":["on"],"refused":["off"]`, 1, on)
	if saves := e.entries(t, "record", mixed.ID); len(saves) != 2 || !strings.Contains(saves[1].Diff, `"ran"`) {
		t.Errorf("record entries = %+v, want the action's edit", saves)
	}

	e.mustState(t, "off", true)
	res, err := e.runDirect(t, actionrun.Request{EntityKey: "job", RecordID: uuid.MustParse(r.ID), Action: "off", Versions: []int64{2},
		Actor: e.a.user, Source: pipeline.SourceUser, Causation: outbox.Causation{OriginID: uuid.MustParse(e.entries(t, "action_run", r.ID)[0].Causation), Depth: 1}})
	if err != nil || !slices.Equal(res.Started, []string{"off"}) || len(res.Refused) != 0 {
		t.Fatalf("switched on, for the same cause = %+v, %v", res, err)
	}
	check(r.ID, "switched on again", `"started":["off"],"refused":[]`, 1, off)
}

// The action's save starts the workflow by its own trigger first, so the
// action's start of it is the second for one cause.
//
// covers: runRecordAction 200
func TestActionWhoseSaveAlreadyStartsTheWorkflow(t *testing.T) {
	e := newAREnv(t)
	mustPublishID(t, e.etEnv, "admin-a", "onsave", arWorkflow("record.updated", ""))
	e.actions(t, e.a.id, "job", arDoc(arStart("onsave")))
	r := e.job(t, "")
	e.ran(t, arReq{id: r.ID, action: "onsave"})
	runs := e.entries(t, "action_run", r.ID)
	if n := len(e.starts(t, r.ID)); n != 1 || len(runs) != 1 || !strings.Contains(runs[0].Diff, `"started":[],"refused":["onsave"]`) {
		t.Fatalf("%d starts, action_run = %+v; want 1 and the workflow refused", n, runs)
	}
	if n := len(e.entries(t, "cascade_key", "")); n != 1 {
		t.Errorf("%d cascade_cycle entries, want 1", n)
	}

	// Again for the same cause: now the trigger's start is refused as well,
	// and one entry stands for both.
	res, err := e.runDirect(t, actionrun.Request{EntityKey: "job", RecordID: uuid.MustParse(r.ID), Action: "onsave", Versions: []int64{2},
		Actor: e.a.user, Source: pipeline.SourceUser, Causation: outbox.Causation{OriginID: uuid.MustParse(runs[0].Causation), Depth: 1}})
	if err != nil || !slices.Equal(res.Refused, []string{"onsave"}) || len(res.Started) != 0 {
		t.Fatalf("second run = %+v, %v", res, err)
	}
	if starts, cycles := len(e.starts(t, r.ID)), len(e.entries(t, "cascade_key", "")); starts != 1 || cycles != 2 {
		t.Errorf("%d starts and %d cascade_cycle entries, want 1 and 2, one per save", starts, cycles)
	}
}

// CI-12: an action that starts a workflow that runs the action again (S81's
// step) stops. The cause goes from run to run, as a delivery hands it on.
func TestActionAndWorkflowThatCallEachOtherStop(t *testing.T) {
	e := newAREnv(t)
	r := e.job(t, "")
	mustPublishID(t, e.etEnv, "admin-a", "again", arWorkflow("record.created", ""))
	e.actions(t, e.a.id, "job", arDoc(arStart("again")))
	req := actionrun.Request{EntityKey: "job", RecordID: uuid.MustParse(r.ID), Action: "again", Versions: []int64{1}, Actor: e.a.user, Source: pipeline.SourceUser}
	started := 0
	for ; started < 6; started++ {
		res, err := e.runDirect(t, req)
		if err != nil {
			t.Fatalf("run %d: %v", started+1, err)
		}
		if len(res.Started) == 0 {
			break
		}
		var cause outbox.Causation
		if err := e.super.QueryRow(t.Context(), `SELECT causation_id, causation_depth FROM outbox WHERE tenant_id = $1 AND kind = 'nava.interpreter'
			AND payload->>'record_id' = $2 ORDER BY id DESC LIMIT 1`, e.a.id, r.ID).Scan(&cause.OriginID, &cause.Depth); err != nil {
			t.Fatal(err)
		}
		cause.Depth++
		req.Versions, req.Causation = []int64{res.Version}, cause
	}
	if starts, cycles := len(e.starts(t, r.ID)), len(e.entries(t, "cascade_key", "")); started != 1 || starts != 1 || cycles != 1 {
		t.Errorf("%d runs started the workflow, %d starts and %d cascade_cycle entries; want 1 of each", started, starts, cycles)
	}
}

// An outside user is refused at the door. If a route ever lets them in, a
// field that isn't on their read list is hidden, though no mask names it.
//
// covers: runRecordAction 403
func TestActionOutsideUser(t *testing.T) {
	e := newAREnv(t)
	x := e.addOutsideToken(t)
	e.policy(t, []authz.Rule{acltest.AllowUsers(e.a.admin.PrincipalID, x)}, nil)
	e.setExternalAccess(t, `{"enabled": true, "types": {"job": {"read": ["short_description", "state", "requester", "note"], "write": ["short_description", "note"]}}}`)
	for _, hold := range []string{"", "true", "false"} {
		r := e.mustCreateRec(t, "outside-a", "job", "ar-x"+hold, `{"short_description": "mine"}`)
		version := int64(1)
		if hold != "" {
			version++
			if w := e.patch(t, "admin-a", "job", r.ID, `W/"1"`, `{"data": {"legal_hold": `+hold+`}}`); w.Code != http.StatusOK {
				t.Fatalf("patch = %d %s", w.Code, w.Body)
			}
		}
		e.refused(t, "an outside user", arReq{token: "outside-a", id: r.ID, action: "no_hold", ifMatch: etag1(version)}, http.StatusForbidden, "external_not_allowed")

		req := actionrun.Request{EntityKey: "job", RecordID: uuid.MustParse(r.ID), Action: "no_hold", Versions: []int64{version},
			Actor: identity.Principal{TenantID: e.a.id, PrincipalID: x, Kind: identity.PrincipalKindExternal}, Source: pipeline.SourceUser}
		if _, err := e.runDirect(t, req); !errors.Is(err, actionrun.ErrCriteria) {
			t.Errorf("legal hold %q: %v, want ErrCriteria", hold, err)
		}
		req.Action, req.Inputs = "rename", json.RawMessage(`{"text": "still mine"}`)
		if _, err := e.runDirect(t, req); err != nil {
			t.Errorf("control, an action on listed fields: %v", err)
		}
	}
}

// A new version counts from the next run, and two tenants with one type key
// never share a document.
//
// covers: runRecordAction 200
func TestActionDocumentCache(t *testing.T) {
	e := newAREnv(t)
	set := func(text string) string {
		return `{"format": "nava.actions/v1", "actions": {"go": {` + arNoInputs + `, "edits": [{"set": {"field": "note", "value": "` + text + `"}}]}}}`
	}
	e.actions(t, e.a.id, "job", set("a2"))
	e.actions(t, e.b.id, "job", set("b1"))
	e.actions(t, e.b.id, "job", set("b2")) // tenant A's version number too
	mine := e.job(t, "")
	theirs := e.mustCreateRec(t, "admin-b", "job", "ar-b", `{"short_description": "theirs"}`)
	note := func(id string) (s string) {
		t.Helper()
		if err := e.super.QueryRow(t.Context(), "SELECT data->>'note' FROM records WHERE id = $1", id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	for _, version := range []string{`W/"1"`, `W/"2"`} { // the second from the cache
		e.ran(t, arReq{id: mine.ID, action: "go", ifMatch: version})
		e.ran(t, arReq{token: "admin-b", id: theirs.ID, action: "go", ifMatch: version})
		if a, b := note(mine.ID), note(theirs.ID); a != "a2" || b != "b2" {
			t.Errorf("run at %s: notes %q and %q, want a2 and b2", version, a, b)
		}
	}
	e.actions(t, e.a.id, "job", set("a3"))
	if got := e.ran(t, arReq{id: mine.ID, action: "go", ifMatch: `W/"3"`}); got.DocumentVersion != 3 || note(mine.ID) != "a3" {
		t.Errorf("after a publish: document %d, note %q", got.DocumentVersion, note(mine.ID))
	}
}

// A stored document that no longer parses is a defect, and so is a source
// nothing builds yet.
//
// covers: runRecordAction 500
func TestActionDefectsWriteNothing(t *testing.T) {
	e := newAREnv(t)
	r := e.job(t, "")
	req := actionrun.Request{EntityKey: "job", RecordID: uuid.MustParse(r.ID), Action: "no_hold", Versions: []int64{1}, Actor: e.a.user, Source: pipeline.SourceWorkflow,
		// With a cause, so that only the runner refuses the source: pipeline.Write takes it.
		Causation: outbox.Causation{OriginID: uuid.New(), Depth: 1}}
	if _, err := e.runDirect(t, req); !errors.Is(err, pipeline.ErrInvalidCommand) {
		t.Errorf("source workflow: %v, want ErrInvalidCommand", err)
	}
	e.actions(t, e.a.id, "job", `{"format": "nava.actions/v0", "actions": {}}`)
	e.refused(t, "an unknown format", arReq{id: r.ID, action: "no_hold"}, http.StatusInternalServerError, "internal_error")
}

// abortingTx makes PostgreSQL fail the call numbered at, and so every later one.
type abortingTx struct {
	pgx.Tx
	at, calls int
}

func (f *abortingTx) next(ctx context.Context) {
	if f.calls++; f.calls == f.at {
		_, _ = f.Tx.Exec(ctx, "SELECT 1/0") // the transaction is aborted now
	}
}

func (f *abortingTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	f.next(ctx)
	return f.Tx.Query(ctx, sql, args...)
}

func (f *abortingTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	f.next(ctx)
	return f.Tx.QueryRow(ctx, sql, args...)
}

func (f *abortingTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	f.next(ctx)
	return f.Tx.Exec(ctx, sql, args...)
}

func (f *abortingTx) SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	f.next(ctx)
	return f.Tx.SendBatch(ctx, b)
}

// A database error at any point of a run is that error, never one of the
// refusals or a result, and leaves nothing behind.
func TestActionFailsWithTheDatabase(t *testing.T) {
	e := newAREnv(t)
	mustPublishID(t, e.etEnv, "admin-a", "onsave", arWorkflow("record.updated", ""))
	mustPublishID(t, e.etEnv, "admin-a", "after", arWorkflow("record.created", ""))
	e.actions(t, e.a.id, "job", arDoc(`, "all": {"params": {"type": "object", "additionalProperties": false, "required": ["team", "person"], "properties": {
			"team": {"type": "string", "format": "uuid", "x-nava-ref": "group"}, "person": {"type": "string", "format": "uuid", "x-nava-ref": "principal"}}},
		"criteria": {"in_group_param": {"principal": "person", "group": "team"}},
		"edits": [{"set": {"field": "group", "param": "team"}}],
		"side_effects": [{"start_workflow": {"workflow": "onsave"}}, {"start_workflow": {"workflow": "after"}}]}`))
	team, person := e.addGroup(t, e.a, "/desk", false), uuid.New()
	e.superExec(t, "INSERT INTO principals (tenant_id, id, keycloak_user_id, enabled, synced_at) VALUES ($1, $2, $3, true, now())", e.a.id, person, "kc-"+person.String())
	e.superExec(t, "INSERT INTO group_members (tenant_id, group_id, principal_id) VALUES ($1, $2, $3)", e.a.id, team, person)
	r := e.job(t, "")
	req := actionrun.Request{EntityKey: "job", RecordID: uuid.MustParse(r.ID), Action: "all", Versions: []int64{1}, Actor: e.a.user, Source: pipeline.SourceUser,
		Inputs: json.RawMessage(`{"team": "` + team.String() + `", "person": "` + person.String() + `"}`)}
	before := e.state(t)
	for at := 1; ; at++ {
		tx := &abortingTx{at: at}
		var res actionrun.Result
		err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(inner pgx.Tx) (err error) {
			tx.Tx = inner
			res, err = e.newRunner(entitytypes.Store{}).Run(t.Context(), tx, req) // a new one has no document cached
			return err
		})
		if tx.calls < at { // nothing was left to fail
			if err != nil || !slices.Equal(res.Started, []string{"after"}) || !slices.Equal(res.Refused, []string{"onsave"}) {
				t.Errorf("the run without an error = %+v, %v", res, err)
			}
			if at < 10 {
				t.Errorf("only %d calls were seen", at-1)
			}
			return
		}
		if pg, ok := errors.AsType[*pgconn.PgError](err); !ok || pg.Code != "25P02" || res.Version != 0 {
			t.Errorf("call %d fails: %+v, %v; want PostgreSQL's 25P02 and no result", at, res, err)
		}
		if after := e.state(t); !slices.Equal(before, after) {
			t.Fatalf("call %d fails: rows changed:\nbefore %v\nafter  %v", at, before, after)
		}
	}
}

// failingDefs fails to read the record type.
type failingDefs struct {
	entitytypes.Store
	err error
}

func (f failingDefs) Current(context.Context, pgx.Tx, string) (*metadata.Compiled, int, error) {
	return nil, 0, f.err
}

// A deadlock and a serialization failure outside the save are worth a retry,
// as the pipeline's own are; another database error is not.
func TestActionDeadlockIsRetryable(t *testing.T) {
	e := newAREnv(t)
	r := e.job(t, "")
	req := actionrun.Request{EntityKey: "job", RecordID: uuid.MustParse(r.ID), Action: "no_hold", Versions: []int64{1}, Actor: e.a.user, Source: pipeline.SourceUser}
	for code, want := range map[string]bool{"40P01": true, "40001": true, "57014": false} {
		cause := &pgconn.PgError{Code: code}
		err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error {
			_, err := e.newRunner(failingDefs{err: cause}).Run(t.Context(), tx, req)
			return err
		})
		if !errors.Is(err, cause) || errors.Is(err, pipeline.ErrRetryable) != want {
			t.Errorf("%s: %v, want the cause, retryable %t", code, err, want)
		}
	}
}
