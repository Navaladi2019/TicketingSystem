//go:build perf

package server_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// The spike's shapes change only the data-filter term of the real list query
// (TICK-1108). go test -tags perf -run TestAdaptiveShapeRewrite ./internal/server
func TestAdaptiveShapeRewrite(t *testing.T) {
	field := uuid.New()
	for _, c := range []struct {
		vt     fieldindex.ValueType
		op     string
		values []any
		est    []int
	}{
		{fieldindex.TypeNum, "eq", []any{10.0}, []int{1, 1, 2}},
		{fieldindex.TypeNum, "lt", []any{3.0}, []int{1, 1, 2}},
		{fieldindex.TypeText, "in", []any{"a", "b"}, []int{1, 1, 2}},
		{fieldindex.TypeBool, "eq", []any{true}, []int{1, 1, 2}},
	} {
		filt, _ := server.ExistsTermForTest(c.vt, field, c.op, c.values...)
		tr, err := asRewrite(filt)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(tr.probe, "(SELECT true FROM rfv_") || !strings.HasSuffix(tr.probe, " LIMIT 1) IS NOT NULL") ||
			!strings.Contains(tr.probe, "v.record_id = r.id AND "+tr.cmp) {
			t.Errorf("probe = %s", tr.probe)
		}
		if !strings.HasPrefix(tr.side, "r.id = ANY(ARRAY(SELECT v.record_id FROM "+tr.table+" v WHERE v.tenant_id = $1::uuid AND ") ||
			strings.Contains(tr.side, "r.tenant_id") {
			t.Errorf("side = %s", tr.side)
		}
		if strings.Contains(tr.estimate, "$4") || len(tr.estimateArgPositions) != len(c.est) {
			t.Errorf("estimate = %s %v", tr.estimate, tr.estimateArgPositions)
		}
	}
	if _, err := asRewrite("EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $3::uuid AND v.value = $4::double precision) AND EXISTS (SELECT 1 FROM rfv_text v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $5::uuid AND v.value = $6::text)"); err == nil {
		t.Error("two-field filter accepted")
	}

	filt := "EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $4::uuid AND v.value = $5::double precision)"
	tr, err := asRewrite(filt)
	if err != nil {
		t.Fatal(err)
	}
	if want := []int{1, 4, 5}; len(tr.estimateArgPositions) != 3 || tr.estimateArgPositions[1] != want[1] || tr.estimateArgPositions[2] != want[2] {
		t.Errorf("estimate positions = %v, want %v", tr.estimateArgPositions, want)
	}
	tenant, def := uuid.New(), uuid.New()
	flat := pipeline.ListQuery{TenantID: tenant, DefinitionID: def, SortColumn: "updated_at", Desc: true, Limit: 51,
		Where: "r.assignment_group_id = ANY($3::uuid[]) AND " + filt, CountWhere: "r.assignment_group_id = ANY($3::uuid[]) AND " + filt,
		Args: []any{[]uuid.UUID{uuid.New()}, field.String(), 10.0}, CountDrivers: []pipeline.CountDriver{{}}}
	branched := flat
	branched.Where, branched.CountWhere = filt, ""
	branched.CountDrivers = []pipeline.CountDriver{{}, {}}
	branched.Branches = []string{"r.assignment_group_id = ANY($3::uuid[])", "r.requester_id = $3::uuid AND r.assignment_group_id IS DISTINCT FROM ALL($3::uuid[])"}
	driven := flat
	driven.CountDrivers = []pipeline.CountDriver{{From: "x", Key: "y"}}
	if _, err := asSideQuery(driven, filt, tr.side); err == nil {
		t.Error("side shape accepted a driven count")
	}
	for name, lq := range map[string]pipeline.ListQuery{"flat": flat, "branched": branched} {
		walk, err := asWithTerm(lq, filt, tr.probe)
		if err != nil {
			t.Fatalf("%s walk: %v", name, err)
		}
		side, err := asSideQuery(lq, filt, tr.side)
		if err != nil {
			t.Fatalf("%s side: %v", name, err)
		}
		for shape, q := range map[string]pipeline.ListQuery{"walk": walk, "side": side} {
			page, _, err := pipeline.PageStatement(q)
			if err != nil {
				t.Fatalf("%s %s: %v", name, shape, err)
			}
			count := pipeline.CountStatement(q)
			for _, s := range []string{page, count} {
				if strings.Contains(s, "EXISTS (") {
					t.Errorf("%s %s still has the EXISTS: %s", name, shape, s)
				}
				if !strings.Contains(s, "assignment_group_id = ANY($3::uuid[])") {
					t.Errorf("%s %s lost the ACL: %s", name, shape, s)
				}
			}
			if shape == "side" && name == "branched" && !strings.Contains(page, "((r.assignment_group_id = ANY($3::uuid[])) OR (") {
				t.Errorf("branched side page does not group the OR of the branches before the AND: %s", page)
			}
			if shape == "side" && strings.Contains(page, "UNION ALL") {
				t.Errorf("%s side page is branched: %s", name, page)
			}
			if shape == "walk" && name == "branched" && !strings.Contains(page, "UNION ALL") {
				t.Errorf("branched walk page is not branched: %s", page)
			}
		}
	}
}
