//go:build perf

// TICK-1108 (ADR-006-A1-6, R-006): the candidate list shapes of option (a),
// rendered from the list's real ListQuery and filter term, so every shape
// carries the production ACL predicate, its arguments and the store's own
// page and count builders. Only the data-filter term changes:
//
//   - probe: the side table read once per walked record by its primary key,
//     as a scalar subquery with LIMIT 1. PostgreSQL never pulls a scalar
//     sublink up into a join, so the plan is a SubPlan per record: the walk is
//     forced with no enable_* setting and no hint (A1-6 (1) and (2)).
//   - side: the record ids of the value read once from the side table's value
//     index (an InitPlan), then records_pkey by id = ANY: the page is driven
//     from the side index whatever the planner estimates (A1-6 (1)).
//
// Both keep D7's semantics: a record matches when one side row of the field
// satisfies every comparison of the filter, under the side table's RLS.

package server_test

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
)

// asFilterRE matches the one-field D7 term existsTerm renders.
var asFilterRE = regexp.MustCompile(`^EXISTS \(SELECT 1 FROM (rfv_[a-z]+) v WHERE v\.tenant_id = r\.tenant_id AND v\.record_id = r\.id AND (v\.field_id = .*)\)$`)

// asTerms are the three renderings of one data-filter term.
type asTerms struct {
	table, cmp           string // side table; "v.field_id = $k AND <comparisons>"
	exists, probe, side  string
	estimate             string // EXPLAIN-able side-row read, renumbered from $1
	estimateArgPositions []int  // positions (1-based, of the full statement) it binds
}

// asRewrite renders filt, one existsTerm, as the probe and side terms.
func asRewrite(filt string) (asTerms, error) {
	m := asFilterRE.FindStringSubmatch(filt)
	if m == nil || strings.Count(filt, "EXISTS (") != 1 {
		return asTerms{}, fmt.Errorf("not a one-field D7 term: %s", filt)
	}
	tr := asTerms{table: m[1], cmp: m[2], exists: filt}
	tr.probe = "(SELECT true FROM " + tr.table + " v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND " + tr.cmp + " LIMIT 1) IS NOT NULL"
	tr.side = "r.id = ANY(ARRAY(SELECT v.record_id FROM " + tr.table + " v WHERE v.tenant_id = $1::uuid AND " + tr.cmp + "))"
	// The estimate binds the tenant and the comparison's own placeholders only,
	// renumbered, so no parameter is left without a type.
	n := 1
	tr.estimateArgPositions = []int{1}
	renum := regexp.MustCompile(`\$([0-9]+)`).ReplaceAllStringFunc(tr.cmp, func(p string) string {
		k, _ := strconv.Atoi(p[1:])
		n++
		tr.estimateArgPositions = append(tr.estimateArgPositions, k)
		return "$" + strconv.Itoa(n)
	})
	tr.estimate = "EXPLAIN (FORMAT JSON) SELECT 1 FROM " + tr.table + " v WHERE v.tenant_id = $1::uuid AND " + renum
	return tr, nil
}

// asWithTerm is lq with its data-filter term filt replaced by term. Branched,
// Where is the filter alone; otherwise it ends in " AND " + filt.
func asWithTerm(lq pipeline.ListQuery, filt, term string) (pipeline.ListQuery, error) {
	out := lq
	if len(lq.Branches) > 1 {
		if lq.Where != filt {
			return out, fmt.Errorf("branched Where is not the filter alone: %s", lq.Where)
		}
		out.Where = term
		return out, nil
	}
	for _, w := range []*string{&out.Where, &out.CountWhere} {
		if *w == "" {
			continue
		}
		if !strings.HasSuffix(*w, " AND "+filt) {
			return out, fmt.Errorf("Where does not end in the filter: %s", *w)
		}
		*w = strings.TrimSuffix(*w, filt) + term
	}
	return out, nil
}

// asSideQuery is lq driven from the side index: one statement, not branched
// (each arm would read the side rows and probe records_pkey again), with the
// ACL as the OR of the exclusive branches.
func asSideQuery(lq pipeline.ListQuery, filt, side string) (pipeline.ListQuery, error) {
	if lq.UnionWhere != "" {
		return lq, fmt.Errorf("side shape: union not in the spike's scope")
	}
	for _, d := range lq.CountDrivers {
		if d.From != "" {
			return lq, fmt.Errorf("side shape: driven count not in the spike's scope")
		}
	}
	for _, m := range lq.Materialize {
		if m {
			return lq, fmt.Errorf("side shape: C3 term not in the spike's scope")
		}
	}
	if len(lq.Branches) <= 1 {
		if lq.CountWhere != "" && lq.CountWhere != lq.Where {
			return lq, fmt.Errorf("side shape: count form differs from the page's")
		}
		out, err := asWithTerm(lq, filt, side)
		out.CountWhere = ""
		return out, err
	}
	if len(lq.CountBranches) > 0 && strings.Join(lq.CountBranches, "\x00") != strings.Join(lq.Branches, "\x00") {
		return lq, fmt.Errorf("side shape: count branches differ from the page's")
	}
	out := lq
	out.Where = "((" + strings.Join(lq.Branches, ") OR (") + ")) AND " + side
	out.Branches, out.CountBranches, out.Materialize, out.CountWhere, out.CountDrivers = nil, nil, nil, "", nil
	return out, nil
}
