//go:build integration

// TICK-510: the refusals every tenant operation documents (401 without a
// token, 429 over the tenant's limit) through the real handler against a real
// PostgreSQL, asserting that a refused request writes no row anywhere. The
// same requests are then sent with a token and under the limit, and the writes
// succeed, so "nothing written" means the refusal stopped them and not a bad
// body. Helpers are in entitytypes_integration_test.go and
// records_integration_test.go.

package server_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// refusalOp is one tenant operation as a request (PATCH sends If-Match W/"1").
type refusalOp struct {
	id, method, path, body string
	write                  bool
	want                   int // status once the request is allowed
	// header, when set, is sent instead of the default If-Match.
	header func() (name, value string)
}

// refusalOps returns every tenant operation of the bundle against tenant A's
// "ticket" type (newRecEnv) and record id; e gives the principals the access
// operations name.
func refusalOps(e *etEnv, id string) []refusalOp {
	def := fmt.Sprintf(`"definition": {"schema": %s,
  "fixed_columns": {"state": "state", "group": "assignment_group_id", "assignee": "assignee_id", "requester": "requester_id"},
  "states": {"initial": "new", "states": ["new", "closed"], "transitions": [{"from": "new", "to": "closed"}]}}`, recSchema)
	// The draft that is checked and published below: a row and not an operation,
	// because there is one operation of each kind in the list.
	if _, err := e.super.Exec(context.Background(), `INSERT INTO workflow_drafts (tenant_id, key, id, body, base_version, created_by, updated_by)
		VALUES ($1, 'refused_publish', gen_random_uuid(), $2::text::json, 0, $3, $3)`, e.a.id, wfBody("ticket", "short_description"), e.a.admin.PrincipalID); err != nil {
		panic(err)
	}
	run, failed := e.refusedRuns(id)
	return []refusalOp{
		{id: "listEntityTypes", method: http.MethodGet, path: "/api/v1/entity-types", want: http.StatusOK},
		{id: "createEntityType", method: http.MethodPost, path: "/api/v1/entity-types", write: true, want: http.StatusCreated,
			body: `{"key": "refused", "name": "Refused", "number_prefix": "REF", ` + def + `}`},
		{id: "getEntityType", method: http.MethodGet, path: "/api/v1/entity-types/ticket", want: http.StatusOK},
		{id: "publishEntityTypeVersion", method: http.MethodPost, path: "/api/v1/entity-types/ticket/versions", write: true, want: http.StatusCreated,
			body: `{` + def + `}`},
		{id: "getEntityTypeVersion", method: http.MethodGet, path: "/api/v1/entity-types/ticket/versions/1", want: http.StatusOK},
		{id: "createRecord", method: http.MethodPost, path: "/api/v1/records/ticket", write: true, want: http.StatusCreated,
			body: `{"data": {"short_description": "refused"}}`},
		{id: "getRecord", method: http.MethodGet, path: "/api/v1/records/ticket/" + id, want: http.StatusOK},
		{id: "patchRecord", method: http.MethodPatch, path: "/api/v1/records/ticket/" + id, write: true, want: http.StatusOK,
			body: `{"data": {"short_description": "patched"}}`},
		{id: "getRecordHistory", method: http.MethodGet, path: "/api/v1/records/ticket/" + id + "/history", want: http.StatusOK},
		{id: "listRecordDecisions", method: http.MethodGet, path: "/api/v1/records/ticket/" + id + "/decisions", want: http.StatusOK},
		{id: "listAuditEntries", method: http.MethodGet, path: "/api/v1/audit/entries", want: http.StatusOK},
		{id: "getEntityTypeAccess", method: http.MethodGet, path: "/api/v1/entity-types/ticket/access", want: http.StatusOK},
		// A dry run: a POST that writes nothing and takes no key (TICK-1421).
		{id: "evaluateEntityTypeAccess", method: http.MethodPost, path: "/api/v1/entity-types/ticket/access:evaluate", want: http.StatusOK,
			body: `{"document": {"format": 2, "conditions": [], "policies": []}}`},
		{id: "listEntityTypeBackfillFailures", method: http.MethodGet, path: "/api/v1/entity-types/ticket/backfill/failures", want: http.StatusOK},
		// A policy that keeps every seeded principal able to use the type, so
		// the writes after it still succeed.
		{id: "putEntityTypeAccess", method: http.MethodPut, path: "/api/v1/entity-types/ticket/access", write: true, want: http.StatusOK,
			body: `{"rules": [{"id": "refusal-allow", "ops": ["read", "write"], "who": {"users": ["` + e.a.admin.PrincipalID.String() + `", "` +
				e.a.user.PrincipalID.String() + `", "` + e.a.lookalike.PrincipalID.String() + `"]}}]}`},
		// The publish comes first: a read is 200 only once a version exists.
		{id: "putEntityTypeActions", method: http.MethodPut, path: "/api/v1/entity-types/ticket/actions", write: true, header: func() (string, string) { return "If-Match", `W/"0"` },
			want: http.StatusOK, body: `{"format": "nava.actions/v1", "actions": {}}`},
		{id: "getEntityTypeActions", method: http.MethodGet, path: "/api/v1/entity-types/ticket/actions", want: http.StatusOK},
		{id: "getEntityTypeActionsVersion", method: http.MethodGet, path: "/api/v1/entity-types/ticket/actions/versions/1", want: http.StatusOK},
		{id: "explainAccess", method: http.MethodGet, want: http.StatusOK,
			path: "/api/v1/access/explain?entity=ticket&record=" + id + "&user=" + e.a.user.PrincipalID.String()},
		// The publish comes first: the read is 200 only once a version exists.
		{id: "publishWorkflowDefinitionVersion", method: http.MethodPost, path: "/api/v1/workflow-definitions/refused_flow/versions", write: true,
			want: http.StatusCreated, body: wfBody("ticket", "short_description")},
		{id: "getWorkflowDefinition", method: http.MethodGet, path: "/api/v1/workflow-definitions/refused_flow", want: http.StatusOK},
		{id: "listWorkflowDefinitions", method: http.MethodGet, path: "/api/v1/workflow-definitions", want: http.StatusOK},
		{id: "listWorkflowDefinitionVersions", method: http.MethodGet, path: "/api/v1/workflow-definitions/refused_flow/versions", want: http.StatusOK},
		{id: "getWorkflowBoard", method: http.MethodGet, path: "/api/v1/workflow-definitions/refused_flow/board", want: http.StatusOK},
		{id: "getWorkflowDefinitionVersion", method: http.MethodGet, path: "/api/v1/workflow-definitions/refused_flow/versions/1", want: http.StatusOK},
		{id: "putWorkflowDefinitionState", method: http.MethodPut, path: "/api/v1/workflow-definitions/refused_flow/state", write: true,
			want: http.StatusOK, body: `{"enabled": false}`},
		// The save comes first: the read and the discard need its draft.
		{id: "putWorkflowDefinitionDraft", method: http.MethodPut, path: "/api/v1/workflow-definitions/refused_draft/draft", write: true,
			want: http.StatusOK, body: `{"body": {}, "base_version": 0}`, header: func() (string, string) { return "If-None-Match", "*" }},
		{id: "getWorkflowDefinitionDraft", method: http.MethodGet, path: "/api/v1/workflow-definitions/refused_draft/draft", want: http.StatusOK},
		{id: "deleteWorkflowDefinitionDraft", method: http.MethodDelete, path: "/api/v1/workflow-definitions/refused_draft/draft", write: true,
			want: http.StatusNoContent, header: func() (string, string) { return "If-Match", e.draftETag("refused_draft") }},
		{id: "listWorkflowStepTypes", method: http.MethodGet, path: "/api/v1/workflow-step-types", want: http.StatusOK},
		{id: "listRecordRuns", method: http.MethodGet, path: "/api/v1/records/ticket/" + id + "/runs", want: http.StatusOK},
		{id: "getWorkflowRun", method: http.MethodGet, path: "/api/v1/workflow-runs/" + run, want: http.StatusOK},
		{id: "stopWorkflowRun", method: http.MethodPost, path: "/api/v1/workflow-runs/" + run + ":stop", write: true, want: http.StatusOK},
		{id: "retryWorkflowRun", method: http.MethodPost, path: "/api/v1/workflow-runs/" + failed + ":retry", write: true, want: http.StatusOK},
		{id: "listAIRuns", method: http.MethodGet, path: "/api/v1/ai/runs?workflow_id=" + run, want: http.StatusOK},
		{id: "getAIRun", method: http.MethodGet, path: "/api/v1/ai/runs/" + e.refusedAIRun(id), want: http.StatusOK},
		// A check writes nothing and takes no key.
		{id: "checkWorkflowDefinitionDraft", method: http.MethodPost, path: "/api/v1/workflow-definitions/refused_publish/draft:check", want: http.StatusOK},
		{id: "publishWorkflowDefinitionDraft", method: http.MethodPost, path: "/api/v1/workflow-definitions/refused_publish/draft:publish", write: true,
			want: http.StatusCreated, body: `{"include_already_due": false}`, header: func() (string, string) { return "If-Match", e.draftETag("refused_publish") }},
	}
}

// refusedRuns inserts a published workflow, and an open and a failed run of it on
// tenant A's record: rows, because no operation in the list makes either.
func (e *etEnv) refusedRuns(record string) (open, failed string) {
	open, failed = uuid.NewString(), uuid.NewString()
	if _, err := e.super.Exec(context.Background(), `WITH w AS (
    INSERT INTO workflow_definitions (tenant_id, id, key, entity_definition_id, current_version, created_by)
    SELECT $1::uuid, gen_random_uuid(), 'refused_run', id, 1, $2::uuid FROM entity_definitions WHERE tenant_id = $1 AND key = 'ticket'
    RETURNING tenant_id, id, entity_definition_id
), v AS (
    INSERT INTO workflow_definition_versions (tenant_id, id, definition_id, version, body, body_sha256, step_ids, trigger_on, trigger_entity_definition_id, published_by)
    SELECT tenant_id, gen_random_uuid(), id, 1, $3::text::json, sha256(convert_to($3::text, 'UTF8')),
           jsonb_build_object('wait', gen_random_uuid(), 'mark', gen_random_uuid(), 'done', gen_random_uuid()), 'record.created', entity_definition_id, $2::uuid
    FROM w RETURNING tenant_id, id, definition_id, step_ids
), a AS (
    INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, version_after, actor_system, source, content_sha256)
    SELECT tenant_id, gen_random_uuid(), 'config', 'publish', 'workflow_definition', definition_id, 1, 'system', 'system', sha256(''::bytea) FROM v
)
INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, definition_id, definition_version_id, step_id, starter_version_ids, starter_step_ids,
    closed_at, outcome, failure_code, failed_step_id)
SELECT tenant_id, r.id, $5::uuid, 'nava.interpreter', definition_id, v.id, (step_ids->>'wait')::uuid, '{}', '{}',
       r.closed, r.outcome, r.code, CASE WHEN r.code IS NOT NULL THEN (step_ids->>'wait')::uuid END
FROM v, (VALUES ($4::uuid, NULL::timestamptz, NULL, NULL), ($6::uuid, now(), 'failed', 'validation')) r (id, closed, outcome, code)`,
		e.a.id, e.a.admin.PrincipalID, wfBody("ticket", "short_description"), open, record, failed); err != nil {
		panic(err)
	}
	return open, failed
}

// refusedAIRun inserts an AI run of the workflow of refusedRuns on tenant A's
// record, with its model and without the agent it names.
func (e *etEnv) refusedAIRun(record string) string {
	id, model := uuid.NewString(), uuid.NewString()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{sql: "SET session_replication_role = replica"},
		{`INSERT INTO ai_model_config (tenant_id, id, version, role, adapter, installation_model, created_by)
			VALUES ($1, $2, 1, 'refused', 'ai.openai_compatible', 'standard', $3)`, []any{e.a.id, model, e.a.admin.PrincipalID}},
		{`INSERT INTO agent_run (tenant_id, id, run_key, workflow_id, step_id, subject_record_id, agent_key, agent_version, model_config_id, model_config_version, autonomy,
				definition_version_id, starter_version_ids, starter_step_ids, is_retry)
			SELECT $1, $2, 'refused', $4, (v.step_ids->>'wait')::uuid, $3, 'triage', 1, $5, 1, 'suggest', v.id, '{}', '{}', false
			FROM workflow_definition_versions v JOIN workflow_definitions d ON d.tenant_id = v.tenant_id AND d.id = v.definition_id
			WHERE d.tenant_id = $1 AND d.key = 'refused_run'`,
			[]any{e.a.id, id, record, workerguard.WorkflowID(e.a.id, outbox.InterpreterKind, uuid.New()), model}},
		{sql: "RESET session_replication_role"},
	} {
		if _, err := e.super.Exec(context.Background(), q.sql, q.args...); err != nil {
			panic(err)
		}
	}
	return id
}

// draftETag is the ETag of tenant A's draft, read from its row because the API
// may be refusing; one that names no draft when there is none.
func (e *etEnv) draftETag(key string) string {
	var tag string
	if err := e.super.QueryRow(context.Background(), `SELECT '"' || id || '-' || version || '"' FROM workflow_drafts WHERE tenant_id = $1 AND key = $2`, e.a.id, key).Scan(&tag); err != nil {
		return `"no-draft"`
	}
	return tag
}

func (e *etEnv) send(t *testing.T, op refusalOp, token, idemKey string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), op.method, op.path, strings.NewReader(op.body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if op.write {
		req.Header.Set("Idempotency-Key", idemKey)
	}
	switch {
	case op.method == http.MethodPatch:
		req.Header.Set("Content-Type", "application/merge-patch+json")
		req.Header.Set("If-Match", `W/"1"`)
	case op.method == http.MethodPut:
		req.Header.Set("Content-Type", "application/json")
		if op.header == nil {
			req.Header.Set("If-Match", `W/"1"`)
		}
	case op.body != "":
		req.Header.Set("Content-Type", "application/json")
	}
	if op.header != nil {
		req.Header.Set(op.header())
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

// rowCounts is "schema.table=count" for every table of the database, so a
// refused request that wrote anything (a record, an audit row, an outbox
// event, an idempotency key, a counter) shows up as a difference.
func (e *etEnv) rowCounts(t *testing.T) []string {
	t.Helper()
	rows, err := e.super.Query(t.Context(), `SELECT format('%I.%I', schemaname, tablename) FROM pg_tables
		WHERE schemaname NOT IN ('pg_catalog', 'information_schema') ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(tables))
	for _, tb := range tables {
		var n int64
		if err := e.super.QueryRow(t.Context(), "SELECT count(*) FROM "+tb).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", tb, err)
		}
		out = append(out, fmt.Sprintf("%s=%d", tb, n))
	}
	return out
}

// checkRefusals sends every operation refused, checks the status, the code
// and that no row changed, then sends the writes allowed and checks they land.
func checkRefusals(t *testing.T, e *etEnv, status int, code problem.Code, token string, refuse, allow func()) {
	t.Helper()
	r := e.mustCreateRec(t, "user-a", "ticket", "seed", `{"short_description": "seed"}`)
	ops := refusalOps(e, r.ID)
	refuse()
	before := e.rowCounts(t)
	for _, op := range ops {
		rec := e.send(t, op, token, "refused-"+op.id)
		if rec.Code != status {
			t.Errorf("%s %s %s refused = %d, want %d: %s", op.id, op.method, op.path, rec.Code, status, rec.Body)
			continue
		}
		wantProblem(t, rec, status, code)
	}
	if after := e.rowCounts(t); !slices.Equal(before, after) {
		t.Errorf("refused requests changed rows:\nbefore %v\nafter  %v", before, after)
	}
	allow()
	for _, op := range ops {
		if !op.write {
			continue
		}
		if rec := e.send(t, op, "admin-a", "allowed-"+op.id); rec.Code != op.want {
			t.Errorf("%s allowed = %d, want %d (the refused body must be one that succeeds): %s", op.id, rec.Code, op.want, rec.Body)
		}
	}
	if after := e.rowCounts(t); slices.Equal(before, after) {
		t.Error("the allowed writes changed no row; the row snapshot sees nothing")
	}
}

// covers: listEntityTypes 401
// covers: createEntityType 401
// covers: getEntityType 401
// covers: publishEntityTypeVersion 401
// covers: getEntityTypeVersion 401
// covers: createRecord 401
// covers: getRecord 401
// covers: patchRecord 401
// covers: getRecordHistory 401
// covers: listRecordDecisions 401
// covers: listAuditEntries 401
// covers: getEntityTypeAccess 401
// covers: listEntityTypeBackfillFailures 401
// covers: putEntityTypeAccess 401
// covers: putEntityTypeActions 401
// covers: getEntityTypeActions 401
// covers: getEntityTypeActionsVersion 401
// covers: explainAccess 401
// covers: evaluateEntityTypeAccess 401
// covers: publishWorkflowDefinitionVersion 401
// covers: getWorkflowDefinition 401
// covers: listWorkflowDefinitions 401
// covers: listWorkflowDefinitionVersions 401
// covers: getWorkflowDefinitionVersion 401
// covers: getWorkflowBoard 401
// covers: putWorkflowDefinitionDraft 401
// covers: getWorkflowDefinitionDraft 401
// covers: deleteWorkflowDefinitionDraft 401
// covers: putWorkflowDefinitionState 401
// covers: listWorkflowStepTypes 401
// covers: listRecordRuns 401
// covers: getWorkflowRun 401
// covers: stopWorkflowRun 401
// covers: retryWorkflowRun 401
// covers: checkWorkflowDefinitionDraft 401
// covers: publishWorkflowDefinitionDraft 401
// covers: listAIRuns 401
// covers: getAIRun 401
func TestEveryTenantOperationWithoutATokenIs401AndWritesNothing(t *testing.T) {
	e := newRecEnv(t)
	checkRefusals(t, e, http.StatusUnauthorized, problem.InvalidToken, "", func() {}, func() {})
}

// covers: listEntityTypes 429
// covers: createEntityType 429
// covers: getEntityType 429
// covers: publishEntityTypeVersion 429
// covers: getEntityTypeVersion 429
// covers: createRecord 429
// covers: getRecord 429
// covers: patchRecord 429
// covers: getRecordHistory 429
// covers: listRecordDecisions 429
// covers: listAuditEntries 429
// covers: getEntityTypeAccess 429
// covers: listEntityTypeBackfillFailures 429
// covers: putEntityTypeAccess 429
// covers: putEntityTypeActions 429
// covers: getEntityTypeActions 429
// covers: getEntityTypeActionsVersion 429
// covers: explainAccess 429
// covers: evaluateEntityTypeAccess 429
// covers: publishWorkflowDefinitionVersion 429
// covers: getWorkflowDefinition 429
// covers: listWorkflowDefinitions 429
// covers: listWorkflowDefinitionVersions 429
// covers: getWorkflowDefinitionVersion 429
// covers: getWorkflowBoard 429
// covers: putWorkflowDefinitionDraft 429
// covers: getWorkflowDefinitionDraft 429
// covers: deleteWorkflowDefinitionDraft 429
// covers: putWorkflowDefinitionState 429
// covers: listWorkflowStepTypes 429
// covers: listRecordRuns 429
// covers: getWorkflowRun 429
// covers: stopWorkflowRun 429
// covers: retryWorkflowRun 429
// covers: checkWorkflowDefinitionDraft 429
// covers: publishWorkflowDefinitionDraft 429
// covers: listAIRuns 429
// covers: getAIRun 429
func TestEveryTenantOperationOverTheLimitIs429AndWritesNothing(t *testing.T) {
	e := newRecEnv(t)
	checkRefusals(t, e, http.StatusTooManyRequests, problem.RateLimited, "admin-a",
		func() { e.lim.reset(false) }, func() { e.lim.reset(true) })
}

// withoutIdempotencyKeys drops the idempotency_keys count: a 5xx write leaves
// its key in_flight on purpose so the client may retry after the lease
// (internal/platform/idempotency, step 4); that row is not the write.
func withoutIdempotencyKeys(counts []string) []string {
	return slices.DeleteFunc(slices.Clone(counts), func(c string) bool { return strings.HasPrefix(c, "public.idempotency_keys=") })
}

// A database failure mid-request (the pool's queries run in exec mode, so a
// renamed table fails the next statement) is a 500 internal_error, never a
// 404 or a partial write; once the table is back the same request succeeds.
//
// covers: listEntityTypes 500
// covers: createEntityType 500
// covers: getEntityType 500
// covers: publishEntityTypeVersion 500
// covers: getEntityTypeVersion 500
// covers: createRecord 500
// covers: getRecord 500
// covers: patchRecord 500
// covers: getRecordHistory 500
// covers: listRecordDecisions 500
// covers: listAuditEntries 500
// covers: getEntityTypeAccess 500
// covers: listEntityTypeBackfillFailures 500
// covers: putEntityTypeAccess 500
// covers: putEntityTypeActions 500
// covers: getEntityTypeActions 500
// covers: getEntityTypeActionsVersion 500
// covers: explainAccess 500
// covers: evaluateEntityTypeAccess 500
// covers: publishWorkflowDefinitionVersion 500
// covers: getWorkflowDefinition 500
// covers: listWorkflowDefinitions 500
// covers: listWorkflowDefinitionVersions 500
// covers: getWorkflowDefinitionVersion 500
// covers: getWorkflowBoard 500
// covers: putWorkflowDefinitionDraft 500
// covers: getWorkflowDefinitionDraft 500
// covers: deleteWorkflowDefinitionDraft 500
// covers: putWorkflowDefinitionState 500
// covers: listWorkflowStepTypes 500
// covers: listRecordRuns 500
// covers: getWorkflowRun 500
// covers: stopWorkflowRun 500
// covers: retryWorkflowRun 500
// covers: checkWorkflowDefinitionDraft 500
// covers: publishWorkflowDefinitionDraft 500
// covers: listAIRuns 500
// covers: getAIRun 500
func TestEveryTenantOperationOnADatabaseFailureIs500AndWritesNothing(t *testing.T) {
	// The table each operation reads or writes first in its own store;
	// renaming it is a database failure in the middle of the request.
	brokenTable := map[string]string{
		"listEntityTypes":          "entity_definitions",
		"createEntityType":         "entity_definitions",
		"getEntityType":            "entity_definitions",
		"publishEntityTypeVersion": "entity_definition_versions",
		"getEntityTypeVersion":     "entity_definition_versions",
		"createRecord":             "records",
		"getRecord":                "records",
		"patchRecord":              "records",
		"getRecordHistory":         "audit_log",
		"listRecordDecisions":      "audit_log",
		"listAuditEntries":         "audit_log",
		"getEntityTypeAccess":      "acl_versions",
		"putEntityTypeActions":     "entity_action_versions",
		"getEntityTypeActions":     "entity_action_versions",
		"evaluateEntityTypeAccess": "acl_versions",

		"listEntityTypeBackfillFailures": "entity_definitions",
		"putEntityTypeAccess":            "entity_definitions",
		"explainAccess":                  "records",
		"getEntityTypeActionsVersion":    "entity_action_versions",

		"publishWorkflowDefinitionVersion": "workflow_definitions",
		"getWorkflowDefinition":            "workflow_definitions",
		"listWorkflowDefinitions":          "workflow_definitions",
		"listWorkflowDefinitionVersions":   "workflow_definitions",
		"getWorkflowDefinitionVersion":     "workflow_definitions",
		"getWorkflowBoard":                 "workflow_ref",
		"putWorkflowDefinitionState":       "workflow_definitions",
		"putWorkflowDefinitionDraft":       "workflow_drafts",
		"getWorkflowDefinitionDraft":       "workflow_drafts",
		"deleteWorkflowDefinitionDraft":    "workflow_drafts",
		"listWorkflowStepTypes":            "tenant_admin_group",
		"listRecordRuns":                   "workflow_ref",
		"getWorkflowRun":                   "workflow_ref",
		"stopWorkflowRun":                  "workflow_ref",
		"retryWorkflowRun":                 "workflow_ref",
		"checkWorkflowDefinitionDraft":     "workflow_drafts",
		"publishWorkflowDefinitionDraft":   "workflow_drafts",
		"listAIRuns":                       "agent_run",
		"getAIRun":                         "agent_run",
	}
	e := newRecEnv(t)
	r := e.mustCreateRec(t, "user-a", "ticket", "seed", `{"short_description": "seed"}`)
	rename := func(from, to string) {
		t.Helper()
		if _, err := e.super.Exec(t.Context(), "ALTER TABLE "+etIdent(from)+" RENAME TO "+etIdent(to)); err != nil {
			t.Fatalf("rename %s to %s: %v", from, to, err)
		}
	}
	for _, op := range refusalOps(e, r.ID) {
		table := brokenTable[op.id]
		if table == "" {
			t.Fatalf("%s: no table to break", op.id)
		}
		if op.header != nil { // read while its table is there
			name, value := op.header()
			op.header = func() (string, string) { return name, value }
		}
		before := withoutIdempotencyKeys(e.rowCounts(t))
		rename(table, table+"_broken")
		rec := e.send(t, op, "admin-a", "broken-"+op.id)
		rename(table+"_broken", table)
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("%s with %s broken = %d, want 500: %s", op.id, table, rec.Code, rec.Body)
			continue
		}
		wantProblem(t, rec, http.StatusInternalServerError, problem.InternalError)
		if after := withoutIdempotencyKeys(e.rowCounts(t)); !slices.Equal(before, after) {
			t.Errorf("%s: a failed request changed rows:\nbefore %v\nafter  %v", op.id, before, after)
		}
		// A fresh key: the failed one stays in_flight until its lease passes.
		if rec := e.send(t, op, "admin-a", "repaired-"+op.id); rec.Code != op.want {
			t.Errorf("%s after the table is back = %d, want %d: %s", op.id, rec.Code, op.want, rec.Body)
		}
	}
}
