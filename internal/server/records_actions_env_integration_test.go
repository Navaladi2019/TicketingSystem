//go:build integration

package server_test

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/records/actionrun"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline/eventsink"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The environment of records_actions_integration_test.go (TICK-1646).

// arSchema is recSchema with the fields the actions below use.
//
//nolint:gochecknoglobals // read-only schema fixture built once
var arSchema = strings.Replace(recSchema, `"requester": {"type": "string", "format": "uuid"}`,
	`"requester": {"type": "string", "format": "uuid"}, "legal_hold": {"type": "boolean"}, "flag": {"type": "boolean"},
    "cost": {"type": "number"}, "note": {"type": "string"}`, 1)

func arTypeBody(key, prefix string) string {
	return strings.Replace(recTypeBody(key, prefix), recSchema, arSchema, 1)
}

const (
	arNoInputs = `"params": {"type": "object", "additionalProperties": false, "properties": {}}`
	arHold     = `{"field": {"path": "/legal_hold", "op": "eq", "value": true}}`
	arNoHold   = `{"field": {"path": "/legal_hold", "op": "ne", "value": true}}`
	arFlag     = `{"field": {"path": "/flag", "op": "eq", "value": true}}`
)

// arMark is an action without inputs that sets note to "ran" when criteria hold.
func arMark(criteria string) string {
	return `{` + arNoInputs + `, "criteria": ` + criteria + `, "edits": [{"set": {"field": "note", "value": "ran"}}]}`
}

func arDoc(extra string) string {
	return `{"format": "nava.actions/v1", "actions": {
  "rename": {"params": {"type": "object", "additionalProperties": false, "required": ["text"], "properties": {
      "text": {"type": "string", "minLength": 1, "maxLength": 200}, "note": {"type": "string"}, "reason": {"type": "string"}}},
    "edits": [{"set": {"field": "short_description", "param": "text"}}, {"set": {"field": "note", "param": "note"}}]},
  "assign": {"params": {"type": "object", "additionalProperties": false, "required": ["team", "person"], "properties": {
      "team": {"type": "string", "format": "uuid", "x-nava-ref": "group"}, "person": {"type": "string", "format": "uuid", "x-nava-ref": "principal"}}},
    "criteria": {"in_group_param": {"principal": "person", "group": "team"}},
    "edits": [{"set": {"field": "group", "param": "team"}}, {"set": {"field": "assignee", "param": "person"}}]},
  "price": {"params": {"type": "object", "additionalProperties": false, "properties": {"cost": {"type": "number"}}},
    "edits": [{"set": {"field": "note", "value": "priced"}}, {"set": {"field": "cost", "param": "cost"}}]},
  "close": {` + arNoInputs + `, "edits": [{"set": {"field": "state", "value": "closed"}}]},
  "reopen": {` + arNoInputs + `, "edits": [{"set": {"field": "state", "value": "new"}}]},
  "no_hold": ` + arMark(arNoHold) + `,
  "no_hold_not": ` + arMark(`{"not": `+arHold+`}`) + `,
  "no_hold_any": ` + arMark(`{"any": [`+arNoHold+`, `+arFlag+`]}`) + `,
  "flagged": ` + arMark(arFlag) + extra + `}}`
}

// arStart is one action for each workflow, of the same name, that only
// starts it.
func arStart(workflows ...string) string {
	var b strings.Builder
	for _, w := range workflows {
		b.WriteString(`, "` + w + `": {` + arNoInputs + `, "edits": [], "side_effects": [{"start_workflow": {"workflow": "` + w + `"}}]}`)
	}
	return b.String()
}

func arWorkflow(on, when string) string {
	return strings.Replace(wfBody("job", "note"), `"on": "record.created"`, `"on": "`+on+`"`+when, 1)
}

type arEnv struct {
	*etEnv
	runner *actionrun.Runner
	keys   int
}

// newAREnv: types "job" and "chore" in tenant A and "job" in tenant B, every
// seeded person may read and write everything, and "job" of A has arDoc.
func newAREnv(t *testing.T) *arEnv {
	t.Helper()
	e := &arEnv{etEnv: newETEnv(t)}
	for i, tc := range []struct{ token, key, prefix string }{{"admin-a", "job", "JOB"}, {"admin-a", "chore", "CHO"}, {"admin-b", "job", "JOB"}} {
		if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", tc.token, fmt.Sprintf("ar-type-%d", i), arTypeBody(tc.key, tc.prefix)); rec.Code != http.StatusCreated {
			t.Fatalf("seed type = %d: %s", rec.Code, rec.Body)
		}
	}
	e.runner = e.newRunner(entitytypes.Store{})
	e.actions(t, e.a.id, "job", arDoc(""))
	return e
}

// newRunner is a runner that reads record types from defs.
func (e *arEnv) newRunner(defs actionrun.Definitions) *actionrun.Runner {
	acl := authz.ACL{Policies: authz.PolicyStore{}, Definitions: entitytypes.Store{}}
	pipe := pipeline.New(acl, entitytypes.Store{}, eventsink.Sink{}, pipeline.PoolRunner{Pool: e.pool}, pipeline.SystemClock{})
	return actionrun.New(pipe, acl, defs)
}

// actions stores doc as the type's next version, past the publish route.
func (e *arEnv) actions(t *testing.T, tenant uuid.UUID, key, doc string) {
	t.Helper()
	sum := sha256.Sum256([]byte(doc))
	e.noTriggers(t, func() {
		e.superExec(t, `INSERT INTO entity_action_versions (tenant_id, entity_definition_id, version, doc, doc_sha256)
			SELECT d.tenant_id, d.id, 1 + (SELECT count(*) FROM entity_action_versions v WHERE v.tenant_id = d.tenant_id AND v.entity_definition_id = d.id), $3::text::json, $4
			FROM entity_definitions d WHERE d.tenant_id = $1 AND d.key = $2`, tenant, key, doc, sum[:])
	})
}

// masks publishes the open rules of newAREnv with masks.
func (e *arEnv) masks(t *testing.T, masks ...authz.Mask) {
	t.Helper()
	e.policy(t, []authz.Rule{acltest.AllowUsers(e.a.admin.PrincipalID, e.a.user.PrincipalID, e.a.lookalike.PrincipalID)}, masks)
}

func (e *arEnv) policy(t *testing.T, rules []authz.Rule, masks []authz.Mask) {
	t.Helper()
	if err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error {
		_, err := acltest.PublishPolicy(t.Context(), tx, "job", rules, masks)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// hidden masks a field from everyone but lookalike-a's team.
func (e *arEnv) hidden(field string) authz.Mask {
	desk := authz.Subject{Groups: []uuid.UUID{e.a.lookalikeGroup}}
	return authz.Mask{Field: field, Read: desk, Write: desk}
}

func (e *arEnv) job(t *testing.T, more string) recBody {
	t.Helper()
	e.keys++
	return e.mustCreateRec(t, "admin-a", "job", fmt.Sprintf("ar-job-%d", e.keys), `{"short_description": "printer"`+more+`}`)
}

// arReq is a run. Its zero values are user-a, "job", a key of its own and
// W/"1"; "-" leaves the header out.
type arReq struct{ token, entity, id, action, key, ifMatch, body string }

func (e *arEnv) send(t *testing.T, req arReq) *httptest.ResponseRecorder {
	t.Helper()
	e.keys++
	return e.post(t, req, fmt.Sprintf("ar-%d", e.keys))
}

// post is send for a goroutine: the caller gives the key.
func (e *arEnv) post(t *testing.T, req arReq, key string) *httptest.ResponseRecorder {
	t.Helper()
	path := "/api/v1/records/" + cmp.Or(req.entity, "job") + "/" + req.id + "/actions/" + req.action
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(req.body))
	for h, v := range map[string]string{
		"Authorization": "Bearer " + cmp.Or(req.token, "user-a"), "Idempotency-Key": cmp.Or(req.key, key), "If-Match": cmp.Or(req.ifMatch, `W/"1"`),
	} {
		if v != "-" && v != "Bearer -" {
			r.Header.Set(h, v)
		}
	}
	if req.body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

type arResult struct {
	RecordID        string `json:"record_id"`
	Action          string `json:"action"`
	DocumentVersion int    `json:"document_version"`
	Version         int64  `json:"version"`
}

// ran wants a 200 with nothing in it but the result.
func (e *arEnv) ran(t *testing.T, req arReq) arResult {
	t.Helper()
	return wantRan(t, e.send(t, req), req)
}

func wantRan(t *testing.T, w *httptest.ResponseRecorder, req arReq) arResult {
	t.Helper()
	var got arResult
	dec := json.NewDecoder(strings.NewReader(w.Body.String()))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&got); w.Code != http.StatusOK || err != nil {
		t.Fatalf("run %s = %d %s (%v), want 200", req.action, w.Code, w.Body, err)
	}
	if got.RecordID != req.id || got.Action != req.action || w.Header().Get("ETag") != etag1(got.Version) {
		t.Fatalf("run %s = %s, ETag %s", req.action, w.Body, w.Header().Get("ETag"))
	}
	return got
}

// refused wants the problem, with these "pointer rule" entries, and that the
// request left every table as it was, the records' versions included.
func (e *arEnv) refused(t *testing.T, name string, req arReq, status int, code string, entries ...string) *httptest.ResponseRecorder {
	t.Helper()
	before := e.state(t)
	w := e.send(t, req)
	if after := e.state(t); !slices.Equal(before, after) {
		t.Errorf("%s: a refused run changed rows:\nbefore %v\nafter  %v", name, before, after)
	}
	var p etProblem
	if err := json.Unmarshal(w.Body.Bytes(), &p); w.Code != status || err != nil || string(p.Code) != code {
		t.Errorf("%s = %d %s, want %d %s", name, w.Code, w.Body, status, code)
		return w
	}
	var got []string
	for _, f := range p.Errors {
		got = append(got, f.Pointer+" "+f.Rule)
	}
	if !slices.Equal(got, entries) {
		t.Errorf("%s: errors = %q, want %q", name, got, entries)
	}
	return w
}

// state is every table's row count and every record's version.
func (e *arEnv) state(t *testing.T) []string {
	t.Helper()
	var versions string
	if err := e.super.QueryRow(t.Context(), "SELECT coalesce(string_agg(id::text || ':' || version, ' ' ORDER BY id), '') FROM records").Scan(&versions); err != nil {
		t.Fatal(err)
	}
	return append(e.rowCounts(t), versions)
}

// arSame is what a caller can tell two answers apart by: all of it but the
// request id, which a header and "instance" carry.
func arSame(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var p struct {
		Instance string `json:"instance"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	body := w.Body.String()
	if p.Instance != "" {
		body = strings.Replace(body, p.Instance, "ID", 1)
	}
	h := w.Header().Clone()
	h.Del("X-Request-Id")
	return fmt.Sprintf("%d %v %s", w.Code, h, body)
}

type arEntry struct {
	Action, Source, Actor, Causation string
	Before, After                    int64
	Depth                            int
	Truncated                        bool
	Diff                             string
}

// entries is tenant A's audit entries of a subject type, of one subject
// unless id is "".
func (e *arEnv) entries(t *testing.T, subjectType, id string) []arEntry {
	t.Helper()
	rows, err := e.super.Query(t.Context(), `SELECT action, source, coalesce(actor_principal_id::text, ''), coalesce(causation_id::text, ''),
			coalesce(version_before, 0), coalesce(version_after, 0), causation_depth, diff_truncated, coalesce(diff::text, '')
		FROM audit_log WHERE tenant_id = $1 AND subject_type = $2 AND ($3::text = '' OR subject_id::text = $3) ORDER BY version_after`, e.a.id, subjectType, id)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[arEntry])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// starts is the version ids of the workflow starts on a record.
func (e *arEnv) starts(t *testing.T, id string) []string {
	t.Helper()
	rows, err := e.super.Query(t.Context(), `SELECT payload->>'definition_version_id' FROM outbox
		WHERE tenant_id = $1 AND kind = 'nava.interpreter' AND payload->>'record_id' = $2 ORDER BY id`, e.a.id, id)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// data is a job as lookalike-a, who sees every field, reads it.
func (e *arEnv) data(t *testing.T, id string) map[string]any {
	t.Helper()
	w := e.do(t, http.MethodGet, "/api/v1/records/job/"+id, "lookalike-a", "", "")
	var b recBody
	if err := json.Unmarshal(w.Body.Bytes(), &b); w.Code != http.StatusOK || err != nil {
		t.Fatalf("read = %d %s", w.Code, w.Body)
	}
	return b.Data
}

// runDirect is a run below the route.
func (e *arEnv) runDirect(t *testing.T, req actionrun.Request) (res actionrun.Result, err error) {
	t.Helper()
	err = tenancy.InTenantTx(t.Context(), e.pool, req.Actor.TenantID, func(tx pgx.Tx) error {
		res, err = e.runner.Run(t.Context(), tx, req)
		return err
	})
	return res, err
}
