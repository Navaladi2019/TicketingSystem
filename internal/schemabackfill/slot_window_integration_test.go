//go:build integration

// TICK-1223 (S21d T7; ADR-006-A3 A3-4, ADR-009 D12): S29's per-record rewrite
// writes data through the pipeline, so the BEFORE trigger fills the slot of a
// promoted defaulted field with the coerced default. No S29 code changes.

package schemabackfill_test

import (
	"testing"
)

func TestRewriteFillsThePromotedSlotWithTheCoercedDefault(t *testing.T) {
	e := migrated(t)
	f, j := jobAt(t, e, "pending")
	// channel (default "email" in v2) is promoted to px_text_1 before the rewrite.
	mustExec(t, e.super, `INSERT INTO record_index_fields (tenant_id, id, entity_definition_id, field_key, value_type, state, progress, requested_version, storage, slot)
		VALUES ($1, gen_random_uuid(), $2, 'channel', 'text', 'ready', 100, 1, 'slot', 1)`, f.tenant, f.def)
	ids := f.insertRecords(t, e, 3, plain)
	for _, id := range ids {
		var px *string
		if err := e.super.QueryRow(t.Context(), `SELECT px_text_1 FROM records WHERE id = $1`, id).Scan(&px); err != nil || px != nil {
			t.Fatalf("before the rewrite px_text_1 = %v, %v; want NULL", px, err)
		}
	}
	r := newRun(t, e, j, nil)
	if err := r.start(j); err != nil {
		t.Fatalf("workflow: %v", err)
	}
	for _, id := range ids {
		var px *string
		if err := e.super.QueryRow(t.Context(), `SELECT px_text_1 FROM records WHERE id = $1`, id).Scan(&px); err != nil {
			t.Fatal(err)
		}
		if px == nil || *px != "email" {
			t.Errorf("record %s: px_text_1 = %v after the rewrite, want the default \"email\"", id, px)
		}
	}
}
