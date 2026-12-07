package authz

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The list's shape for a region term (ADR-010-A2 A2-5, A2-5a, A2-9, TICK-1036;
// ADR-010-A3, TICK-1104). A list term driven by an under leaf (RegionDriver)
// has its page statement picked per request from a capped probe P3 of that
// leaf:
//
//   - C3, when the probe counts m ≤ K* records under U: the term's rows are
//     read into a MATERIALIZED CTE (the leaf as r.org_unit_id = ANY(ARRAY(
//     closure descendants of U)), then sorted. It cannot walk the sort index,
//     so it reads exactly m records.
//   - W0, above K*: the ordered walk of the sort index with one closure-PK
//     probe per row, EXISTS (… OFFSET 0); the OFFSET 0 keeps the probe a
//     SubPlan, never a semi-join.
//
// The count is TICK-1034's CC (the region driver, capped at TotalCap+1, the
// leaf in its predicate form), whatever P3 says, with two exceptions that have
// no driver:
//
//   - A2-5a: a type whose estimate N̂_e is at most K* skips the probe and
//     renders W0 for the page and the count.
//   - R (A3-1, A3-2): a type that is small next to the subtree reads its own
//     records, page and count, and keeps those whose unit is in the subtree's
//     hashed set. A closure count n of U, folded into P3's statement, picks it:
//     ⌈N̂_e/α⌉ ≤ n < U_hash.
//
// Count driver F (ADR-010-A5, TICK-1303): with eligible request filters
// (MatchFilter, text equality), the same probe statement also counts each of
// the first three by field id, capped at F*+1; f is the smallest and i* its
// filter. When f ≤ F*, γ·f ≤ m' and m' ≥ γ·T_min (m' is P3 capped at
// max(K*, γ·F*)+1), the leaf's count is driven by the records holding i*'s
// value. F also replaces an R count; the page keeps A3's shape.
//
// Which rows a caller sees never depends on any of this: every shape computes
// the same predicate (A2-6), so a stale estimate or a wrong probe count costs
// time, never rows. A probe error is a 500 and never falls back to another
// shape (fails closed).
//
// Security (A2-6, review 01a1fcad; A3-7; A5-9): P3 and the folded probe run
// only for an ACL policy's under leaves; a request filter reaches them only as
// a MatchFilter's bound field id and value, never as SQL text. The shape, the
// probe counts (m', f), i*, the closure count n, R's cap, K*, N̂_e, α, U_cert,
// F*, γ and T_min never reach a response, a log line or an error text; and the
// tenant every statement binds is the transaction's own (tenancy.TenantOf), the value set in
// app.tenant_id. N̂_e is a per-type count of records the caller may not be
// allowed to see: it only sets K* and R's cap.

// ListShape is a region term's page shape.
type ListShape uint8

const (
	// ShapeWalk is W0, the OFFSET 0 walk: the zero value, and the shape of a
	// leaf that was not probed.
	ShapeWalk ListShape = iota
	// ShapeC3 is the materialized CTE.
	ShapeC3
	// ShapeRecords is R, the records-driven page and count (A3-1).
	ShapeRecords
)

// The bounds of R (ADR-010-A3 A3-3). Like K* they guard a budget every tenant
// shares, so they are computed, never configured.
const (
	// alpha is where R and A2's shapes cost the same: N̂_e = α·|S| (SP-1f).
	alpha = 3.3
	// uCert is the unit count ADR-010-A2 is certified to (A2-7), the threshold
	// of the alert GroupsyncOrgUnitsAboveCertified. A type above α·uCert never
	// gets R, so it does not pay the closure count.
	uCert = 10111
	// uHash is the subtree size from which R never runs: its closure set must
	// stay a hashed SubPlan.
	uHash = 2 * uCert

	// alphaTenths is α in integers, and maxRecordsEstimate the largest N̂_e
	// with N̂_e ≤ α·uCert; comparing with it cannot overflow.
	alphaTenths        int64 = alpha * 10
	maxRecordsEstimate       = alphaTenths * uCert / 10
)

// The constants of driver F (ADR-010-A5 A5-3, A5-4), computed from SP-1h and
// never configured.
const (
	// FStar is the most matches F drives; f is counted up to FStar+1.
	FStar = 2500
	// gamma: one F match costs about five CC tickets.
	gamma = 5
	// tMin is T_min: with m' ≥ γ·T_min the threshold timing can reveal never
	// drops below it. It equals KStarMin (a test asserts it).
	tMin = 1000
	// maxProbedFilters is how many eligible filters the probe counts.
	maxProbedFilters = 3
)

// MatchFilter is an eligible request filter (A5-1): text equality on the
// rfv_text field FieldID. The caller passes only filters that passed the
// masked-field gate and have no open backfill window.
type MatchFilter struct {
	FieldID uuid.UUID
	Value   string
}

// The outcomes of A5-3, and UnderFilterProbeMetric's values.
const (
	outcomeBroad  = "broad"
	outcomeFloor  = "floor"
	outcomeCC     = "cc"
	outcomeFilter = "filter"
)

// filterOutcome applies A5-3 to f and m', in A5-10's order. F is chosen on
// outcomeFilter only.
func filterOutcome(f, m int64) string {
	switch {
	case f > FStar:
		return outcomeBroad
	case m < gamma*tMin:
		return outcomeFloor
	case gamma*f > m:
		return outcomeCC
	}
	return outcomeFilter
}

// recordsCap is ⌈N̂_e/α⌉, the fewest units for which R is chosen.
func recordsCap(estimate int64) int64 { return (10*estimate + alphaTenths - 1) / alphaTenths }

// The clamp of K* (A2-9) and its coefficient c, measured by the A2-12 (a)
// crossover cells. K* is computed, never configured.
const (
	KStarMin = 1000
	KStarMax = 20000
	kStarC   = 0.8
)

// KStar is the density threshold of A2-9: clamp(0.8 × √(page × N̂_e), 1,000,
// 20,000), where page is the page statement's LIMIT. A missing estimate
// (known false) is the floor.
func KStar(page int, estimate int64, known bool) int {
	if !known || page <= 0 || estimate <= 0 {
		return KStarMin
	}
	k := math.Floor(kStarC * math.Sqrt(float64(page)*float64(estimate)))
	return int(min(max(k, KStarMin), KStarMax))
}

// rareType is A2-5a's test: a type with an estimate at most K* is rare. A
// missing estimate is not rare, so the probe runs.
func rareType(estimate int64, known bool, k int) bool {
	return known && estimate <= int64(k)
}

// ListShapes is the shape of each region term of one list request. It lives
// for that request only (A2-5): nothing is cached across requests, so it is
// keyed, by underKey, on the tenant and the bound U alone. The zero value
// renders every region term W0 with the count driven (no probe ran).
type ListShapes struct {
	// rare is A2-5a: W0 for the page and the count, no count driver.
	rare bool
	// fixed renders every region term as shape, whatever was probed.
	fixed bool
	shape ListShape
	// chosen is the shape of each probed leaf; a leaf not in it is W0.
	chosen map[string]ListShape
	// filtered holds i* of each leaf whose count is driver F (A5-6): a leaf's
	// count shape is F when it is here, else R when its shape is R, else CC.
	filtered map[string]MatchFilter
	// fixedMatch, when set, gives every leaf the F count.
	fixedMatch *MatchFilter
}

// WithFilterCount is s with every region term counted by driver F from m. Like
// FixedListShapes it is for the agreement and plan tests.
func (s ListShapes) WithFilterCount(m MatchFilter) ListShapes {
	s.fixedMatch = &m
	return s
}

// filterOf is i* of leaf key when its count is F.
func (s ListShapes) filterOf(key string) (MatchFilter, bool) {
	if s.fixedMatch != nil {
		return *s.fixedMatch, true
	}
	m, ok := s.filtered[key]
	return m, ok
}

// FixedListShapes renders every region term of a list as s, with that shape's
// count (driven, or R's own), as if every probe had chosen it. It is for the agreement tests and
// the bench, which compare each shape's rows with Allows; the list route
// uses ChooseListShapes. Like every shape, it changes SQL text, not rows.
func FixedListShapes(s ListShape) ListShapes { return ListShapes{fixed: true, shape: s} }

// of is the shape of the region term of leaf key.
func (s ListShapes) of(key string) ListShape {
	switch {
	case s.rare:
		return ShapeWalk
	case s.fixed:
		return s.shape
	}
	return s.chosen[key]
}

// regionLeaf is an under leaf that drives a list term: its tenant and U.
type regionLeaf struct {
	key    string
	tenant uuid.UUID
	units  []uuid.UUID
}

// estimateSQL reads N̂_e (A2-9, TICK-1070) in the list's transaction. The
// tenant is filtered explicitly on top of row-level security.
const estimateSQL = `SELECT live_records FROM entity_record_estimates WHERE tenant_id = $1 AND entity_definition_id = $2`

// ProbeStatement is P3 (A2-5) for K = k: the records under the canonical,
// distinct U ($2, a text array) of tenant $1 and entity definition $3, read
// through the closure one unit at a time with a per-unit LATERAL LIMIT, and
// capped at k + 1 in all. It reads at most k + 1 records whatever the size of
// the subtree. It takes no request filter: it measures the region alone
// (A2-6 requirement 1). It is exported so the tests EXPLAIN what runs.
func ProbeStatement(k int) string {
	a := underArgs{tenant: "$1", units: "$2"}
	lim := strconv.Itoa(k + 1)
	return `SELECT count(*) FROM (SELECT 1 FROM ` + regionFrom(a) +
		` CROSS JOIN LATERAL (SELECT 1 FROM records r WHERE r.tenant_id = $1::uuid AND r.entity_definition_id = $3::uuid` +
		` AND r.org_unit_id IS NOT NULL AND r.org_unit_id = acl_d.descendant_id LIMIT ` + lim + `) acl_x LIMIT ` + lim + `) acl_p`
}

// FoldedProbeStatement is the folded probe (A3-2 step 4) for K* = k: the
// closure rows n of the canonical U ($2) of tenant $1, counted up to U_hash
// ($5), and P3 of entity definition $3, only when n picks no R. R is
// $4 ≤ n < $5, with $4 = ⌈N̂_e/α⌉. P3 is an InitPlan that only the ELSE reads,
// so it never executes on an R path. It is exported so the tests run and
// EXPLAIN what ChooseListShapes runs.
func FoldedProbeStatement(k int) string {
	return `SELECT acl_s.n, CASE WHEN acl_s.n >= $4::bigint AND acl_s.n < $5::bigint THEN NULL ELSE (` + ProbeStatement(k) +
		`) END FROM (` + closureCount() + `) acl_s`
}

// filterCounts is the probe's f columns for n filters, bound as (field id,
// value) pairs from $base. OFFSET 0 keeps each count evaluated once.
func filterCounts(base, n int) (from, columns, least string) {
	var subs, cols []string
	for i := range n {
		col := "f" + strconv.Itoa(i+1)
		subs = append(subs, `(SELECT count(*) FROM (SELECT 1 FROM rfv_text WHERE tenant_id = $1::uuid AND field_id = $`+strconv.Itoa(base+2*i)+
			`::uuid AND value = $`+strconv.Itoa(base+2*i+1)+`::text COLLATE "C" LIMIT `+strconv.Itoa(FStar+1)+`) acl_c) AS `+col)
		cols = append(cols, "acl_f."+col)
	}
	columns = strings.Join(cols, ", ")
	return `(SELECT ` + strings.Join(subs, ", ") + ` OFFSET 0) acl_f`, columns, "LEAST(" + columns + ")"
}

// matchCases are m' of A5-5: P3 with both LIMITs at max(k, γ·F*)+1 when
// f ≤ F*, else P3 as it is.
func matchCases(k int, least string) string {
	return `WHEN ` + least + ` <= ` + strconv.Itoa(FStar) + ` THEN (` + ProbeStatement(max(k, gamma*FStar)) + `) ELSE (` + ProbeStatement(k) + `) END`
}

// FilterProbeStatement is P3's statement with n eligible filters, bound from
// $4: the f columns, then m'.
func FilterProbeStatement(k, n int) string {
	from, columns, least := filterCounts(4, n)
	return `SELECT ` + columns + `, CASE ` + matchCases(k, least) + ` FROM ` + from
}

// FilterFoldedStatement is the folded probe with n eligible filters, bound
// from $6: n, the f columns, then m'. P3 is skipped only when n picks R and
// f > F*.
func FilterFoldedStatement(k, n int) string {
	from, columns, least := filterCounts(6, n)
	return `SELECT acl_s.n, ` + columns + `, CASE WHEN acl_s.n >= $4::bigint AND acl_s.n < $5::bigint AND ` + least + ` > ` + strconv.Itoa(FStar) +
		` THEN NULL ` + matchCases(k, least) + ` FROM (` + closureCount() + `) acl_s CROSS JOIN ` + from
}

// closureCount is the folded probe's n, the closure rows of U up to $5.
func closureCount() string {
	return `SELECT count(*) AS n FROM (SELECT 1 FROM ` + regionFrom(underArgs{tenant: "$1", units: "$2"}) + ` LIMIT $5::bigint) acl_z`
}

// ErrProbe wraps a failed P3 or folded probe: the list answers 500 and never falls back to
// another shape (A2-6). Its text names no count, threshold or estimate.
var ErrProbe = errors.New("authz: under list probe failed")

// ChooseListShapes picks the shape of each region term of pol's list for p
// (A2-5, A2-5a, A3-2): it reads N̂_e for (tenant, def), computes K* from the
// page statement's LIMIT, and either applies A2-5a or runs one probe per
// distinct region leaf, in tx, before the page and count statements. pol is
// the policy ResolveUnder bound. With no region term it reads nothing.
//
// filters are the request's eligible filters (A5-1); with none the statements
// are A2's and A3's.
//
// It plans pol without counting a voided policy: ReadListShaped, from the
// same policy, counts it once (D5b).
func ChooseListShapes(ctx context.Context, tx pgx.Tx, pol *Policy, p identity.Principal, def uuid.UUID, page int, filters ...MatchFilter) (ListShapes, error) {
	_, _, leaves := readList(plan(pol, p, OpRead), "r", 0, ListShapes{})
	if len(leaves) == 0 {
		return ListShapes{}, nil
	}
	// The tenant every statement binds is the transaction's, set in
	// app.tenant_id (A2-6 requirement 3); a leaf bound for another tenant
	// is refused, never probed.
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return ListShapes{}, fmt.Errorf("authz: %w", err)
	}
	for _, l := range leaves {
		if l.tenant != tenant {
			return ListShapes{}, fmt.Errorf("%w: a region leaf is bound for another tenant", ErrProbe)
		}
	}
	var estimate int64
	known := true
	if err := tx.QueryRow(ctx, estimateSQL, tenant, def).Scan(&estimate); errors.Is(err, pgx.ErrNoRows) {
		known = false
	} else if err != nil {
		return ListShapes{}, fmt.Errorf("authz: read the record estimate: %w", err)
	}
	k := KStar(page, estimate, known)
	if rareType(estimate, known, k) {
		for range leaves {
			countShape(ctx, ShapeWalk)
		}
		return ListShapes{rare: true}, nil
	}
	filters = slices.Clone(filters)
	slices.SortStableFunc(filters, func(a, b MatchFilter) int { return bytes.Compare(a.FieldID[:], b.FieldID[:]) })
	filters = filters[:min(len(filters), maxProbedFilters)]
	out := ListShapes{chosen: make(map[string]ListShape, len(leaves)), filtered: map[string]MatchFilter{}}
	for _, l := range leaves {
		start := time.Now()
		got, err := probeLeaf(ctx, tx, l, def, estimate, known, k, filters)
		observeProbe(ctx, time.Since(start))
		if err != nil {
			return ListShapes{}, err
		}
		out.chosen[l.key] = got.page
		label := shapeLabel(got.page)
		if got.outcome != "" {
			countFilterProbe(ctx, got.outcome)
		}
		if got.outcome == outcomeFilter {
			out.filtered[l.key] = got.match
			label = shapeLabelFilter
		}
		countShapeLabel(ctx, label)
	}
	return out, nil
}

// leafProbe is what the probe of one leaf picked: the page shape, and with
// eligible filters A5-3's outcome and i*.
type leafProbe struct {
	page    ListShape
	outcome string
	match   MatchFilter
}

// probeLeaf is A3-2 steps 2 to 4 for a leaf of a type that is not rare: the
// folded probe when R is possible, else P3 alone, as in A2-5; with filters,
// the same statement also returns f and m', and A5-3 follows. l is bound for
// the transaction's tenant (ChooseListShapes checked it).
func probeLeaf(ctx context.Context, tx pgx.Tx, l regionLeaf, def uuid.UUID, estimate int64, known bool, k int, filters []MatchFilter) (leafProbe, error) {
	var (
		out    leafProbe
		n      int64
		m      *int64
		err    error
		f      = make([]int64, len(filters))
		folded = known && estimate <= maxRecordsEstimate
	)
	atLeast := recordsCap(estimate)
	switch {
	case len(filters) > 0:
		stmt, args, dest := FilterProbeStatement(k, len(filters)), []any{l.tenant, UUIDTexts(l.units), def}, []any{}
		if folded {
			stmt, args, dest = FilterFoldedStatement(k, len(filters)), append(args, atLeast, int64(uHash)), append(dest, &n)
		}
		for i, fl := range filters {
			args = append(args, fl.FieldID, fl.Value)
			dest = append(dest, &f[i])
		}
		if err = tx.QueryRow(ctx, stmt, args...).Scan(append(dest, &m)...); err != nil {
			err = fmt.Errorf("%w: %w", ErrProbe, err)
		}
	case folded:
		n, m, err = foldedProbe(ctx, tx, l, def, k, atLeast, uHash)
	default:
		m = new(int64)
		if err = tx.QueryRow(ctx, ProbeStatement(k), l.tenant, UUIDTexts(l.units), def).Scan(m); err != nil {
			err = fmt.Errorf("%w: %w", ErrProbe, err)
		}
	}
	if err != nil {
		return leafProbe{}, err
	}
	records := folded && atLeast <= n && n < uHash
	// least is f, and best the index of i*: the first smallest, so a tie picks
	// the lower field id.
	least, best := int64(FStar+1), 0
	for i, v := range f {
		if v < least {
			least, best = v, i
		}
	}
	// m' is needed unless R is chosen and no filter can use F.
	if m == nil && (!records || least <= FStar) {
		return leafProbe{}, fmt.Errorf("%w: the probe returned no value", ErrProbe)
	}
	switch {
	case records:
		out.page = ShapeRecords
	case *m <= int64(k):
		// The page reads min(m', K*+1): above K* it only matters that it is.
		out.page = ShapeC3
	default:
		out.page = ShapeWalk
	}
	if len(filters) > 0 {
		var under int64
		if m != nil {
			under = *m
		}
		out.outcome = filterOutcome(least, under)
		out.match = filters[best]
	}
	return out, nil
}

// foldedProbe runs FoldedProbeStatement for leaf l: the closure count n,
// stopped at below, and P3's value, nil when atLeast ≤ n < below.
func foldedProbe(ctx context.Context, tx pgx.Tx, l regionLeaf, def uuid.UUID, k int, atLeast, below int64) (n int64, m *int64, err error) {
	if err := tx.QueryRow(ctx, FoldedProbeStatement(k), l.tenant, UUIDTexts(l.units), def, atLeast, below).Scan(&n, &m); err != nil {
		return 0, nil, fmt.Errorf("%w: %w", ErrProbe, err)
	}
	return n, m, nil
}
