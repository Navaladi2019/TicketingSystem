package store

import (
	"strings"
	"testing"
)

func drivenFixture() *DrivenCount {
	return &DrivenCount{Table: "rfv_num", FieldArg: "$4::uuid", Cmp: "v.value = $5::double precision", DedupeCmp: "w.value = $5::double precision"}
}

// ADR-006-A4 A4-1: the driven arm is exactly the statement the ADR gives, with
// the full CountWhere on records.
func TestCountStatementDriven(t *testing.T) {
	q := ListQuery{Where: "true", CountWhere: "r.x = $3 AND EXISTS (SELECT 1)", CountDriven: drivenFixture()}
	want := `WITH d AS MATERIALIZED (SELECT v.record_id FROM rfv_num v WHERE v.tenant_id = $1 AND v.field_id = $4::uuid AND v.value = $5::double precision AND NOT EXISTS (SELECT 1 FROM rfv_num w WHERE w.tenant_id = v.tenant_id AND w.record_id = v.record_id AND w.field_id = v.field_id AND w.ord < v.ord AND w.value = $5::double precision) LIMIT 1001) SELECT (SELECT count(*) FROM d) AS driven, count(*) AS passed FROM d CROSS JOIN LATERAL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND r.id = d.record_id AND r.x = $3 AND EXISTS (SELECT 1)) x`
	if got := CountStatement(q); got != want {
		t.Errorf("driven statement:\n got %s\nwant %s", got, want)
	}
}

// TICK-1299: for in and a range the dedupe stays correlated (OFFSET 0), and a
// range is also read in the value index's order. eq is the statement above.
func TestCountStatementDrivenByShape(t *testing.T) {
	for _, tc := range []struct {
		shape DrivenShape
		tail  string
	}{
		{DrivenEq, `AND w.value = $5::double precision) LIMIT 1001)`},
		{DrivenIn, `AND w.value = $5::double precision OFFSET 0) LIMIT 1001)`},
		{DrivenRange, `AND w.value = $5::double precision OFFSET 0) ORDER BY v.value, v.record_id LIMIT 1001)`},
	} {
		d := drivenFixture()
		d.Shape = tc.shape
		if got := CountStatement(ListQuery{Where: "true", CountDriven: d}); !strings.Contains(got, tc.tail) {
			t.Errorf("shape %d: got %s, want it to contain %s", tc.shape, got, tc.tail)
		}
	}
}

// Without CountDriven the statement is today's, byte for byte.
func TestCountStatementUnchangedWithoutDriven(t *testing.T) {
	q := ListQuery{Where: "r.a = $3"}
	want := `SELECT count(*) FROM (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND r.a = $3 LIMIT 1001) c`
	if got := CountStatement(q); got != want {
		t.Errorf("got %s want %s", got, want)
	}
	if strings.Contains(CountStatement(ListQuery{Where: "true", Branches: []string{"a", "b"}}), "MATERIALIZED") {
		t.Error("branched count must not use the driven arm")
	}
}
