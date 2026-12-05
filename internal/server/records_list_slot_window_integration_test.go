//go:build integration

// TICK-1223 (S21d T7; ADR-006-A3 A3-6, ADR-009 D12): while an S29 default-value
// backfill window is open, a filter on a promoted defaulted field matches the
// stored value through the slot and the absent case by key presence, with the
// same set and total as on side storage. The slot predicate is T5's.

package server_test

import (
	"encoding/json"
	"fmt"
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
	b.promoteSeverity(t, b.a.id, 3)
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
	b.promoteSeverity(t, b.a.id, 3)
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
	b.promoteSeverity(t, b.a.id, 3)
	// Tenant B: v2 adds extra with default "low"; extra is text slot 3 (px_text_1) there.
	extra := `, "extra": {"type": "string", "default": "low"}`
	if rec := b.do(t, http.MethodPost, "/api/v1/entity-types/job/versions", "admin-b", "bf-b-v2", bfPublishBody(extra)); rec.Code != http.StatusCreated {
		t.Fatalf("publish B v2 = %d: %s", rec.Code, rec.Body)
	}
	b.flagField(t, b.b.id, "job", "extra", "text", "ready", 100)
	b.superExec(t, `UPDATE record_index_fields SET storage = 'slot', slot = 3 WHERE tenant_id = $1 AND field_key = 'extra'`, b.b.id)
	var bIDs []string
	for i := range 3 {
		bIDs = append(bIDs, b.mustCreateRec(t, "admin-b", "job", "b-"+string(rune('a'+i)), `{"short_description": "b", "extra": "low"}`).ID)
	}
	if p := b.pxText(t, b.b.id, bIDs[0]); p == nil || *p != "low" {
		t.Fatalf("tenant B px_text_1 = %v, want low", p)
	}
	for _, c := range []struct {
		name   string
		tenant uuid.UUID
	}{{"A", b.a.id}, {"B", b.b.id}} {
		if got := b.job(t, c.tenant, 2); got != "pending" {
			t.Fatalf("tenant %s job = %s, want pending: the window must be open", c.name, got)
		}
	}
	b.wantList(t, "A severity=low, window pending", "admin-a", "filter[severity]=low", b.expectedLow())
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

// covers: listRecords 200
//
// A stored null and a stored value that does not coerce hold NULL in the slot
// and never match the default through it, in the OR and the UNION ALL shape
// (the side-storage twin is TestListFilterWindowDoesNotReturnAStoredNullOrANonCoercibleValue).
func TestListWindowOnAPromotedFieldDoesNotReturnAStoredNullOrANonCoercibleValue(t *testing.T) {
	b := newBFEnv(t)
	b.promoteSeverity(t, b.a.id, 3)
	nullRec, oddRec := b.old[0], b.old[1]
	for id, doc := range map[string]string{nullRec: `{"severity": null}`, oddRec: `{"severity": {"x": 1}}`} {
		b.superExec(t, `UPDATE records SET data = data || $3::jsonb, version = version + 1 WHERE tenant_id = $1 AND id = $2`, b.a.id, id, doc)
		if p := b.pxText(t, b.a.id, id); p != nil {
			t.Fatalf("px_text_1 of %s = %q, want NULL", id, *p)
		}
	}
	want := slices.DeleteFunc(slices.Clone(b.expectedLow()), func(id string) bool { return id == nullRec || id == oddRec })

	b.setJob(t, b.a.id, 2, "running")
	b.queue(t, b.a.id, 2, b.old)
	b.seedQueue(t, b.a.id, "job", 2, 1200)
	b.wantList(t, "OR shape", "admin-a", "filter[severity]=low", want)
	b.wantList(t, "OR shape, in", "admin-a", "filter[severity][in]=low,high", slices.Concat(want, b.high))

	b.clearQueue(t)
	b.queue(t, b.a.id, 2, b.old)
	b.wantList(t, "UNION ALL shape", "admin-a", "filter[severity]=low", want)
	b.wantList(t, "UNION ALL shape, in", "admin-a", "filter[severity][in]=low,high", slices.Concat(want, b.high))
	if sql := b.lastStatement(t); !strings.Contains(sql, "r.px_text_1") || strings.Contains(sql, "rfv_text") {
		t.Errorf("not the slot predicate: %s", sql)
	}

	b.clearQueue(t)
	b.setJob(t, b.a.id, 2, "done")
	b.wantList(t, "done", "admin-a", "filter[severity]=low", b.low)
}

// covers: listRecords 200
//
// The issue's own case: a promoted numeric field priority with the published
// default 3 and an open window. priority = 3 returns the stored-3 rows (through
// px_num_1) and the rows lacking the key; after the rewrite the slot holds 3.
func TestListWindowOnAPromotedNumericDefaultMatchesTheSlot(t *testing.T) {
	e := newSlotEnv(t)
	e.superExec(t, "ALTER TABLE records DISABLE TRIGGER records_audit_commit_check")
	e.slotField(t, e.a.id, "asset", "priority", "num", 1)
	var old, three, five []string
	for i := range 4 {
		old = append(old, e.mustCreateRec(t, "admin-a", "asset", fmt.Sprintf("old-%d", i), `{"short_description": "old"}`).ID)
	}
	var def map[string]any
	v2 := strings.Replace(assetTypeBody("asset", "AST"), `"priority": {"type": "integer"}`, `"priority": {"type": "integer", "default": 3}`, 1)
	if err := json.Unmarshal([]byte(v2), &def); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{"definition": def["definition"]})
	if err != nil {
		t.Fatal(err)
	}
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types/asset/versions", "admin-a", "prio-v2", string(body)); rec.Code != http.StatusCreated {
		t.Fatalf("publish v2 = %d: %s", rec.Code, rec.Body)
	}
	for i := range 2 {
		three = append(three, e.mustCreateRec(t, "admin-a", "asset", fmt.Sprintf("three-%d", i), `{"short_description": "t", "priority": 3}`).ID)
		five = append(five, e.mustCreateRec(t, "admin-a", "asset", fmt.Sprintf("five-%d", i), `{"short_description": "f", "priority": 5}`).ID)
	}
	nullID := e.mustCreateRec(t, "admin-a", "asset", "null-0", `{"short_description": "n"}`).ID
	e.superExec(t, `UPDATE records SET data = data || '{"priority": null}' WHERE tenant_id = $1 AND id = $2`, e.a.id, nullID)

	var state string
	if err := e.super.QueryRow(t.Context(), `SELECT state FROM schema_backfills WHERE tenant_id = $1 AND target_version = 2`, e.a.id).Scan(&state); err != nil || state != "pending" {
		t.Fatalf("job = %q, %v; want pending", state, err)
	}
	want := slices.Sorted(slices.Values(slices.Concat(old, three)))
	check := func(name string) {
		t.Helper()
		p := e.mustList(t, "admin-a", "asset", "filter[priority]=3&limit=100")
		var got []string
		for _, it := range p.Items {
			got = append(got, it.ID)
		}
		slices.Sort(got)
		if !slices.Equal(got, want) || p.Total != len(want) {
			t.Errorf("%s: got %d ids total %d, want %d\n got  %v\n want %v", name, len(got), p.Total, len(want), got, want)
		}
		if sql, _ := e.last(t); !strings.Contains(sql, "r.px_num_1") || strings.Contains(sql, "rfv_num") {
			t.Errorf("%s: not the slot predicate: %s", name, sql)
		}
	}
	check("pending (OR shape)")
	e.superExec(t, `UPDATE schema_backfills SET state = 'running', started_at = coalesce(started_at, now()) WHERE tenant_id = $1 AND target_version = 2`, e.a.id)
	for _, id := range old {
		e.superExec(t, `INSERT INTO schema_backfill_pending (tenant_id, entity_definition_id, target_version, record_id)
			SELECT d.tenant_id, d.id, 2, $2 FROM entity_definitions d WHERE d.tenant_id = $1 AND d.key = 'asset'`, e.a.id, id)
	}
	check("running, 4 remaining (UNION ALL shape)")

	// S29's rewrite stores the default; the BEFORE trigger fills the slot.
	for _, id := range old {
		e.superExec(t, `UPDATE records SET data = data || '{"priority": 3}', version = version + 1 WHERE tenant_id = $1 AND id = $2`, e.a.id, id)
		var px *float64
		if err := e.super.QueryRow(t.Context(), `SELECT px_num_1 FROM records WHERE tenant_id = $1 AND id = $2`, e.a.id, id).Scan(&px); err != nil || px == nil || *px != 3 {
			t.Errorf("record %s: px_num_1 = %v, %v after the rewrite, want 3", id, px, err)
		}
	}
	e.superExec(t, `DELETE FROM schema_backfill_pending WHERE tenant_id = $1`, e.a.id)
	e.superExec(t, `UPDATE schema_backfills SET state = 'done', finished_at = now() WHERE tenant_id = $1 AND target_version = 2`, e.a.id)
	_ = five
	check("done")
}
