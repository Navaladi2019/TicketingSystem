//go:build integration

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// S21d T2b (TICK-1218; ADR-006-A3 A3-3, A3-5 step 1; PLAN-007-A3 D-7A3-6):
// an operator promotes or demotes a flagged field through an audited request.
// One transaction assigns the slot (or sets demoting), writes the
// field_index.promote (.demote) outbox row and one tenant_limits-class audit
// entry; a refused request writes nothing.

// fiAssetSchema has five flagged fields (the default per-type flag limit):
// three num, one bool and one array of strings, and an unflagged string.
const fiAssetSchema = `{"$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object",
  "additionalProperties": false, "required": ["state"],
  "properties": {
    "state": {"type": "string", "enum": ["new", "closed"], "default": "new"},
    "n1": {"type": "number", "x-nava-filterable": true},
    "n2": {"type": "integer", "x-nava-filterable": true},
    "n3": {"type": "number", "x-nava-filterable": true},
    "b1": {"type": "boolean", "x-nava-filterable": true},
    "tags": {"type": "array", "items": {"type": "string"}, "x-nava-filterable": true},
    "note": {"type": "string"}
  }}`

// fiSlotsSchema has one field per slot: 2 num, 2 text, 1 ts.
const fiSlotsSchema = `{"$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object",
  "additionalProperties": false, "required": ["state"],
  "properties": {
    "state": {"type": "string", "enum": ["new", "closed"], "default": "new"},
    "n1": {"type": "number", "x-nava-filterable": true},
    "n2": {"type": "number", "x-nava-filterable": true},
    "t1": {"type": "string", "x-nava-filterable": true},
    "t2": {"type": "string", "enum": ["a", "b"], "x-nava-filterable": true},
    "d1": {"type": "string", "format": "date-time", "x-nava-filterable": true}
  }}`

// fiCreateType creates entity type key in tenant with schema as version 1,
// through the store on nava_app (so publish registers the flagged fields),
// and marks every registry row ready, as a finished backfill would.
func fiCreateType(t *testing.T, v *idEnv, tenant uuid.UUID, key, prefix, schema string) {
	t.Helper()
	var d metadata.Definition
	raw := fmt.Sprintf(`{"key": %q, "number_prefix": %q, "schema": %s, %s}`, key, prefix, schema, etDefTail)
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		t.Fatal(err)
	}
	by := v.e.a.admin.PrincipalID
	if tenant == v.e.b.id {
		by = v.e.b.admin.PrincipalID
	}
	if err := tenancy.InTenantTx(t.Context(), v.e.pool, tenant, func(tx pgx.Tx) error {
		_, err := entitytypes.Store{}.Create(t.Context(), tx, tenant, entitytypes.NewInput{Name: key, PublishedBy: by, Definition: d})
		return err
	}); err != nil {
		t.Fatalf("create %s: %v", key, err)
	}
	if _, err := v.e.super.Exec(t.Context(), `UPDATE record_index_fields SET state = 'ready', progress = 100
		WHERE tenant_id = $1 AND state = 'backfilling'`, tenant); err != nil {
		t.Fatal(err)
	}
}

func fiPath(tenant uuid.UUID, typ, field, op string) string {
	return "/api/v1/operator/tenants/" + tenant.String() + "/entity-types/" + typ + "/fields/" + field + "/" + op
}

func fiBody(reason string) string { return fmt.Sprintf(`{"reason": %q}`, reason) }

// fiRow is a registry row as the database holds it.
type fiRow struct {
	ID             uuid.UUID
	State, Storage string
	Slot           *int
}

func fiRegistry(t *testing.T, v *idEnv, tenant uuid.UUID, typ, field string) fiRow {
	t.Helper()
	var r fiRow
	if err := v.e.super.QueryRow(t.Context(), `SELECT f.id, f.state, f.storage, f.slot FROM record_index_fields f
		JOIN entity_definitions d ON d.tenant_id = f.tenant_id AND d.id = f.entity_definition_id
		WHERE f.tenant_id = $1 AND d.key = $2 AND f.field_key = $3`, tenant, typ, field).Scan(&r.ID, &r.State, &r.Storage, &r.Slot); err != nil {
		t.Fatalf("registry row %s.%s: %v", typ, field, err)
	}
	return r
}

// fiWrites counts tenant's promote/demote outbox rows, its tenant_limits
// audit entries and its slotted registry rows.
func fiWrites(t *testing.T, v *idEnv, tenant uuid.UUID) string {
	t.Helper()
	return fmt.Sprintf("outbox %d, audit %d, slots %d",
		v.count(t, `SELECT count(*) FROM outbox WHERE tenant_id = $1 AND kind IN ('field_index.promote', 'field_index.demote')`, tenant),
		v.count(t, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND subject_type = 'tenant_limits'`, tenant),
		v.count(t, `SELECT count(*) FROM record_index_fields WHERE tenant_id = $1 AND slot IS NOT NULL`, tenant))
}

type fiAssignment struct {
	Field     string `json:"field"`
	ValueType string `json:"value_type"`
	State     string `json:"state"`
	Storage   string `json:"storage"`
	Slot      *int   `json:"slot"`
}

func fiDecode(t *testing.T, body string) fiAssignment {
	t.Helper()
	var a fiAssignment
	if err := json.Unmarshal([]byte(body), &a); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return a
}

// fiPromoted marks a promoting field as the T4 workflow leaves it: reading
// from its slot, ready.
func fiPromoted(t *testing.T, v *idEnv, tenant uuid.UUID, typ, field string) {
	t.Helper()
	r := fiRegistry(t, v, tenant, typ, field)
	if _, err := v.e.super.Exec(t.Context(), `UPDATE record_index_fields SET storage = 'slot', state = 'ready' WHERE id = $1`, r.ID); err != nil {
		t.Fatal(err)
	}
}

// covers: promoteField 202
//
// Scenario 1: the first num field takes slot 1, state promoting; one outbox
// row field_index.promote {tenant_id, field_id} and one audit entry, the
// operator as actor and the reason in the diff. Scenario 2: the second num
// takes slot 2, a third is 422 index_quota_exceeded and writes nothing.
func TestPromoteFieldAssignsTheLowestFreeSlot(t *testing.T) {
	v := newIDEnv(t, nil)
	a := v.e.a.id
	fiCreateType(t, v, a, "asset", "AST", fiAssetSchema)
	op := v.operatorToken(t)

	rec := v.call(t, http.MethodPost, fiPath(a, "asset", "n1", "promote"), op, "p-n1", fiBody("slow-list p95 410 ms (A1-4)"))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("promote n1 = %d %s, want 202", rec.Code, rec.Body)
	}
	got := fiDecode(t, rec.Body.String())
	if got.Field != "n1" || got.ValueType != "num" || got.State != "promoting" || got.Storage != "side" || got.Slot == nil || *got.Slot != 1 {
		t.Errorf("202 body = %+v, want n1 num promoting side slot 1", got)
	}
	n1 := fiRegistry(t, v, a, "asset", "n1")
	if n1.State != "promoting" || n1.Storage != "side" || n1.Slot == nil || *n1.Slot != 1 {
		t.Errorf("registry n1 = %+v, want promoting, side, slot 1", n1)
	}
	if w := fiWrites(t, v, a); w != "outbox 1, audit 1, slots 1" {
		t.Errorf("writes = %s, want outbox 1, audit 1, slots 1", w)
	}
	var payload string
	var seq int64
	if err := v.e.super.QueryRow(t.Context(), `SELECT payload::text, target_seq FROM outbox WHERE tenant_id = $1 AND kind = 'field_index.promote'`, a).
		Scan(&payload, &seq); err != nil {
		t.Fatal(err)
	}
	var p map[string]string
	if err := json.Unmarshal([]byte(payload), &p); err != nil || len(p) != 2 || p["tenant_id"] != a.String() || p["field_id"] != n1.ID.String() || seq != 1 {
		t.Errorf("outbox row payload %s target_seq %d, want {tenant_id, field_id} and 1", payload, seq)
	}
	var domain, action, actor, source, diff string
	var def uuid.UUID
	if err := v.e.super.QueryRow(t.Context(), `SELECT domain, action, actor_system, source, diff::text, entity_definition_id
		FROM audit_log WHERE tenant_id = $1 AND subject_type = 'tenant_limits' AND subject_id = $1`, a).
		Scan(&domain, &action, &actor, &source, &diff, &def); err != nil {
		t.Fatal(err)
	}
	if domain != "config" || action != "update" || source != "system" || actor != "operator:"+operatorSub ||
		!strings.Contains(diff, "slow-list p95 410 ms") || !strings.Contains(diff, `"promoting"`) || !strings.Contains(diff, "promote") {
		t.Errorf("audit entry = %s %s actor %q source %s diff %s", domain, action, actor, source, diff)
	}

	rec = v.call(t, http.MethodPost, fiPath(a, "asset", "n2", "promote"), op, "p-n2", fiBody("second"))
	if rec.Code != http.StatusAccepted || fiDecode(t, rec.Body.String()).Slot == nil || *fiDecode(t, rec.Body.String()).Slot != 2 {
		t.Fatalf("promote n2 = %d %s, want 202 on slot 2", rec.Code, rec.Body)
	}
	wantStatus(t, v.call(t, http.MethodPost, fiPath(a, "asset", "n3", "promote"), op, "p-n3", fiBody("third")),
		http.StatusUnprocessableEntity, problem.IndexQuotaExceeded)
	if r := fiRegistry(t, v, a, "asset", "n3"); r.State != "ready" || r.Slot != nil {
		t.Errorf("n3 after 422 = %+v, want ready with no slot", r)
	}
	if w := fiWrites(t, v, a); w != "outbox 2, audit 2, slots 2" {
		t.Errorf("writes after the 422 = %s, want outbox 2, audit 2, slots 2", w)
	}
}

// covers: promoteField 422
//
// Scenario 3: with 10 promoted fields in the tenant, an 11th (on a type with
// a free slot) is 422 index_quota_exceeded and writes nothing. Scenario 4
// (422 half): a bool field and an array field are 422 field_not_promotable.
func TestPromoteFieldTenantQuotaAndNotPromotable(t *testing.T) {
	v := newIDEnv(t, nil)
	a := v.e.a.id
	for i, key := range []string{"q1", "q2", "q3"} {
		fiCreateType(t, v, a, key, fmt.Sprintf("QA%c", 'A'+i), fiSlotsSchema)
	}
	fiCreateType(t, v, a, "asset", "AST", fiAssetSchema)
	op := v.operatorToken(t)
	n := 0
	for _, typ := range []string{"q1", "q2"} {
		for _, f := range []string{"n1", "n2", "t1", "t2", "d1"} {
			n++
			if rec := v.call(t, http.MethodPost, fiPath(a, typ, f, "promote"), op, fmt.Sprintf("k%d", n), fiBody("fill")); rec.Code != http.StatusAccepted {
				t.Fatalf("promote %s.%s = %d %s", typ, f, rec.Code, rec.Body)
			}
		}
	}
	before := fiWrites(t, v, a)
	if before != "outbox 10, audit 10, slots 10" {
		t.Fatalf("writes after 10 = %s", before)
	}
	wantStatus(t, v.call(t, http.MethodPost, fiPath(a, "q3", "n1", "promote"), op, "k11", fiBody("eleventh")),
		http.StatusUnprocessableEntity, problem.IndexQuotaExceeded)
	for _, f := range []string{"b1", "tags"} {
		wantStatus(t, v.call(t, http.MethodPost, fiPath(a, "asset", f, "promote"), op, "np-"+f, fiBody("x")),
			http.StatusUnprocessableEntity, problem.FieldNotPromotable)
	}
	if after := fiWrites(t, v, a); after != before {
		t.Errorf("writes after the refusals = %s, want %s", after, before)
	}
}

// covers: promoteField 400 409
// covers: demoteField 400
//
// Scenario 4 (400, 409 halves): an unflagged field is 400
// field_not_filterable; a field already promoting is 409 field_index_busy.
// Scenario 5: a missing, blank or over-long reason, or no body, is 400
// validation_failed. Nothing is written by any of them.
func TestPromoteFieldRefusalsWriteNothing(t *testing.T) {
	v := newIDEnv(t, nil)
	a := v.e.a.id
	fiCreateType(t, v, a, "asset", "AST", fiAssetSchema)
	op := v.operatorToken(t)
	if rec := v.call(t, http.MethodPost, fiPath(a, "asset", "n1", "promote"), op, "first", fiBody("x")); rec.Code != http.StatusAccepted {
		t.Fatalf("promote n1 = %d %s", rec.Code, rec.Body)
	}
	before := fiWrites(t, v, a)

	wantStatus(t, v.call(t, http.MethodPost, fiPath(a, "asset", "note", "promote"), op, "unflagged", fiBody("x")),
		http.StatusBadRequest, problem.FieldNotFilterable)
	wantStatus(t, v.call(t, http.MethodPost, fiPath(a, "asset", "note", "demote"), op, "unflagged-d", fiBody("x")),
		http.StatusBadRequest, problem.FieldNotFilterable)
	wantStatus(t, v.call(t, http.MethodPost, fiPath(a, "asset", "n1", "promote"), op, "busy", fiBody("again")),
		http.StatusConflict, problem.FieldIndexBusy)
	for name, body := range map[string]string{
		"no reason":     `{}`,
		"blank reason":  fiBody("   "),
		"long reason":   fiBody(strings.Repeat("r", 501)),
		"reason number": `{"reason": 5}`,
		"no body":       "",
	} {
		for _, opName := range []string{"promote", "demote"} {
			rec := v.call(t, http.MethodPost, fiPath(a, "asset", "n2", opName), op, "bad-"+opName+"-"+name, body)
			if rec.Code != http.StatusBadRequest || problemCode(rec) != problem.ValidationFailed {
				t.Errorf("%s %s = %d %s, want 400 validation_failed", opName, name, rec.Code, rec.Body)
			}
		}
	}
	if after := fiWrites(t, v, a); after != before {
		t.Errorf("writes after the refusals = %s, want %s", after, before)
	}
	if r := fiRegistry(t, v, a, "asset", "n2"); r.State != "ready" || r.Slot != nil {
		t.Errorf("n2 = %+v, want ready with no slot", r)
	}
}

// Scenario 6: a replay with the same Idempotency-Key answers the same 202
// and writes once; the same key with another reason, or on demote, is 409
// idempotency_key_reuse.
//
// covers: promoteField 409
func TestPromoteFieldReplayWritesOnce(t *testing.T) {
	v := newIDEnv(t, nil)
	a := v.e.a.id
	fiCreateType(t, v, a, "asset", "AST", fiAssetSchema)
	op := v.operatorToken(t)
	path := fiPath(a, "asset", "n1", "promote")
	first := v.call(t, http.MethodPost, path, op, "same", fiBody("measured"))
	if first.Code != http.StatusAccepted {
		t.Fatalf("first = %d %s", first.Code, first.Body)
	}
	again := v.call(t, http.MethodPost, path, op, "same", fiBody("measured"))
	if again.Code != http.StatusAccepted || again.Body.String() != first.Body.String() {
		t.Errorf("replay = %d %s, want the same 202 %s", again.Code, again.Body, first.Body)
	}
	if w := fiWrites(t, v, a); w != "outbox 1, audit 1, slots 1" {
		t.Errorf("writes after the replay = %s, want outbox 1, audit 1, slots 1", w)
	}
	wantStatus(t, v.call(t, http.MethodPost, path, op, "same", fiBody("other reason")), http.StatusConflict, problem.IdempotencyKeyReuse)
	wantStatus(t, v.call(t, http.MethodPost, fiPath(a, "asset", "n1", "demote"), op, "same", fiBody("measured")), http.StatusConflict, problem.IdempotencyKeyReuse)
	if w := fiWrites(t, v, a); w != "outbox 1, audit 1, slots 1" {
		t.Errorf("writes after the reuse = %s, want outbox 1, audit 1, slots 1", w)
	}
}

// covers: promoteField 401 403 404
// covers: demoteField 401 403 404
//
// Scenario 7: tenant A's operator request naming tenant B's field (its key on
// a type only B has, or B's registry id) under tenant A is 404, the same as
// an unknown tenant, type or field; tenant B's row is untouched. No token or
// a forged one is 401; a tenant admin's or user's token is 403, for its own
// tenant too. Nothing is written in either tenant.
func TestPromoteFieldCrossTenantAndNonOperator(t *testing.T) {
	v := newIDEnv(t, nil)
	a, b := v.e.a.id, v.e.b.id
	fiCreateType(t, v, a, "asset", "AST", fiAssetSchema)
	fiCreateType(t, v, b, "bonly", "BON", fiSlotsSchema)
	op := v.operatorToken(t)
	bField := fiRegistry(t, v, b, "bonly", "n1")

	for _, opName := range []string{"promote", "demote"} {
		for name, path := range map[string]string{
			"B's type under A":        fiPath(a, "bonly", "n1", opName),
			"B's field id under A":    fiPath(a, "asset", bField.ID.String(), opName),
			"B's field id, B's type":  fiPath(a, "bonly", bField.ID.String(), opName),
			"an unknown tenant":       fiPath(uuid.New(), "bonly", "n1", opName),
			"an unknown field of A's": fiPath(a, "asset", "nope", opName),
		} {
			wantStatusNamed(t, opName+" "+name, v.call(t, http.MethodPost, path, op, "x-"+opName+name, fiBody("x")), http.StatusNotFound, problem.NotFound)
		}
		for _, c := range []struct {
			name, token string
			status      int
			code        problem.Code
		}{
			{"no token", "", 401, problem.InvalidToken},
			{"forged token", "a.b.c", 401, problem.InvalidToken},
			{"tenant admin token", v.tenantToken(t, "a-admin", "tenant-a", "org-a"), 403, problem.Forbidden},
			{"tenant user token", v.tenantToken(t, "a-user", "tenant-a", "org-a"), 403, problem.Forbidden},
		} {
			wantStatusNamed(t, opName+" "+c.name, v.call(t, http.MethodPost, fiPath(a, "asset", "n1", opName), c.token, "t-"+c.name, fiBody("self-service")), c.status, c.code)
		}
	}
	for _, tn := range []uuid.UUID{a, b} {
		if w := fiWrites(t, v, tn); w != "outbox 0, audit 0, slots 0" {
			t.Errorf("tenant %s writes = %s, want none", tn, w)
		}
	}
	if r := fiRegistry(t, v, b, "bonly", "n1"); r.State != "ready" || r.Slot != nil {
		t.Errorf("tenant B's n1 = %+v, want ready with no slot", r)
	}
}

// covers: demoteField 202 409
//
// Scenario 8: demote of a field reading from its slot is 202 demoting, with
// one field_index.demote row and one more audit entry; the slot stays until
// the workflow clears it. Demote of a side field, or of a demoting one, is
// 409 field_index_busy and writes nothing.
func TestDemoteField(t *testing.T) {
	v := newIDEnv(t, nil)
	a := v.e.a.id
	fiCreateType(t, v, a, "asset", "AST", fiAssetSchema)
	op := v.operatorToken(t)
	if rec := v.call(t, http.MethodPost, fiPath(a, "asset", "n1", "promote"), op, "p", fiBody("x")); rec.Code != http.StatusAccepted {
		t.Fatalf("promote = %d %s", rec.Code, rec.Body)
	}
	wantStatus(t, v.call(t, http.MethodPost, fiPath(a, "asset", "n1", "demote"), op, "d-promoting", fiBody("x")), http.StatusConflict, problem.FieldIndexBusy)
	fiPromoted(t, v, a, "asset", "n1")

	rec := v.call(t, http.MethodPost, fiPath(a, "asset", "n1", "demote"), op, "d", fiBody("no longer slow"))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("demote = %d %s, want 202", rec.Code, rec.Body)
	}
	got := fiDecode(t, rec.Body.String())
	if got.State != "demoting" || got.Storage != "slot" || got.Slot == nil || *got.Slot != 1 {
		t.Errorf("202 body = %+v, want demoting, slot storage, slot 1", got)
	}
	if r := fiRegistry(t, v, a, "asset", "n1"); r.State != "demoting" || r.Slot == nil || *r.Slot != 1 {
		t.Errorf("registry n1 = %+v, want demoting on slot 1", r)
	}
	if n := v.count(t, `SELECT count(*) FROM outbox WHERE tenant_id = $1 AND kind = 'field_index.demote'`, a); n != 1 {
		t.Errorf("demote outbox rows = %d, want 1", n)
	}
	if w := fiWrites(t, v, a); w != "outbox 2, audit 2, slots 1" {
		t.Errorf("writes = %s, want outbox 2, audit 2, slots 1", w)
	}
	before := fiWrites(t, v, a)
	wantStatus(t, v.call(t, http.MethodPost, fiPath(a, "asset", "n1", "demote"), op, "d-again", fiBody("x")), http.StatusConflict, problem.FieldIndexBusy)
	wantStatus(t, v.call(t, http.MethodPost, fiPath(a, "asset", "n2", "demote"), op, "d-side", fiBody("x")), http.StatusConflict, problem.FieldIndexBusy)
	if after := fiWrites(t, v, a); after != before {
		t.Errorf("writes after the 409s = %s, want %s", after, before)
	}
}

// Scenario 7 (cross-tenant, database half): the operator's transaction for
// tenant A cannot see or write tenant B's registry row even when the route
// names B's type and field keys that A also has.
func TestPromoteFieldSameKeysInBothTenantsTouchOnlyThePathsTenant(t *testing.T) {
	v := newIDEnv(t, nil)
	a, b := v.e.a.id, v.e.b.id
	fiCreateType(t, v, a, "asset", "AST", fiAssetSchema)
	fiCreateType(t, v, b, "asset", "AST", fiAssetSchema)
	if rec := v.call(t, http.MethodPost, fiPath(a, "asset", "n1", "promote"), v.operatorToken(t), "k", fiBody("x")); rec.Code != http.StatusAccepted {
		t.Fatalf("promote = %d %s", rec.Code, rec.Body)
	}
	if r := fiRegistry(t, v, b, "asset", "n1"); r.State != "ready" || r.Slot != nil {
		t.Errorf("tenant B's n1 = %+v, want ready with no slot", r)
	}
	if w := fiWrites(t, v, b); w != "outbox 0, audit 0, slots 0" {
		t.Errorf("tenant B writes = %s, want none", w)
	}
}

// covers: promoteField 500
// covers: demoteField 500
// covers: getFieldIndex 500
// A database failure is 500 with no cause in the body.
func TestPromoteFieldDatabaseDownIs500(t *testing.T) {
	v := newIDEnv(t, nil)
	dead := roleLoginPool(t, "nava_app", 1)
	dead.Close()
	h := limitsHandler(t, v, server.WithOperatorFieldIndex(dead))
	for _, opName := range []string{"promote", "demote"} {
		rec := servePost(t, h, v.operatorToken(t), fiPath(v.e.a.id, "asset", "n1", opName), fiBody("x"))
		wantStatus(t, rec, http.StatusInternalServerError, problem.InternalError)
		if strings.Contains(rec.Body.String(), "closed") {
			t.Errorf("500 body leaks the cause: %s", rec.Body)
		}
	}
	get := httptest.NewRequestWithContext(t.Context(), http.MethodGet, strings.TrimSuffix(fiPath(v.e.a.id, "asset", "n1", ""), "/"), nil)
	get.Header.Set("Authorization", "Bearer "+v.operatorToken(t))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, get)
	wantStatus(t, rec, http.StatusInternalServerError, problem.InternalError)
}

// covers: promoteField 501
// covers: demoteField 501
// covers: getFieldIndex 501
// Without WithOperatorFieldIndex the routes answer 501 and write nothing.
func TestPromoteFieldNotConfiguredIs501(t *testing.T) {
	v := newIDEnv(t, nil)
	fiCreateType(t, v, v.e.a.id, "asset", "AST", fiAssetSchema)
	h := limitsHandler(t, v)
	for _, opName := range []string{"promote", "demote"} {
		wantStatus(t, servePost(t, h, v.operatorToken(t), fiPath(v.e.a.id, "asset", "n1", opName), fiBody("x")), http.StatusNotImplemented, problem.NotImplemented)
	}
	get := httptest.NewRequestWithContext(t.Context(), http.MethodGet, strings.TrimSuffix(fiPath(v.e.a.id, "asset", "n1", ""), "/"), nil)
	get.Header.Set("Authorization", "Bearer "+v.operatorToken(t))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, get)
	wantStatus(t, rec, http.StatusNotImplemented, problem.NotImplemented)
	if w := fiWrites(t, v, v.e.a.id); w != "outbox 0, audit 0, slots 0" {
		t.Errorf("writes = %s, want none", w)
	}
}

func servePost(t *testing.T, h http.Handler, token, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Idempotency-Key", "k")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func wantStatusNamed(t *testing.T, what string, rec *httptest.ResponseRecorder, status int, code problem.Code) {
	t.Helper()
	if rec.Code != status || problemCode(rec) != code {
		t.Errorf("%s = %d %s, want %d %s", what, rec.Code, rec.Body, status, code)
	}
}

// covers: promoteField 422
// covers: demoteField 422
// A body that names reason twice is 422 invalid_field_index_change (TICK-964's
// strict JSON), and nothing is written.
func TestPromoteFieldDuplicateMemberIs422(t *testing.T) {
	v := newIDEnv(t, nil)
	a := v.e.a.id
	fiCreateType(t, v, a, "asset", "AST", fiAssetSchema)
	body := `{"reason": "one", "reason": "two"}`
	for _, opName := range []string{"promote", "demote"} {
		wantStatus(t, v.call(t, http.MethodPost, fiPath(a, "asset", "n1", opName), v.operatorToken(t), "dup-"+opName, body),
			http.StatusUnprocessableEntity, problem.InvalidFieldIndexChange)
	}
	if w := fiWrites(t, v, a); w != "outbox 0, audit 0, slots 0" {
		t.Errorf("writes = %s, want none", w)
	}
}

// covers: getFieldIndex 200 401 403 404
//
// The operator reads the registry row on the promote path: promoting, then
// ready once the worker finishes; unknown tenant, type or field and another
// tenant's field are 404; a tenant token is 403; a read writes nothing.
func TestGetFieldIndexShowsThePromotionState(t *testing.T) {
	v := newIDEnv(t, nil)
	a, b := v.e.a.id, v.e.b.id
	fiCreateType(t, v, a, "asset", "AST", fiAssetSchema)
	fiCreateType(t, v, b, "bonly", "BON", fiSlotsSchema)
	op := v.operatorToken(t)
	get := func(tenant uuid.UUID, typ, field, token string) *httptest.ResponseRecorder {
		return v.call(t, http.MethodGet, strings.TrimSuffix(fiPath(tenant, typ, field, ""), "/"), token, "", "")
	}

	rec := get(a, "asset", "n1", op)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET before promote = %d %s", rec.Code, rec.Body)
	}
	if got := fiDecode(t, rec.Body.String()); got.State != "ready" || got.Storage != "side" || got.Slot != nil {
		t.Errorf("before promote = %+v, want ready on side, no slot", got)
	}
	if rec := v.call(t, http.MethodPost, fiPath(a, "asset", "n1", "promote"), op, "p", fiBody("x")); rec.Code != http.StatusAccepted {
		t.Fatalf("promote = %d %s", rec.Code, rec.Body)
	}
	want := fiDecode(t, get(a, "asset", "n1", op).Body.String())
	if want.State != "promoting" || want.Slot == nil || *want.Slot != 1 {
		t.Errorf("while promoting = %+v, want promoting on slot 1", want)
	}
	fiPromoted(t, v, a, "asset", "n1")
	if got := fiDecode(t, get(a, "asset", "n1", op).Body.String()); got.State != "ready" || got.Storage != "slot" || got.Slot == nil || *got.Slot != 1 {
		t.Errorf("after promotion = %+v, want ready on slot 1", got)
	}

	before := fiWrites(t, v, a)
	nilTenant := uuid.Nil
	wantStatusNamed(t, "nil tenant", get(nilTenant, "asset", "n1", op), http.StatusNotFound, problem.NotFound)
	for _, opName := range []string{"promote", "demote"} {
		wantStatusNamed(t, opName+" nil tenant", v.call(t, http.MethodPost, fiPath(nilTenant, "asset", "n1", opName), op, "nil-"+opName, fiBody("x")), http.StatusNotFound, problem.NotFound)
	}
	wantStatusNamed(t, "unknown field", get(a, "asset", "nope", op), http.StatusNotFound, problem.NotFound)
	wantStatusNamed(t, "unknown type", get(a, "nope", "n1", op), http.StatusNotFound, problem.NotFound)
	wantStatusNamed(t, "unknown tenant", get(uuid.New(), "asset", "n1", op), http.StatusNotFound, problem.NotFound)
	wantStatusNamed(t, "B's type under A", get(a, "bonly", "n1", op), http.StatusNotFound, problem.NotFound)
	wantStatusNamed(t, "no token", get(a, "asset", "n1", ""), http.StatusUnauthorized, problem.InvalidToken)
	wantStatusNamed(t, "tenant token", get(a, "asset", "n1", v.tenantToken(t, "a-admin", "tenant-a", "org-a")), http.StatusForbidden, problem.Forbidden)
	if after := fiWrites(t, v, a); after != before {
		t.Errorf("writes after reads = %s, want %s", after, before)
	}
}
