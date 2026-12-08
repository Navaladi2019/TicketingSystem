//go:build integration

package server_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
)

// TICK-1303 (ADR-010-A5) through the route: 5,100 tickets under the policy's
// unit, 100 of them holding the filtered value, so F drives the count
// (5 x 100 <= 5,101 and m' >= 5,000). The statement binds and runs, and the
// total is the matches'.
// covers: listRecords 200
func TestListRecordsFilterDrivesTheRegionCount(t *testing.T) {
	e := newPatchEnv(t)
	ctx := t.Context()
	in := e.mustCreateRec(t, "user-a", "job", "tick1303-in", `{"short_description": "in"}`)
	unit, field := uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := e.super.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	exec(`INSERT INTO org_units (tenant_id, id, parent_id, keycloak_group_id, name) VALUES ($1, $2, NULL, 'tick1303', 'u')`, e.a.id, unit)
	rebuildOrgUnitClosure(t, e.super)
	doc := `{"format": 2, "conditions": [], "policies": [{"name": "unit", "ops": ["read"], "when": {"under": {"of": ["` + unit.String() + `"]}}}]}`
	if got := e.access(t, http.MethodPut, accessPath, "admin-a", s31Key("tick1303-under"), `W/"1"`, `{"rules": `+doc+`}`); got.Code != http.StatusOK {
		t.Fatalf("publish = %d %s", got.Code, got.Body)
	}
	exec(`SET session_replication_role = replica`)
	exec(`UPDATE records SET org_unit_id = $3 WHERE tenant_id = $1 AND id = $2`, e.a.id, in.ID, unit)
	exec(`INSERT INTO records (tenant_id, id, entity_definition_id, version, schema_version, number, state, org_unit_id, created_by, created_at, updated_at, data)
		SELECT r.tenant_id, gen_random_uuid(), r.entity_definition_id, r.version, r.schema_version, r.number || '-c' || g, r.state,
			r.org_unit_id, r.created_by, r.created_at, r.updated_at - g * interval '1 ms', r.data
		FROM records r, generate_series(1, 5100) g WHERE r.tenant_id = $1 AND r.id = $2`, e.a.id, in.ID)
	exec(`DELETE FROM record_index_fields WHERE tenant_id = $1 AND field_key = 'short_description'`, e.a.id)
	exec(`INSERT INTO record_index_fields (tenant_id, id, entity_definition_id, field_key, value_type, state, requested_version)
		SELECT tenant_id, $3, entity_definition_id, 'short_description', 'text', 'ready', 1 FROM records WHERE tenant_id = $1 AND id = $2`, e.a.id, in.ID, field)
	exec(`INSERT INTO rfv_text (tenant_id, field_id, record_id, ord, value)
		SELECT tenant_id, $2, id, 0, 'hit' FROM records WHERE tenant_id = $1 AND org_unit_id = $3 ORDER BY id LIMIT 100`, e.a.id, field, unit)
	exec(`RESET session_replication_role`)
	// The seed skipped autovacuum's job: without statistics the count can run
	// past CountBudget and the total is unknown.
	exec(`ANALYZE records, rfv_text`)

	got := e.access(t, http.MethodGet, "/api/v1/records/job?filter[short_description]=hit", "user-a", "", "", "")
	if got.Code != http.StatusOK {
		t.Fatalf("list = %d %s", got.Code, got.Body)
	}
	// total is a pointer: an unknown total is null, not 0.
	var list struct {
		Items      []json.RawMessage `json:"items"`
		Total      *int64            `json:"total"`
		TotalState string            `json:"total_state"`
	}
	if err := json.Unmarshal(got.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 50 || list.TotalState != "exact" || list.Total == nil || *list.Total != 100 {
		t.Errorf("%d items, total_state %q; want 50 items, exact 100\n%s", len(list.Items), list.TotalState, got.Body)
	}
}
