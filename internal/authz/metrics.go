package authz

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// PolicyInvalidMetric counts the policies the planner voided, once per
// evaluation (ADR-010 D5b, R7). An evaluation is one plan: one Allows, one
// CompileRead, one ReadBranches or one ReadPredicate call. The list read path
// uses ReadPredicate, so a list request counts each voided policy once. A
// write (ACL.CanWrite) evaluates the before and the after row separately, so
// an update counts a voided write policy twice and a create once. The Prometheus exporter adds the _total
// suffix: authz_policy_invalid_total{entity_type}. It carries no tenant
// (TICK-93): the log line does not either, and an operator finds the tenant
// by the entity type and the version.
const PolicyInvalidMetric = "authz.policy.invalid"

// ReadBranchesFallbackMetric counts the ReadBranches and ReadPredicate calls
// whose plan has more branches than the SP-2 threshold (ReadBranchThreshold), so
// the list falls back to CompileRead's OR form (ADR-010 D6). One call counts
// once. Prometheus: authz_read_branches_fallback_total{entity_type}. No tenant,
// as for authz_policy_invalid_total. It should stay at zero: the D6 check at
// planning confirms no published document is above the threshold
// (ReadBranchBound), so a rise means a document published since needs a look.
const ReadBranchesFallbackMetric = "authz.read_branches.fallback"

// PolicyRefMissingMetric counts the workflow policy tests that named no policy
// (ADR-010 D9): the record's entity type is not the reference's, or the type
// has no published policy of that name. It denies, is audited, and should stay
// at zero. Prometheus: authz_policy_ref_missing_total{entity_type}, the label
// the record's own entity type, never a name from a request or a tenant.
const PolicyRefMissingMetric = "authz.policy_ref.missing"

// UnderListShapeMetric counts the region terms of list requests by the page
// shape chosen (ADR-010-A2 A2-10, ADR-010-A3 A3-8): shape="c3", "walk" or
// "records", A2-5a's rare-type shortcut counted as walk. A term whose count is
// driver F is counted again under "filter" (A5-10), so the sum over shape no
// longer equals the number of terms. Prometheus: authz_under_list_shape_total{shape}.
// No tenant, user, unit, count or K* attribute: the shape is the only one.
const UnderListShapeMetric = "authz.under_list_shape"

// UnderProbeMetric is the duration of each P3 or folded probe in seconds
// (A2-10, A3-8), with no attribute at all. Prometheus: authz_under_probe_seconds.
const UnderProbeMetric = "authz_under_probe_seconds"

// UnderFilterProbeMetric counts the probed region terms of lists with an
// eligible filter by A5-3's outcome (ADR-010-A5 A5-10): outcome="filter",
// "cc", "broad" or "floor". No tenant, user, field or value attribute.
// Prometheus: authz_under_filter_probe_total{outcome}.
const UnderFilterProbeMetric = "authz.under_filter_probe"

// The values of UnderListShapeMetric's shape attribute.
const (
	shapeLabelC3      = "c3"
	shapeLabelWalk    = "walk"
	shapeLabelRecords = "records"
	shapeLabelFilter  = "filter"
)

//nolint:gochecknoglobals // one process-wide counter, set once at start (RegisterMetrics)
var filterProbeCounter atomic.Pointer[metric.Int64Counter]

//nolint:gochecknoglobals // one process-wide counter, set once at start (RegisterMetrics)
var shapeCounter atomic.Pointer[metric.Int64Counter]

//nolint:gochecknoglobals // one process-wide histogram, set once at start (RegisterMetrics)
var probeHistogram atomic.Pointer[metric.Float64Histogram]

// refMissingCounter is the registered PolicyRefMissingMetric counter; nil
// records nothing.
//
//nolint:gochecknoglobals // one process-wide counter, set once at start (RegisterMetrics)
var refMissingCounter atomic.Pointer[metric.Int64Counter]

// invalidCounter is the registered counter; nil records nothing. Allows and
// CompileRead are pure functions called from many places, so the counter is
// registered once per process (RegisterMetrics) rather than passed in.
//
//nolint:gochecknoglobals // one process-wide counter, set once at start (RegisterMetrics)
var invalidCounter atomic.Pointer[metric.Int64Counter]

// fallbackCounter is the registered ReadBranchesFallbackMetric counter; nil
// records nothing.
//
//nolint:gochecknoglobals // one process-wide counter, set once at start (RegisterMetrics)
var fallbackCounter atomic.Pointer[metric.Int64Counter]

// RegisterMetrics registers the authorizer's metrics on mp. A process that
// evaluates policies calls it once at start; until it does, nothing is
// counted (the log line is still written).
func RegisterMetrics(mp metric.MeterProvider) error {
	meter := mp.Meter("github.com/Navaladi2019/TicketingSystem/internal/authz")
	c, err := meter.Int64Counter(PolicyInvalidMetric,
		metric.WithDescription("Access policies voided by the planner because a node is invalid (unresolved ref, cycle, cap, unavailable kind), once per evaluation (ADR-010 D5b)."))
	if err != nil {
		return fmt.Errorf("authz: %s: %w", PolicyInvalidMetric, err)
	}
	f, err := meter.Int64Counter(ReadBranchesFallbackMetric,
		metric.WithDescription("List reads whose access predicate has more branches than the SP-2 threshold and so use the OR form (ADR-010 D6)."))
	if err != nil {
		return fmt.Errorf("authz: %s: %w", ReadBranchesFallbackMetric, err)
	}
	m, err := meter.Int64Counter(PolicyRefMissingMetric,
		metric.WithDescription("Workflow policy tests that named a missing entity type or policy and so denied (ADR-010 D9)."))
	if err != nil {
		return fmt.Errorf("authz: %s: %w", PolicyRefMissingMetric, err)
	}
	sh, err := meter.Int64Counter(UnderListShapeMetric,
		metric.WithDescription("Region terms of list requests by the page shape the probe chose, c3, walk or records; a term counted by driver F is also counted as filter, so the sum exceeds the terms (ADR-010-A2 A2-5, A2-10; A3-8; A5-10). No tenant label."))
	if err != nil {
		return fmt.Errorf("authz: %s: %w", UnderListShapeMetric, err)
	}
	ph, err := meter.Float64Histogram(UnderProbeMetric,
		metric.WithDescription("Duration of the region probe of a list request, P3 or the folded probe (ADR-010-A2 A2-5, A2-10; ADR-010-A3 A3-8). No label."),
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(0.0005, 0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1))
	if err != nil {
		return fmt.Errorf("authz: %s: %w", UnderProbeMetric, err)
	}
	fp, err := meter.Int64Counter(UnderFilterProbeMetric,
		metric.WithDescription("Region terms of lists with an eligible filter by the filter probe's outcome, filter, cc, broad or floor (ADR-010-A5 A5-10). No tenant, field or value label."))
	if err != nil {
		return fmt.Errorf("authz: %s: %w", UnderFilterProbeMetric, err)
	}
	filterProbeCounter.Store(&fp)
	shapeCounter.Store(&sh)
	probeHistogram.Store(&ph)
	refMissingCounter.Store(&m)
	invalidCounter.Store(&c)
	fallbackCounter.Store(&f)
	return nil
}

// countVoided records one evaluation of each voided policy in planned.
func countVoided(pol *Policy, planned []plannedPolicy) {
	for _, pp := range planned {
		if pp.err != nil {
			countInvalid(pol, pp)
		}
	}
}

// countInvalid records one evaluation of a voided policy.
func countInvalid(pol *Policy, pp plannedPolicy) {
	var rule string
	var pe *PlanError
	if errors.As(pp.err, &pe) {
		rule = pe.Rule
	}
	// Allows and CompileRead take no context; the request's is not at hand.
	ctx := context.Background()
	slog.WarnContext(ctx, "authz: access policy voided, it grants nothing",
		slog.String("entity_type", pol.EntityType), slog.Int("version", pol.Version),
		slog.String("policy", pp.name), slog.String("problem", rule))
	if c := invalidCounter.Load(); c != nil {
		(*c).Add(ctx, 1, metric.WithAttributes(attribute.String("entity_type", pol.EntityType)))
	}
}

// countReadFallback records one read that fell back to CompileRead because its
// plan is above the SP-2 total-branch threshold.
func countReadFallback(pol *Policy) {
	if c := fallbackCounter.Load(); c != nil {
		(*c).Add(context.Background(), 1, metric.WithAttributes(attribute.String("entity_type", pol.EntityType)))
	}
}

// countRefMissing records one workflow policy test that named no policy.
func countRefMissing(ctx context.Context, entityType string) {
	if c := refMissingCounter.Load(); c != nil {
		(*c).Add(ctx, 1, metric.WithAttributes(attribute.String("entity_type", entityType)))
	}
}

// countShape records one region term's page shape.
func countShape(ctx context.Context, s ListShape) { countShapeLabel(ctx, shapeLabel(s)) }

// shapeLabel is s as the shape attribute.
func shapeLabel(s ListShape) string {
	label := shapeLabelWalk
	switch s {
	case ShapeC3:
		label = shapeLabelC3
	case ShapeRecords:
		label = shapeLabelRecords
	case ShapeWalk:
	}
	return label
}

// countShapeLabel records one region term under label.
func countShapeLabel(ctx context.Context, label string) {
	if c := shapeCounter.Load(); c != nil {
		(*c).Add(ctx, 1, metric.WithAttributes(attribute.String("shape", label)))
	}
}

// countFilterProbe records one filter probe's outcome.
func countFilterProbe(ctx context.Context, outcome string) {
	if c := filterProbeCounter.Load(); c != nil {
		(*c).Add(ctx, 1, metric.WithAttributes(attribute.String("outcome", outcome)))
	}
}

// observeProbe records one P3's duration.
func observeProbe(ctx context.Context, d time.Duration) {
	if h := probeHistogram.Load(); h != nil {
		(*h).Record(ctx, d.Seconds())
	}
}
