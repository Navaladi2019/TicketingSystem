package authz

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

// Tests for TICK-1303 (ADR-010-A5, count driver F) that need no database: the
// selector, the probe's text and caps, the driver's text, and the metrics.

func fm(n int) MatchFilter { return MatchFilter{FieldID: utUnit(n), Value: "v" + strconv.Itoa(n)} }

const regionWhen = `{"under":{"of":"caller"}}`

// chooseWith runs ChooseListShapes with filters for a one-leaf policy and
// renders the read, F's drivers bound after its arguments.
func chooseWith(t *testing.T, tx *shapeTx, filters ...MatchFilter) (ListRead, []any) {
	t.Helper()
	pol := utBound(t, regionWhen)
	sh, err := ChooseListShapes(context.Background(), tx, pol, utMe(), utUnit(99), 51, filters...)
	if err != nil {
		t.Fatal(err)
	}
	lr := ReadListShaped(pol, utMe(), "r", 2, sh)
	args := lr.BindCountDrivers(2 + len(lr.Args))
	return lr, args
}

func isF(lr ListRead) bool { return len(lr.Drivers) > 0 && lr.Drivers[0].Col == "id" }

// Mutant tmin_differs_from_kstarmin, and the other constants (A5-3).
func TestFilterConstants(t *testing.T) {
	t.Parallel()
	if tMin != KStarMin {
		t.Errorf("T_min = %d, want KStarMin = %d", tMin, KStarMin)
	}
	if FStar != 2500 || gamma != 5 {
		t.Errorf("F* = %d, gamma = %d, want 2500 and 5", FStar, gamma)
	}
}

// Mutants no_gamma, no_floor, no_fstar (m' stubbed uncapped at 20,000), the
// outcome order broad, floor, cc, filter (A5-3, A5-10), and the page's
// m = min(m', K*+1).
func TestFilterSelector(t *testing.T) {
	t.Parallel()
	large := int64(400_000) // above alpha x U_cert: P3 path
	for _, tc := range []struct {
		name string
		f, m int64
		want bool
		out  string
	}{
		{"gamma x f = m", 1200, 6000, true, "filter"},
		{"m one short of gamma x f", 1200, 5999, false, "cc"},
		{"m = 5,000", 10, 5000, true, "filter"},
		{"m = 4,999", 10, 4999, false, "floor"},
		{"f = F*", 2500, 20_000, true, "filter"},
		{"f = F* + 1", 2501, 20_000, false, "broad"},
		{"broad before floor", 2501, 10, false, "broad"},
		{"floor before cc", 2000, 4999, false, "floor"},
		{"no match at all", 0, 5000, true, "filter"},
	} {
		if got := filterOutcome(tc.f, tc.m); got != tc.out {
			t.Errorf("%s: outcome %q, want %q", tc.name, got, tc.out)
		}
		m := tc.m
		lr, args := chooseWith(t, &shapeTx{tenant: utTenant().String(), estimate: &large, fs: []int64{tc.f}, p3: &m}, fm(7))
		if isF(lr) != tc.want {
			t.Errorf("%s: F = %v, want %v", tc.name, isF(lr), tc.want)
		}
		if tc.want != (len(args) == 2) {
			t.Errorf("%s: count arguments %v", tc.name, args)
		}
		k := int64(KStar(51, large, true))
		if wantC3 := min(tc.m, k+1) <= k; lr.Materialize[0] != wantC3 {
			t.Errorf("%s: page C3 = %v, want %v", tc.name, lr.Materialize[0], wantC3)
		}
	}
}

// Mutant driver_uses_max_filter; the first three filters by field id are
// probed and a tie picks the lower field id (A5-4).
func TestFilterProbeTakesThreeByFieldIDAndTheSmallest(t *testing.T) {
	t.Parallel()
	large := int64(400_000)
	m := int64(12_501)
	for _, tc := range []struct {
		name string
		fs   []int64
		want MatchFilter
	}{
		{"the smallest", []int64{300, 20, 100}, fm(2)},
		{"a tie picks the lower field id", []int64{300, 20, 20}, fm(2)},
	} {
		tx := &shapeTx{tenant: utTenant().String(), estimate: &large, fs: tc.fs, p3: &m}
		_, args := chooseWith(t, tx, fm(4), fm(3), fm(1), fm(2))
		if len(tx.filtered) != 1 {
			t.Fatalf("%s: %d filtered probes", tc.name, len(tx.filtered))
		}
		wantProbe := []any{utTenant(), []string{utUnit(1).String()}, utUnit(99), utUnit(1), "v1", utUnit(2), "v2", utUnit(3), "v3"}
		if !reflect.DeepEqual(tx.filteredArgs[0], wantProbe) {
			t.Errorf("%s: probe arguments %v, want %v", tc.name, tx.filteredArgs[0], wantProbe)
		}
		if want := []any{tc.want.FieldID, tc.want.Value}; !reflect.DeepEqual(args, want) {
			t.Errorf("%s: driver arguments %v, want %v", tc.name, args, want)
		}
	}
}

// No eligible filter: A2/A3's statements, byte for byte, with no f column.
func TestNoEligibleFilterKeepsTheProbe(t *testing.T) {
	t.Parallel()
	large := int64(400_000)
	tx := &shapeTx{tenant: utTenant().String(), estimate: &large, m: 5}
	lr, args := chooseWith(t, tx)
	if len(tx.probes) != 1 || tx.probes[0] != ProbeStatement(KStar(51, large, true)) || len(tx.filtered) != 0 || len(args) != 0 || isF(lr) {
		t.Errorf("probes %q, filtered %q, args %v", tx.probes, tx.filtered, args)
	}
}

// R picked by A3 keeps the R page; F replaces its count when A5-3 holds.
func TestFilterReplacesAnRCount(t *testing.T) {
	t.Parallel()
	est := int64(20_000)
	m := int64(12_501)
	lr, _ := chooseWith(t, &shapeTx{tenant: utTenant().String(), estimate: &est, units: 6061, fs: []int64{215}, p3: &m}, fm(7))
	if pageShape(lr) != "R" || !isF(lr) {
		t.Errorf("page %s, drivers %+v", pageShape(lr), lr.Drivers)
	}
	if strings.Contains(lr.CountWhere, "IS TRUE") || !strings.Contains(lr.CountWhere, "OFFSET 0") {
		t.Errorf("F's term is not W0: %s", lr.CountWhere)
	}
	// Broad: PostgreSQL answers NULL for P3 and R stays, page and count.
	lr, args := chooseWith(t, &shapeTx{tenant: utTenant().String(), estimate: &est, units: 6061, fs: []int64{2501}}, fm(7))
	if pageShape(lr) != "R" || isF(lr) || len(args) != 0 || !strings.Contains(lr.CountWhere, "IS TRUE") {
		t.Errorf("broad on R: page %s, count %s", pageShape(lr), lr.CountWhere)
	}
}

// A probe error, or a missing m' when it is needed, is ErrProbe (A5-5).
func TestFilterProbeFailsClosed(t *testing.T) {
	t.Parallel()
	est, large := int64(20_000), int64(400_000)
	boom := errors.New("connection reset")
	for name, tx := range map[string]*shapeTx{
		"probe error":             {estimate: &large, probeE: boom},
		"folded probe error":      {estimate: &est, probeE: boom},
		"NULL m' on P3":           {estimate: &large, fs: []int64{1}},
		"NULL m' on R, selective": {estimate: &est, units: 6061, fs: []int64{FStar}},
	} {
		tx.tenant = utTenant().String()
		sh, err := ChooseListShapes(context.Background(), tx, utBound(t, regionWhen), utMe(), utUnit(99), 51, fm(7))
		if !errors.Is(err, ErrProbe) || !reflect.DeepEqual(sh, ListShapes{}) {
			t.Errorf("%s: shapes %+v, err %v", name, sh, err)
		}
	}
}

// Mutants f_uncapped, mcap_follows_kstar, per_unit_limit_follows_kstar,
// e_uncapped, r_path_skips_mprime and driver_without_tenant_predicate (probe).
func TestFilterProbeStatements(t *testing.T) {
	t.Parallel()
	p3 := func(limit string) string {
		return strings.ReplaceAll(ProbeStatement(1), "LIMIT 2", "LIMIT "+limit)
	}
	for k, mcap := range map[int]string{KStarMin: "12501", 12_500: "12501", KStarMax: "20001"} {
		low := strconv.Itoa(k + 1)
		counts := ` FROM (SELECT (SELECT count(*) FROM (SELECT 1 FROM rfv_text WHERE tenant_id = $1::uuid AND field_id = $4::uuid AND value = $5::text COLLATE "C" LIMIT 2501) acl_c) AS f1 OFFSET 0) acl_f`
		want := `SELECT acl_f.f1, CASE WHEN LEAST(acl_f.f1) <= 2500 THEN (` + p3(mcap) + `) ELSE (` + p3(low) + `) END` + counts
		if got := FilterProbeStatement(k, 1); got != want {
			t.Errorf("K* = %d\n%s\nwant\n%s", k, got, want)
		}
		folded := FilterFoldedStatement(k, 1)
		for _, part := range []string{
			`CASE WHEN acl_s.n >= $4::bigint AND acl_s.n < $5::bigint AND LEAST(acl_f.f1) > 2500 THEN NULL WHEN LEAST(acl_f.f1) <= 2500 THEN (` + p3(mcap) + `) ELSE (` + p3(low) + `) END`,
			`field_id = $6::uuid AND value = $7::text COLLATE "C" LIMIT 2501`,
			` LIMIT $5::bigint) acl_z) acl_s CROSS JOIN (SELECT `,
		} {
			if !strings.Contains(folded, part) {
				t.Errorf("folded, K* = %d, lacks %q:\n%s", k, part, folded)
			}
		}
	}
	three := FilterProbeStatement(KStarMin, 3)
	if strings.Count(three, "LIMIT 2501) acl_c") != 3 || strings.Count(three, "FROM rfv_text WHERE tenant_id = $1::uuid AND ") != 3 ||
		!strings.Contains(three, "LEAST(acl_f.f1, acl_f.f2, acl_f.f3)") {
		t.Errorf("three filters: %s", three)
	}
}

// A5-2: the driver's text, W0 in the arm, the tenant bound twice to one value.
// Mutants driver_without_distinct and driver_without_tenant_predicate.
func TestFilterDriverText(t *testing.T) {
	t.Parallel()
	pol := utBound(t, regionWhen)
	lr := ReadListShaped(pol, utMe(), "r", 2, FixedListShapes(ShapeC3).WithFilterCount(fm(7)))
	args := lr.BindCountDrivers(2 + len(lr.Args))
	d := lr.Drivers[0]
	want := `(SELECT DISTINCT acl_fv.record_id FROM rfv_text acl_fv WHERE acl_fv.tenant_id = $3::uuid AND acl_fv.field_id = $5::uuid AND acl_fv.value = $6::text COLLATE "C") acl_fm`
	if d.From != want || d.Key != "acl_fm.record_id" || d.Col != "id" {
		t.Errorf("driver %+v\nwant From %s", d, want)
	}
	if !reflect.DeepEqual(args, []any{utUnit(7), "v7"}) {
		t.Errorf("args %v", args)
	}
	// $t is the leaf's tenant placeholder: the value the store binds as $1.
	if lr.Args[0] != any(utTenant()) {
		t.Errorf("$t carries %v, want the tenant %v", lr.Args[0], utTenant())
	}
	if !strings.Contains(lr.CountWhere, "OFFSET 0") || !strings.Contains(lr.Where, "ARRAY(") || !lr.Materialize[0] {
		t.Errorf("count %s\npage %s", lr.CountWhere, lr.Where)
	}
}

// F is decided per leaf: only the arm its leaf drives changes, and a later
// arm's negation of it stays as it was.
func TestFilterCountChangesOnlyItsArm(t *testing.T) {
	t.Parallel()
	self := `{"cmp":{"column":"requester_id","op":"eq","caller":"self"}}`
	for name, when := range map[string]string{
		"first": `{"any":[` + regionWhen + `,` + self + `]}`,
		"later": `{"any":[` + self + `,` + regionWhen + `]}`,
	} {
		pol := utBound(t, when)
		cc := ReadList(pol, utMe(), "r", 2)
		lr := ReadListShaped(pol, utMe(), "r", 2, ListShapes{}.WithFilterCount(fm(7)))
		args := lr.BindCountDrivers(2 + len(lr.Args))
		if len(args) != 2 || !reflect.DeepEqual(lr.Args, cc.Args) || !slices.Equal(lr.Branches, cc.Branches) {
			t.Fatalf("%s: args %v, branches %q", name, args, lr.Branches)
		}
		for i := range lr.CountBranches {
			if cc.Drivers[i].From == "" {
				if lr.CountBranches[i] != cc.CountBranches[i] || lr.Drivers[i].From != "" {
					t.Errorf("%s: arm %d has no region term but changed: %s", name, i, lr.CountBranches[i])
				}
				continue
			}
			if lr.Drivers[i].Col != "id" || !strings.Contains(lr.CountBranches[i], "OFFSET 0") || strings.Contains(lr.CountBranches[i], "descendant_id FROM org_unit_closure acl_ou WHERE") {
				t.Errorf("%s: arm %d is not F with W0: %s", name, i, lr.CountBranches[i])
			}
		}
	}
}

// A5-10: one counter by outcome, and an F term counted under its page shape
// and under shape="filter" too, with no other label.
// Not parallel: the metrics are the process's.
func TestFilterMetrics(t *testing.T) {
	reader := ptReader()
	read := func() map[string]int64 {
		var rm metricdata.ResourceMetrics
		if err := reader.Collect(context.Background(), &rm); err != nil {
			t.Fatal(err)
		}
		out := map[string]int64{}
		for _, sm := range rm.ScopeMetrics {
			for _, m := range sm.Metrics {
				label := ""
				switch m.Name {
				case UnderListShapeMetric:
					label = "shape"
				case UnderFilterProbeMetric:
					label = "outcome"
				default:
					continue
				}
				sum, _ := m.Data.(metricdata.Sum[int64])
				for _, dp := range sum.DataPoints {
					if keys := attrKeys(dp.Attributes); !slices.Equal(keys, []string{label}) {
						t.Errorf("%s attributes %v, want [%s]", m.Name, keys, label)
					}
					v, _ := dp.Attributes.Value("outcome")
					if label == "shape" {
						v, _ = dp.Attributes.Value("shape")
					}
					out[label+"="+v.AsString()] = dp.Value
				}
			}
		}
		return out
	}
	before := read()
	large, m := int64(400_000), int64(12_501)
	chooseWith(t, &shapeTx{tenant: utTenant().String(), estimate: &large, fs: []int64{1}, p3: &m}, fm(7))
	after := read()
	for _, key := range []string{"outcome=filter", "shape=filter", "shape=walk"} {
		if after[key] != before[key]+1 {
			t.Errorf("%s: %d -> %d, want one more", key, before[key], after[key])
		}
	}
}
