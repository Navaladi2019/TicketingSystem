package server

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
)

// The R-a watch (ADR-006-A1 A1-4, TICK-1007): every list with a data filter is
// timed into one histogram labelled by row_acl and phase only, and one over
// slowDataFilterList writes one log line naming the tenant and the type.
// Neither carries a field name, a field id or a filter value.

// slowDataFilterList is the A1 band line; a data-filter list slower than this
// writes "records list slow". Only WithSlowListThreshold (tests) replaces it.
const slowDataFilterList = 350 * time.Millisecond

// The phase attribute of the histogram (ADR-006-A4 A4-5, plan D-7A4-2).
// request is the whole list, the observation the R-a alert reads; page and
// count are the store's two statements. The edge phases (serve, auth, write,
// acquire) are in records_list_edge.go (TICK-1306).
const (
	phaseRequest = "request"
	phasePage    = "page"
	phaseCount   = "count"
	// phaseCountAcquire is a side count's acquire and BEGIN, observed when
	// the count ran beside the page; phaseCountSerial is the count of a list
	// whose side count never got a connection, so its observation count is
	// the number of serial fallbacks (TICK-1099 C6).
	phaseCountAcquire = "count_acquire"
	phaseCountSerial  = "count_serial"
)

// dataFilterMetric is exported by the Prometheus exporter, which adds the unit
// suffix, as nava_records_list_data_filter_seconds.
const dataFilterMetric = "nava.records.list.data_filter"

// dataFilterBuckets are the histogram edges in seconds. 0.35 must stay an
// edge: the R-a alert reads le="0.35" (TICK-1008). The 25 ms steps from 50 to
// 200 ms resolve the 150 ms cells (TICK-1306).
func dataFilterBuckets() []float64 {
	return []float64{0.025, 0.05, 0.075, 0.1, 0.125, 0.15, 0.175, 0.2, 0.25, 0.35, 0.5, 1, 2}
}

// noDataFilterMetric is exported as nava_records_list_no_data_filter_seconds:
// lists with no filter at all, the kit's no-filter controls (TICK-1310). Same
// labels, phases and buckets as dataFilterMetric, but its own instrument, so
// the R-a alert never reads it.
const noDataFilterMetric = "nava.records.list.no_data_filter"

// newNoDataFilterHistogram registers nava_records_list_no_data_filter_seconds.
func newNoDataFilterHistogram(mp metric.MeterProvider) (metric.Float64Histogram, error) {
	return mp.Meter("github.com/Navaladi2019/TicketingSystem/internal/server").Float64Histogram(
		noDataFilterMetric,
		metric.WithDescription("Duration of record lists with no filter at all, by phase and by whether the row ACL narrows the list (TICK-1310; the phases of ADR-006-A4 A4-5). No tenant, entity, field or value label."),
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(dataFilterBuckets()...))
}

// newDataFilterHistogram registers nava_records_list_data_filter_seconds.
func newDataFilterHistogram(mp metric.MeterProvider) (metric.Float64Histogram, error) {
	return mp.Meter("github.com/Navaladi2019/TicketingSystem/internal/server").Float64Histogram(
		dataFilterMetric,
		metric.WithDescription("Duration of record lists with at least one data-field filter, from the start of the handler to the response, by whether the row ACL narrows the list (ADR-006-A1 A1-4). No tenant, entity, field or value label."),
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(dataFilterBuckets()...))
}

// countPathMetric is exported as nava_records_list_count_path_total
// (ADR-006-A6 A6-7): one per list whose count was started beside its page,
// by the path it took. R-A6-2 reads the cancelled share.
const countPathMetric = "nava.records.list.count_path"

// newCountPathCounter registers nava_records_list_count_path_total.
func newCountPathCounter(mp metric.MeterProvider) (metric.Int64Counter, error) {
	return mp.Meter("github.com/Navaladi2019/TicketingSystem/internal/server").Int64Counter(
		countPathMetric,
		metric.WithDescription("Record lists whose budgeted count was started beside the page, by the path it took: leg, fallback (counted after the page) or cancelled (a short first page stopped it) (ADR-006-A6 A6-7). No tenant, entity, field or value label."))
}

// observeCountPath adds page's side-count path to the counter. A failed
// list, or one with no side count, adds nothing.
func (h *handlers) observeCountPath(ctx context.Context, page *pipeline.ListPage) {
	if h.listCountPath == nil || page == nil || page.CountPath == "" {
		return
	}
	h.listCountPath.Add(ctx, 1, metric.WithAttributes(attribute.String("path", string(page.CountPath))))
}

// dataFilterList is what the list handler learns about one data-filter list
// that reached its query. The field names stay in the plan: only the
// operators are kept.
type dataFilterList struct {
	tenantID     uuid.UUID
	definitionID uuid.UUID
	ops          string
	// storage is side, slot or mixed (see storageOf).
	storage string
	rowACL  bool
	// count is the store's capped total; nil when it has none (a timeout,
	// another store error, or a count out of budget).
	count *int64
	// page and countDur are the store's statement durations (ADR-006-A4 A4-5);
	// counted is false when no count ran.
	page, countDur time.Duration
	counted        bool
	// countAcquire is a side count's wait for its connection and BEGIN;
	// countSerial is a side count that never got one and ran after the page
	// (TICK-1099 C6). Zero and false when no side count was started.
	countAcquire time.Duration
	countSerial  bool
	// noFilter is a list with no filter at all (TICK-1310): it is timed into
	// listNoDataFilter and never writes the slow line.
	noFilter bool
}

// newDataFilterList reads the parts of a list the watch may name. page is nil
// when the store failed.
func newDataFilterList(tenantID, definitionID uuid.UUID, pl *listPlan, rowACL bool, page *pipeline.ListPage) *dataFilterList {
	l := &dataFilterList{tenantID: tenantID, definitionID: definitionID, ops: dataFilterOps(pl.filters), storage: storageOf(pl.filters), rowACL: rowACL}
	if page != nil && page.TotalState != pipeline.TotalUnknown {
		n := page.Total
		l.count = &n
	}
	return l
}

// isDataFilterList reports whether the plan filters on a data field, through
// the index; only such a list is in the R-a watch.
func (pl *listPlan) isDataFilterList() bool { return pl.hasIndexFilter() }

// isNoFilterList reports whether the plan has no filter at all, system columns
// included: the kit's no-filter control (TICK-1310).
func (pl *listPlan) isNoFilterList() bool { return len(pl.filters) == 0 }

// listHistogram is the histogram a watched list records into: the
// no-data-filter one for a list with no filter, else the data-filter one.
func (h *handlers) listHistogram(noFilter bool) metric.Float64Histogram {
	if noFilter {
		return h.listNoDataFilter
	}
	return h.listDataFilter
}

// dataFilterOps names the operators of the data filters, comma-joined and
// sorted: eq, in, lt, lte, gt, gte, or range for a field with both a lower
// and an upper bound. It never returns a field name.
func dataFilterOps(filters []listFilter) string {
	byProp := map[string][]string{}
	for _, f := range filters {
		if f.col == "" {
			byProp[f.prop] = append(byProp[f.prop], f.op)
		}
	}
	var out []string
	add := func(op string) {
		if !slices.Contains(out, op) {
			out = append(out, op)
		}
	}
	for _, ops := range byProp {
		lower := slices.ContainsFunc(ops, func(o string) bool { return o == "gt" || o == "gte" })
		upper := slices.ContainsFunc(ops, func(o string) bool { return o == "lt" || o == "lte" })
		for _, op := range ops {
			switch {
			case lower && upper && (op == "gt" || op == "gte" || op == "lt" || op == "lte"):
				add("range")
			default:
				add(op)
			}
		}
	}
	slices.Sort(out)
	return strings.Join(out, ",")
}

// storageOf says where the data filters of a list read: "slot" when every one
// is on a promoted slot, "side" when every one is on a side table, "mixed"
// otherwise (ADR-006-A3 D-7A3-8). It never returns a field name or id.
func storageOf(filters []listFilter) string {
	var slots, sides int
	for _, f := range filters {
		if f.col != "" || f.idx == nil {
			continue
		}
		if f.idx.Storage == fieldindex.StorageSlot {
			slots++
		} else {
			sides++
		}
	}
	switch {
	case slots > 0 && sides > 0:
		return "mixed"
	case slots > 0:
		return "slot"
	default:
		return "side"
	}
}

// observeDataFilterList records l's duration d and, for a data-filter list
// past the slow line, writes one "records list slow" line.
func (h *handlers) observeDataFilterList(ctx context.Context, d time.Duration, l *dataFilterList) {
	if hist := h.listHistogram(l.noFilter); hist != nil {
		rec := func(phase string, d time.Duration) {
			hist.Record(ctx, d.Seconds(), metric.WithAttributes(
				attribute.String("row_acl", strconv.FormatBool(l.rowACL)), attribute.String("phase", phase)))
		}
		rec(phaseRequest, d)
		// A list the store never ran (a refusal after the watch began) has no page.
		if l.page > 0 {
			rec(phasePage, l.page)
		}
		if l.counted {
			rec(phaseCount, l.countDur)
			switch {
			case l.countSerial:
				rec(phaseCountSerial, l.countDur)
			case l.countAcquire > 0:
				rec(phaseCountAcquire, l.countAcquire)
			}
		}
	}
	if l.noFilter {
		return
	}
	slow := slowDataFilterList
	if h.slowListAfter != nil {
		slow = *h.slowListAfter
	}
	if d > slow && h.log != nil {
		h.log.LogAttrs(ctx, slog.LevelWarn, "records list slow", slowListAttrs(l, d)...)
	}
}

// slowListAttrs are every attribute of the slow line, built in one place so a
// new one is reviewed against the A1-4 list: tenant, type, operators, row_acl,
// storage, the capped count and the duration. storage is "slot" when every data
// filter is on a promoted slot, "side" when every one is on a side table and
// "mixed" otherwise (ADR-006-A3 D-7A3-8). Never a filter value, a field name or
// id, the query string or a record id.
func slowListAttrs(l *dataFilterList, d time.Duration) []slog.Attr {
	attrs := []slog.Attr{
		slog.String("tenant_id", l.tenantID.String()),
		slog.String("entity_definition_id", l.definitionID.String()),
		slog.String("op", l.ops),
		slog.Bool("row_acl", l.rowACL),
		slog.String("storage", l.storage),
	}
	if l.count != nil {
		attrs = append(attrs, slog.Int64("count", *l.count))
	}
	return append(attrs, slog.Int64("duration_ms", d.Milliseconds()))
}
