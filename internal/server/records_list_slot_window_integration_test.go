//go:build integration

// TICK-1223 (S21d T7; ADR-006-A3 A3-6, ADR-009 D12): while an S29 default-value
// backfill window is open, a filter on a promoted defaulted field matches the
// stored value through the slot and the absent case by key presence, with the
// same set and total as on side storage. The slot predicate is T5's.

package server_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// promoteSeverity turns tenant's ready side field severity into a slot field:
// the registry row reads from px_text_<slot>, the side rows go, and a touch of
// every record lets the BEFORE trigger fill the slot from data.
func (b *bfEnv) promoteSeverity(t *testing.T, tenant uuid.UUID, slot int) {
	t.Helper()
	b.superExec(t, `UPDATE record_index_fields SET storage = 'slot', slot = $2 WHERE tenant_id = $1 AND field_key = 'severity'`, tenant, slot)
	b.superExec(t, `DELETE FROM rfv_text WHERE tenant_id = $1`, tenant)
	b.superExec(t, `UPDATE records SET updated_at = updated_at WHERE tenant_id = $1`, tenant)
}

func (b *bfEnv) pxText(t *testing.T, tenant uuid.UUID, id string) *string {
	t.Helper()
	var px *string
	if err := b.super.QueryRow(t.Context(), `SELECT px_text_1 FROM records WHERE tenant_id = $1 AND id = $2`, tenant, id).Scan(&px); err != nil {
		t.Fatal(err)
	}
	return px
}

// covers: listRecords 200
//
// Promoted severity with default "low" and an open window: severity = low
// returns the records that store low (through the slot) and the records that
// lack the key, in the OR and the UNION ALL shapes, with the totals the side
// storage gives.
func TestListWindowOnAPromotedFieldMatchesTheSlotAndTheAbsentCase(t *testing.T) {
	b := newBFEnv(t)
	sideAll, sideTotal := b.list(t, "admin-a", "filter[severity]=low")
	b.promoteSeverity(t, b.a.id, 1)
	if p := b.pxText(t, b.a.id, b.high[0]); p == nil || *p != "high" {
		t.Fatalf("px_text_1 of a stored-high record = %v, want high", p)
	}
	if p := b.pxText(t, b.a.id, b.old[0]); p != nil {
		t.Fatalf("px_text_1 of a record lacking the key = %q, want NULL", *p)
	}
	for _, shape := range []string{"pending", "running-or", "running-union"} {
		switch shape {
		case "pending":
		case "running-or":
			b.setJob(t, b.a.id, 2, "running")
			b.queue(t, b.a.id, 2, slices.Repeat(b.old, 1))
			b.superExec(t, `INSERT INTO schema_backfill_pending (tenant_id, entity_definition_id, target_version, record_id)
				SELECT d.tenant_id, d.id, 2, gen_random_uuid() FROM entity_definitions d, generate_series(1, 1001) WHERE d.tenant_id = $1 AND d.key = 'job'`, b.a.id)
		case "running-union":
			b.superExec(t, `DELETE FROM schema_backfill_pending WHERE tenant_id = $1 AND NOT record_id = ANY($2::uuid[])`, b.a.id, b.old)
		}
		b.wantList(t, shape+": low", "admin-a", "filter[severity]=low", b.expectedLow())
		b.wantList(t, shape+": high", "admin-a", "filter[severity]=high", b.high)
		b.wantList(t, shape+": in", "admin-a", "filter[severity][in]=low,high", slices.Concat(b.expectedLow(), b.high))
		got, total := b.list(t, "admin-a", "filter[severity]=low")
		if !slices.Equal(got, sideAll) || total != sideTotal {
			t.Errorf("%s: slot result differs from the side result (total %d vs %d)", shape, total, sideTotal)
		}
		sql := b.lastStatement(t)
		if !strings.Contains(sql, "r.px_text_1") || strings.Contains(sql, "rfv_text") || strings.Contains(sql, "r.data ?") == false {
			t.Errorf("%s: statement is not the slot predicate plus key presence: %s", shape, sql)
		}
		if strings.Contains(sql, "px_") && strings.Contains(strings.SplitN(sql, " FROM ", 2)[0], "px_") {
			t.Errorf("%s: px_* is selected: %s", shape, sql)
		}
	}
}

// covers: listRecords 200
//
// After S29 rewrites a record (its data gets the default), the slot holds the
// coerced default and the filter keeps returning it once the window is done.
func TestListWindowOnAPromotedFieldAfterTheRewrite(t *testing.T) {
	b := newBFEnv(t)
	b.promoteSeverity(t, b.a.id, 1)
	b.rewrite(t, b.old)
	for _, id := range b.old {
		if p := b.pxText(t, b.a.id, id); p == nil || *p != "low" {
			t.Errorf("record %s: px_text_1 = %v after the rewrite, want low", id, p)
		}
	}
	b.setJob(t, b.a.id, 2, "done")
	b.wantList(t, "window done", "admin-a", "filter[severity]=low", b.expectedLow())
}

// covers: listRecords 200
//
// Cross-tenant: tenant B has an open window on slot 1 for a different field
// (extra, default "low"); its rows, which hold px_text_1 = low, never match
// tenant A's severity filter, and A's rows never match B's.
func TestListWindowOnASlotNeverCrossesTenants(t *testing.T) {
	b := newBFEnv(t)
	b.promoteSeverity(t, b.a.id, 1)
	// Tenant B: v2 adds extra with default "low"; extra is slot text 1 there.
	extra := `, "extra": {"type": "string", "default": "low"}`
	if rec := b.do(t, http.MethodPost, "/api/v1/entity-types/job/versions", "admin-b", "bf-b-v2", bfPublishBody(extra)); rec.Code != http.StatusCreated {
		t.Fatalf("publish B v2 = %d: %s", rec.Code, rec.Body)
	}
	b.flagField(t, b.b.id, "job", "extra", "text", "ready", 100)
	b.superExec(t, `UPDATE record_index_fields SET storage = 'slot', slot = 1 WHERE tenant_id = $1 AND field_key = 'extra'`, b.b.id)
	var bIDs []string
	for i := range 3 {
		bIDs = append(bIDs, b.mustCreateRec(t, "admin-b", "job", "b-"+string(rune('a'+i)), `{"short_description": "b", "extra": "low"}`).ID)
	}
	if p := b.pxText(t, b.b.id, bIDs[0]); p == nil || *p != "low" {
		t.Fatalf("tenant B px_text_1 = %v, want low", p)
	}
	b.setJob(t, b.a.id, 2, "running")
	b.queue(t, b.a.id, 2, b.old)
	b.wantList(t, "A severity=low", "admin-a", "filter[severity]=low", b.expectedLow())
	b.wantList(t, "B extra=low", "admin-b", "filter[extra]=low", bIDs)
	b.wantList(t, "B filter on another value", "admin-b", "filter[extra]=nope", nil)
	for _, id := range bIDs {
		if got, _ := b.list(t, "admin-a", "filter[severity]=low"); slices.Contains(got, id) {
			t.Errorf("tenant B record %s matched tenant A's slot filter", id)
		}
	}
}
