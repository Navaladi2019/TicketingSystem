package store

import "testing"

// ADR-010-A5 A5-2: driver F's count arm, whole. Mutants
// driver_without_lateral_limit and driver_drops_filter_from_term: the term is
// kept verbatim and the LATERAL subquery keeps its LIMIT.
func TestCountArmDrivenByAFilter(t *testing.T) {
	t.Parallel()
	d := CountDriver{From: "(SELECT DISTINCT acl_fv.record_id FROM rfv_text acl_fv) acl_fm", Key: "acl_fm.record_id", Col: "id"}
	got := CountStatement(ListQuery{Where: "page", CountWhere: "term", CountDrivers: []CountDriver{d}})
	want := "SELECT count(*) FROM (SELECT 1 FROM (SELECT DISTINCT acl_fv.record_id FROM rfv_text acl_fv) acl_fm CROSS JOIN LATERAL " +
		"(SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND term AND r.id = acl_fm.record_id LIMIT 1001) acl_x LIMIT 1001) c"
	if got != want {
		t.Errorf("count\n%s\nwant\n%s", got, want)
	}
}
