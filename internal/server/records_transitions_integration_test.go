//go:build integration

// TICK-1405 (P8A2-04, ADR-007-A2, ADR-010-A6): GET and POST
// /api/v1/records/{entity}/{id}/transitions against a real PostgreSQL,
// through the real handler, with the default incident rules.

package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
)

// trIncidentBody is the seeded incident template as an entity type body.
func trIncidentBody(t *testing.T, mutate func(*metadata.Definition)) string {
	t.Helper()
	d, err := metadata.Template("incident")
	if err != nil {
		t.Fatal(err)
	}
	if mutate != nil {
		mutate(&d)
	}
	def, err := json.Marshal(map[string]any{"schema": json.RawMessage(bytes.ReplaceAll(d.Schema, []byte(`"x-nava-filterable": true,`), nil)),
		"fixed_columns": d.FixedColumns, "states": d.States})
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf(`{"key": "incident", "name": "Incident", "number_prefix": "INC", "definition": %s}`, def)
}

// newTransitionEnv has the incident type in both tenants with the default
// incident ACL (onboard.DefaultIncidentRules) in tenant A.
func newTransitionEnv(t *testing.T) *etEnv {
	t.Helper()
	e := newETEnv(t)
	for i, tok := range []string{"admin-a", "admin-b"} {
		if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", tok, fmt.Sprintf("tr-type-%d", i), trIncidentBody(t, nil)); rec.Code != http.StatusCreated {
			t.Fatalf("seed incident type = %d: %s", rec.Code, rec.Body)
		}
	}
	e.publishACL(t, e.a.id, "incident", onboard.DefaultIncidentRules(e.a.adminGroup, nil)...)
	e.publishACL(t, e.b.id, "incident", onboard.DefaultIncidentRules(e.b.adminGroup, nil)...)
	return e
}

var transitionKey int //nolint:gochecknoglobals // test-only counter for unique idempotency keys

func (e *etEnv) transition(t *testing.T, token, id, ifMatch, body string) *httptest.ResponseRecorder {
	t.Helper()
	transitionKey++
	return e.transitionKeyed(t, token, id, ifMatch, fmt.Sprintf("tr-%d", transitionKey), body)
}

func (e *etEnv) transitionKeyed(t *testing.T, token, id, ifMatch, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/records/incident/"+id+"/transitions", strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", key)
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

type transitionItem struct{ To, Label string }

func (e *etEnv) listTransitions(t *testing.T, token, id, lang string) []transitionItem {
	t.Helper()
	rec := e.listTransitionsRaw(t, token, id, lang)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET transitions = %d: %s", rec.Code, rec.Body)
	}
	var out []struct {
		To    string `json:"to"`
		Label string `json:"label"`
	}
	dec := json.NewDecoder(bytes.NewReader(rec.Body.Bytes()))
	dec.DisallowUnknownFields() // target states and labels only
	if err := dec.Decode(&out); err != nil {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	items := make([]transitionItem, len(out))
	for i, o := range out {
		items[i] = transitionItem{o.To, o.Label}
	}
	return items
}

func (e *etEnv) listTransitionsRaw(t *testing.T, token, id, lang string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/records/incident/"+id+"/transitions", nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if lang != "" {
		req.Header.Set("Accept-Language", lang)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

// incidentAt creates an incident as token (its requester) and has admin-a
// walk it to state, returning its id and version.
func (e *etEnv) incidentAt(t *testing.T, token, state string) (string, int64) {
	t.Helper()
	r := e.mustCreateRec(t, token, "incident", "inc-"+uuid.NewString(), `{"short_description": "printer"}`)
	version := r.Version
	path := map[string][]string{"new": nil, "in_progress": {"in_progress"}, "resolved": {"in_progress", "resolved"}, "closed": {"in_progress", "resolved", "closed"}}[state]
	for _, st := range path {
		rec := e.patch(t, "admin-a", "incident", r.ID, fmt.Sprintf(`W/"%d"`, version), `{"state": "`+st+`"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("walk to %s = %d: %s", st, rec.Code, rec.Body)
		}
		version++
	}
	return r.ID, version
}

func (e *etEnv) recordVersionAndAudit(t *testing.T, id string) (version int64, audits int) {
	t.Helper()
	if err := e.super.QueryRow(t.Context(), "SELECT version FROM records WHERE tenant_id = $1 AND id = $2", e.a.id, id).Scan(&version); err != nil {
		t.Fatal(err)
	}
	return version, e.auditCount(t, id)
}

func etag1(v int64) string { return fmt.Sprintf(`W/"%d"`, v) }

// Test 1: a requester reopens their own resolved incident; the body holds the
// id, the state and the version and nothing else; any other member is
// unknown_field and writes nothing; PATCH of state needs write.
// covers: transitionRecord 200 400 403
func TestTransitionRequesterReopensOwnResolvedRecord(t *testing.T) {
	e := newTransitionEnv(t)
	id, v := e.incidentAt(t, "user-a", "resolved")

	for _, body := range []string{
		`{"to": "in_progress", "priority": 1}`,
		`{"to": "in_progress", "assignment_group": "` + uuid.NewString() + `"}`,
		`{"to": "in_progress", "data": {}}`,
	} {
		ver, audits := e.recordVersionAndAudit(t, id)
		rec := e.transition(t, "user-a", id, etag1(v), body)
		nfProblem(t, rec, http.StatusBadRequest, "unknown_field")
		if strings.Contains(rec.Body.String(), "priority") || strings.Contains(rec.Body.String(), "assignment_group") {
			t.Errorf("the unknown member is echoed: %s", rec.Body)
		}
		if v2, a2 := e.recordVersionAndAudit(t, id); v2 != ver || a2 != audits {
			t.Errorf("%s: version %d -> %d, audit %d -> %d", body, ver, v2, audits, a2)
		}
	}
	// PATCH of state with no write is 403 (the requester writes only while new).
	if rec := e.patch(t, "user-a", "incident", id, etag1(v), `{"state": "in_progress"}`); rec.Code != http.StatusForbidden {
		t.Errorf("PATCH state without write = %d: %s", rec.Code, rec.Body)
	}

	rec := e.transition(t, "user-a", id, etag1(v), `{"to": "in_progress"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("reopen = %d: %s", rec.Code, rec.Body)
	}
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got["record_id"] != id || got["state"] != "in_progress" || got["version"] != float64(v+1) {
		t.Errorf("body = %s, want {record_id, state in_progress, version %d} only", rec.Body, v+1)
	}
	if rec.Header().Get("ETag") != etag1(v+1) {
		t.Errorf("ETag = %q", rec.Header().Get("ETag"))
	}
	// The write is an ordinary update: a state_change audit entry.
	var n int
	if err := e.super.QueryRow(t.Context(), "SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND subject_id = $2 AND action = 'state_change'", e.a.id, id).Scan(&n); err != nil || n != 3 {
		t.Errorf("state_change entries = %d, %v; want 3 (in_progress, resolved, reopened)", n, err)
	}
}

// Test 2: an edge no rule covers is 403; another requester's record is 404; a
// write holder's PATCH is as before.
// covers: transitionRecord 403 404
func TestTransitionRefusesWhatNoRuleGrants(t *testing.T) {
	e := newTransitionEnv(t)
	id, v := e.incidentAt(t, "user-a", "in_progress")
	// A published edge, but no rule: 403, nothing written.
	ver, audits := e.recordVersionAndAudit(t, id)
	nfProblem(t, e.transition(t, "user-a", id, etag1(v), `{"to": "resolved"}`), http.StatusForbidden, "forbidden")
	// An edge the model does not have: 403 as well, whatever a rule says.
	nfProblem(t, e.transition(t, "user-a", id, etag1(v), `{"to": "closed"}`), http.StatusForbidden, "forbidden")
	nfProblem(t, e.transition(t, "user-a", id, etag1(v), `{"to": "no_such_state"}`), http.StatusForbidden, "forbidden")
	nfProblem(t, e.transition(t, "user-a", id, etag1(v), `{"to": "in_progress"}`), http.StatusForbidden, "forbidden") // staying put
	if v2, a2 := e.recordVersionAndAudit(t, id); v2 != ver || a2 != audits {
		t.Errorf("refused transitions wrote: version %d -> %d, audit %d -> %d", ver, v2, audits, a2)
	}
	// Another requester's record: the lookalike reads nothing of it.
	other := e.transition(t, "lookalike-a", id, etag1(v), `{"to": "cancelled"}`)
	missing := e.transition(t, "lookalike-a", uuid.NewString(), etag1(v), `{"to": "cancelled"}`)
	if other.Code != http.StatusNotFound || other.Body.String() != missing.Body.String() {
		t.Errorf("another requester's record = %d %s, a missing id = %d %s", other.Code, other.Body, missing.Code, missing.Body)
	}
	// The requester cancels their own in-progress incident.
	if rec := e.transition(t, "user-a", id, etag1(v), `{"to": "cancelled"}`); rec.Code != http.StatusOK {
		t.Errorf("cancel = %d: %s", rec.Code, rec.Body)
	}
	// A write holder's PATCH of state is unchanged.
	id2, v2 := e.incidentAt(t, "user-a", "in_progress")
	if rec := e.patch(t, "admin-a", "incident", id2, etag1(v2), `{"state": "resolved"}`); rec.Code != http.StatusOK {
		t.Errorf("admin PATCH = %d: %s", rec.Code, rec.Body)
	}
}

// Test 3: another tenant's record id is the missing id's 404 on every route.
// covers: listRecordTransitions 404
// covers: transitionRecord 404
func TestTransitionsOfAnotherTenantsRecordAreNotFound(t *testing.T) {
	e := newTransitionEnv(t)
	theirs := e.mustCreateRec(t, "admin-b", "incident", "b-1", `{"short_description": "theirs"}`)
	nothing := uuid.NewString()
	for name, call := range map[string]func(id string) *httptest.ResponseRecorder{
		"GET transitions": func(id string) *httptest.ResponseRecorder { return e.listTransitionsRaw(t, "admin-a", id, "") },
		"POST transitions": func(id string) *httptest.ResponseRecorder {
			return e.transition(t, "admin-a", id, `W/"1"`, `{"to": "in_progress"}`)
		},
		"comments": func(id string) *httptest.ResponseRecorder {
			return e.do(t, http.MethodGet, "/api/v1/records/incident/"+id+"/comments", "admin-a", "", "")
		},
		"history": func(id string) *httptest.ResponseRecorder {
			return e.do(t, http.MethodGet, "/api/v1/records/incident/"+id+"/history", "admin-a", "", "")
		},
	} {
		got, want := call(theirs.ID), call(nothing)
		if got.Code != http.StatusNotFound || got.Body.String() != want.Body.String() {
			t.Errorf("%s: another tenant's id = %d %s; a missing id = %d %s", name, got.Code, got.Body, want.Code, want.Body)
		}
	}
}

// Test 4 (ADR-007-A2 test 5): GET lists exactly the moves POST takes, for
// several rule sets, states and callers, including a rule whose target is not
// an edge of the model and one that names a state the model lacks.
// covers: listRecordTransitions 200
// covers: transitionRecord 200 403
func TestTransitionsGetAndPostAgree(t *testing.T) {
	e := newTransitionEnv(t)
	readOnly := authz.Rule{ID: "requester-read", Ops: []string{authz.OpRead}, Who: authz.Subject{Requester: true}}
	// A requester raises an incident while it is new, as in the default.
	raise := authz.Rule{ID: "requester-new", Ops: []string{authz.OpRead, authz.OpWrite}, Who: authz.Subject{Requester: true},
		Where: []authz.Cond{{Column: metadata.ColumnState, Op: authz.CondEq, Values: []string{"new"}}}}
	admins := authz.Rule{ID: "admins", Ops: []string{authz.OpRead, authz.OpWrite}, Who: authz.Subject{Groups: []uuid.UUID{e.a.adminGroup}}}
	when := func(states ...string) []authz.Cond {
		return []authz.Cond{{Column: metadata.ColumnState, Op: authz.CondIn, Values: states}}
	}
	tr := func(id string, where []authz.Cond, to ...string) authz.Rule {
		return authz.Rule{ID: id, Ops: []string{authz.OpTransition}, To: to, Who: authz.Subject{Requester: true}, Where: where}
	}
	ruleSets := map[string][]authz.Rule{
		"default":   onboard.DefaultIncidentRules(e.a.adminGroup, nil),
		"read only": {admins, readOnly, raise},
		"wide": {admins, readOnly, raise, tr("a", when("new", "resolved"), "in_progress", "closed", "cancelled"),
			tr("b", nil, "resolved")}, // no where: every state; the edges still decide
	}
	all := []string{"new", "in_progress", "resolved", "closed", "cancelled"}
	for name, rules := range ruleSets {
		e.publishACL(t, e.a.id, "incident", rules...)
		for _, from := range []string{"new", "in_progress", "resolved"} {
			for _, who := range []string{"user-a", "admin-a"} {
				id, _ := e.incidentAt(t, "user-a", from)
				listed := map[string]bool{}
				for _, it := range e.listTransitions(t, who, id, "") {
					listed[it.To] = true
				}
				for _, to := range all {
					// A fresh record per target: the POST moves it.
					rid, rv := e.incidentAt(t, "user-a", from)
					rec := e.transition(t, who, rid, etag1(rv), `{"to": "`+to+`"}`)
					switch rec.Code {
					case http.StatusOK, http.StatusForbidden:
					default:
						t.Fatalf("%s %s %s -> %s: %d %s", name, who, from, to, rec.Code, rec.Body)
					}
					if took := rec.Code == http.StatusOK; took != listed[to] {
						t.Errorf("%s: %s on a %s record, to %s: GET lists it = %v, POST = %d", name, who, from, to, listed[to], rec.Code)
					}
				}
			}
		}
	}
}

// ADR-010-A6 A6-3 / SEC condition 3: a stored rule naming a state the model
// no longer has grants nothing.
// covers: transitionRecord 403
func TestTransitionRuleToARemovedStateGrantsNothing(t *testing.T) {
	e := newTransitionEnv(t)
	id, v := e.incidentAt(t, "user-a", "new")
	// Written straight into the table: the publish validation would refuse it.
	e.publishACL(t, e.a.id, "incident",
		authz.Rule{ID: "read", Ops: []string{authz.OpRead}, Who: authz.Subject{Requester: true}},
		authz.Rule{ID: "ghost", Ops: []string{authz.OpTransition}, To: []string{"closed", "ghost"}, Who: authz.Subject{Requester: true}})
	nfProblem(t, e.transition(t, "user-a", id, etag1(v), `{"to": "ghost"}`), http.StatusForbidden, "forbidden")
	nfProblem(t, e.transition(t, "user-a", id, etag1(v), `{"to": "closed"}`), http.StatusForbidden, "forbidden") // new -> closed is no edge
	if got := e.listTransitions(t, "user-a", id, ""); len(got) != 0 {
		t.Errorf("listed %v", got)
	}
}

// Test 6 (TA-C3): a transition is the pipeline's update: the event sink and
// the audit entry are those of a PATCH (the sink is the one that writes the
// outbox row a workflow starts from), and the entry carries the client.
// covers: transitionRecord 200
func TestTransitionWritesTheSameOutboxAndAuditAsPatch(t *testing.T) {
	e := newTransitionEnv(t)
	count := func(sql string) (n int) {
		if err := e.super.QueryRow(t.Context(), sql, e.a.id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	id, v := e.incidentAt(t, "user-a", "resolved")
	outbox, audit := count("SELECT count(*) FROM outbox WHERE tenant_id = $1"), count("SELECT count(*) FROM audit_log WHERE tenant_id = $1")
	if rec := e.transition(t, "user-a", id, etag1(v), `{"to": "in_progress"}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	// One audit entry for the update, as a PATCH writes.
	if got := count("SELECT count(*) FROM audit_log WHERE tenant_id = $1") - audit; got != 1 {
		t.Errorf("%d audit entries for one transition", got)
	}
	id2, v2 := e.incidentAt(t, "user-a", "resolved")
	outbox2 := count("SELECT count(*) FROM outbox WHERE tenant_id = $1")
	if rec := e.patch(t, "admin-a", "incident", id2, etag1(v2), `{"state": "in_progress"}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	// The sink is the one a PATCH uses: the same rows for the same change. The
	// start itself is asserted at the pipeline, with a sink that enqueues
	// (TestTransitionCallsTheSinkLikeAnUpdate).
	if patchRows, transitionRows := count("SELECT count(*) FROM outbox WHERE tenant_id = $1")-outbox2, outbox2-outbox; patchRows != transitionRows {
		t.Errorf("outbox rows: PATCH %d, transition %d", patchRows, transitionRows)
	}
}

// Test 7 (TA-C4): the response holds no field values, even when the caller
// can read the record in no state but the old one.
// covers: transitionRecord 200
func TestTransitionResponseHoldsNoRecordBody(t *testing.T) {
	e := newTransitionEnv(t)
	id, v := e.incidentAt(t, "user-a", "resolved")
	e.publishACL(t, e.a.id, "incident",
		authz.Rule{ID: "admins", Ops: []string{authz.OpRead, authz.OpWrite}, Who: authz.Subject{Groups: []uuid.UUID{e.a.adminGroup}}},
		authz.Rule{ID: "see-resolved", Ops: []string{authz.OpRead}, Who: authz.Subject{Requester: true},
			Where: []authz.Cond{{Column: metadata.ColumnState, Op: authz.CondIn, Values: []string{"resolved"}}}},
		authz.Rule{ID: "reopen", Ops: []string{authz.OpTransition}, To: []string{"in_progress"}, Who: authz.Subject{Requester: true},
			Where: []authz.Cond{{Column: metadata.ColumnState, Op: authz.CondIn, Values: []string{"resolved"}}}})
	rec := e.transition(t, "user-a", id, etag1(v), `{"to": "in_progress"}`)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "printer") || strings.Contains(rec.Body.String(), "short_description") {
		t.Fatalf("reopen = %d: %s", rec.Code, rec.Body)
	}
	// The caller no longer reads it: the same 404 as a missing record.
	if got := e.listTransitionsRaw(t, "user-a", id, ""); got.Code != http.StatusNotFound {
		t.Errorf("GET after the move = %d", got.Code)
	}
}

// Test 8: a comment and the move are one transaction. A comment alone is
// public; a failure after its insert leaves neither.
// covers: transitionRecord 200 422 500
func TestTransitionCommentIsPublicAndAtomic(t *testing.T) {
	e := newTransitionEnv(t)
	id, v := e.incidentAt(t, "user-a", "resolved")
	comments := func() (n int) {
		if err := e.super.QueryRow(t.Context(), "SELECT count(*) FROM comments WHERE tenant_id = $1 AND record_id = $2 AND visibility = 'public'", e.a.id, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// An invalid comment refuses the whole request.
	if rec := e.transition(t, "user-a", id, etag1(v), `{"to": "in_progress", "comment": ""}`); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"/comment"`) {
		t.Errorf("empty comment = %d: %s (want 422 at /comment)", rec.Code, rec.Body)
	}
	// A forbidden move writes no comment.
	if rec := e.transition(t, "user-a", id, etag1(v), `{"to": "closed", "comment": "x"}`); rec.Code != http.StatusForbidden || comments() != 0 {
		t.Errorf("forbidden move with a comment = %d, comments %d", rec.Code, comments())
	}
	// A failure after the comment insert (the record UPDATE) leaves neither.
	fn := "tick1405_fail_records"
	for _, sql := range []string{
		`CREATE OR REPLACE FUNCTION ` + fn + `() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected'; END $$`,
		`CREATE TRIGGER ` + fn + ` BEFORE UPDATE ON records FOR EACH ROW EXECUTE FUNCTION ` + fn + `()`,
	} {
		if _, err := e.super.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	rec := e.transition(t, "user-a", id, etag1(v), `{"to": "in_progress", "comment": "please reopen"}`)
	if _, err := e.super.Exec(t.Context(), `DROP TRIGGER `+fn+` ON records`); err != nil {
		t.Fatal(err)
	}
	if rec.Code < 500 || comments() != 0 {
		t.Errorf("injected failure = %d, comments %d: want a 5xx and no comment", rec.Code, comments())
	}
	if ver, _ := e.recordVersionAndAudit(t, id); ver != v {
		t.Errorf("version %d, want %d", ver, v)
	}
	// And the happy path: one public comment and the move.
	rec = e.transition(t, "user-a", id, etag1(v), `{"to": "in_progress", "comment": "please reopen"}`)
	if rec.Code != http.StatusOK || comments() != 1 {
		t.Errorf("reopen with a comment = %d, comments %d: %s", rec.Code, comments(), rec.Body)
	}
	// visibility is not the body's to set.
	id2, v2 := e.incidentAt(t, "user-a", "resolved")
	nfProblem(t, e.transition(t, "user-a", id2, etag1(v2), `{"to": "in_progress", "comment": "x", "visibility": "internal"}`), http.StatusBadRequest, "unknown_field")
}

// Test 8 of the issue: replay, 428 and 412.
// covers: transitionRecord 200 412 428
func TestTransitionIdempotencyAndIfMatch(t *testing.T) {
	e := newTransitionEnv(t)
	id, v := e.incidentAt(t, "user-a", "resolved")
	nfProblem(t, e.transition(t, "user-a", id, "", `{"to": "in_progress"}`), http.StatusPreconditionRequired, "if_match_required")
	stale := e.transition(t, "user-a", id, etag1(v-1), `{"to": "in_progress"}`)
	nfProblem(t, stale, http.StatusPreconditionFailed, "version_conflict")
	if stale.Header().Get("ETag") != etag1(v) {
		t.Errorf("412 ETag = %q", stale.Header().Get("ETag"))
	}
	first := e.transitionKeyed(t, "user-a", id, etag1(v), "replay-1", `{"to": "in_progress", "comment": "once"}`)
	again := e.transitionKeyed(t, "user-a", id, etag1(v), "replay-1", `{"to": "in_progress", "comment": "once"}`)
	if first.Code != http.StatusOK || again.Code != http.StatusOK || first.Body.String() != again.Body.String() {
		t.Fatalf("first %d %s, replay %d %s", first.Code, first.Body, again.Code, again.Body)
	}
	if ver, _ := e.recordVersionAndAudit(t, id); ver != v+1 {
		t.Errorf("version %d after a replay, want %d", ver, v+1)
	}
	var n int
	if err := e.super.QueryRow(t.Context(), "SELECT count(*) FROM comments WHERE tenant_id = $1 AND record_id = $2", e.a.id, id).Scan(&n); err != nil || n != 1 {
		t.Errorf("comments = %d, %v; want 1", n, err)
	}
}

// Test 10: the label follows Accept-Language; markup is returned unchanged.
// covers: listRecordTransitions 200
func TestTransitionLabelsFollowAcceptLanguage(t *testing.T) {
	e := newETEnv(t)
	const markup = `<img src=x onerror=alert(1)>`
	body := trIncidentBody(t, func(d *metadata.Definition) {
		for i, tr := range d.States.Transitions {
			switch {
			case tr.From == "resolved" && tr.To == "in_progress":
				d.States.Transitions[i].Label = map[string]string{"en": "Reopen", "fr": "Rouvrir", "de-CH": "Wieder öffnen"}
			case tr.From == "new" && tr.To == "cancelled":
				d.States.Transitions[i].Label = map[string]string{"en": markup}
			case tr.From == "in_progress" && tr.To == "cancelled":
				d.States.Transitions[i].Label = nil // no label: the state's name
			}
		}
	})
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "lbl-1", body); rec.Code != http.StatusCreated {
		t.Fatalf("seed = %d: %s", rec.Code, rec.Body)
	}
	e.publishACL(t, e.a.id, "incident", onboard.DefaultIncidentRules(e.a.adminGroup, nil)...)
	resolved, _ := e.incidentAt(t, "user-a", "resolved")
	label := func(lang, id string) string {
		for _, it := range e.listTransitions(t, "user-a", id, lang) {
			if it.To != "closed" {
				return it.Label
			}
		}
		t.Fatalf("no move listed for %s", lang)
		return ""
	}
	for lang, want := range map[string]string{"": "Reopen", "en": "Reopen", "fr": "Rouvrir", "fr-CA": "Rouvrir", "FR-ca": "Rouvrir",
		"de-CH": "Wieder öffnen", "de-AT": "Reopen", "xx": "Reopen", "ja, fr;q=0.5": "Rouvrir", "fr;q=0.2, de-CH;q=0.9": "Wieder öffnen"} {
		if got := label(lang, resolved); got != want {
			t.Errorf("Accept-Language %q: label %q, want %q", lang, got, want)
		}
	}
	fresh, _ := e.incidentAt(t, "user-a", "new")
	rec := e.listTransitionsRaw(t, "user-a", fresh, "fr")
	var raw []map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil || len(raw) != 1 || raw[0]["label"] != markup {
		t.Errorf("markup label decoded as %v, %v", raw, err)
	}
	// No label at all: the state's name.
	prog, _ := e.incidentAt(t, "user-a", "in_progress")
	if items := e.listTransitions(t, "user-a", prog, "fr"); len(items) != 1 || items[0] != (transitionItem{"cancelled", "cancelled"}) {
		t.Errorf("no label = %v", items)
	}
}

// Test 9, CI-E: the client gate fronts both routes.
// covers: listRecordTransitions 403
// covers: transitionRecord 403
func TestClientGateFrontsTheTransitionsRoutes(t *testing.T) {
	e := newGateEnv(t)
	const path = "/api/v1/records/incident/00000000-0000-4000-8000-000000000001/transitions"
	for _, token := range []string{"never-a", "bonly-a", "retired-a", "noclient-a"} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			e.lim.reset(true)
			rec := e.do(t, method, path, token, gateOrigin)
			nfProblem(t, rec, 403, "client_not_enabled")
			if n := len(e.lim.calls()); n != 0 {
				t.Errorf("%s %s: %d limiter tokens for a refused request", token, method, n)
			}
		}
	}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		rec := e.do(t, method, path, "host-a", "https://evil.example")
		nfProblem(t, rec, 403, "origin_not_allowed")
		if rec.Header().Get("Access-Control-Allow-Origin") != "https://evil.example" {
			t.Errorf("%s: 403 without CORS headers", method)
		}
	}
}

// A request with no token is 401 on both routes.
// covers: listRecordTransitions 401
// covers: transitionRecord 401
func TestTransitionsNeedAToken(t *testing.T) {
	e := newTransitionEnv(t)
	id, v := e.incidentAt(t, "user-a", "resolved")
	nfProblem(t, e.listTransitionsRaw(t, "", id, ""), http.StatusUnauthorized, "invalid_token")
	nfProblem(t, e.transition(t, "", id, etag1(v), `{"to": "in_progress"}`), http.StatusUnauthorized, "invalid_token")
	if ver, _ := e.recordVersionAndAudit(t, id); ver != v {
		t.Errorf("version %d, want %d", ver, v)
	}
}

// Scenario 12: a tenant whose incident model predates "cancelled" keeps what
// it has. (a) With an ACL, the reconcile counts it Unchanged and stores
// nothing. (b) Without one, it publishes the default without the Cancel rule,
// whose target the model lacks, instead of failing and leaving the tenant with
// no ACL.
func TestReconcileDefaultACLOnATenantWithTheOldIncidentModel(t *testing.T) {
	e := newETEnv(t)
	e.noTestACL = true
	oldModel := func(d *metadata.Definition) {
		d.Schema = bytes.ReplaceAll(d.Schema, []byte(`, "cancelled"]`), []byte(`]`))
		d.States.States = slices.DeleteFunc(slices.Clone(d.States.States), func(s string) bool { return s == "cancelled" })
		d.States.Transitions = slices.DeleteFunc(slices.Clone(d.States.Transitions), func(tr metadata.Transition) bool { return tr.To == "cancelled" })
	}
	for i, tok := range []string{"admin-a", "admin-b"} {
		if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", tok, fmt.Sprintf("old-model-%d", i), trIncidentBody(t, oldModel)); rec.Code != http.StatusCreated {
			t.Fatalf("seed the four-state incident type = %d: %s", rec.Code, rec.Body)
		}
	}
	rules := func(tenant uuid.UUID) (n int, text string) {
		if err := e.super.QueryRow(t.Context(), "SELECT count(*), coalesce(max(rules::text), '') FROM acl_versions WHERE tenant_id = $1", tenant).Scan(&n, &text); err != nil {
			t.Fatal(err)
		}
		return n, text
	}
	pub := onboard.ACLStore{Pool: e.pool}
	log := slog.New(slog.DiscardHandler)

	// (a) A tenant with an ACL, including a rule naming a state the model lacks.
	e.publishACL(t, e.a.id, "incident",
		authz.Rule{ID: "own", Ops: []string{authz.OpRead}, Who: authz.Subject{Requester: true}})
	_, before := rules(e.a.id)
	sum, err := onboard.ReconcileDefaultACLs(t.Context(), pub, log, []uuid.UUID{e.a.id})
	if err != nil || sum != (onboard.ACLReconcileSummary{Unchanged: 1}) {
		t.Fatalf("with an ACL: %+v, %v; want one Unchanged", sum, err)
	}
	if n, after := rules(e.a.id); n != 1 || after != before {
		t.Errorf("with an ACL: %d versions, rules changed: %s -> %s", n, before, after)
	}

	// (b) A tenant with none.
	sum, err = onboard.ReconcileDefaultACLs(t.Context(), pub, log, []uuid.UUID{e.b.id})
	if err != nil || sum != (onboard.ACLReconcileSummary{Published: 1}) {
		t.Fatalf("without an ACL: %+v, %v; want one Published", sum, err)
	}
	n, text := rules(e.b.id)
	if n != 1 || !strings.Contains(text, "default_requester_reopen") || strings.Contains(text, "cancel") {
		t.Errorf("without an ACL: %d versions, rules %s; want the default with Reopen and no Cancel rule", n, text)
	}
}
