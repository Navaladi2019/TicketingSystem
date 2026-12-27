package server

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/read"
	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
)

// OperatorPrefix is the prefix routeAuth sends to the operator authentication,
// so the write-chain tripwire classifies routes the way the handler does.
const OperatorPrefix = operatorPrefix

// SecretRoutes are the routes registered with idempotency.SecretRoutes.
func SecretRoutes() []string { return secretRoutes() }

// WithClock sets the clock of the portal's and the outside users' limits.
func WithClock(now func() time.Time) Option { return func(o *options) { o.clock = now } }

// WithHistoryCap sets the record-history cap and a hook that receives the
// number of audit rows each history read returned (P5-17-fu2, TICK-542).
func WithHistoryCap(limit int, rows func(int)) Option {
	return func(o *options) { o.historyCap, o.historyRows = limit, rows }
}

// WithLinkCap sets the most links a links read returns before it reports
// truncated (TICK-1243).
func WithLinkCap(n int) Option { return func(o *options) { o.linkCap = n } }

// WithImpactSets lowers the cap on membership sets of an access dry run, so a
// test reaches the approximate counts with a few users (TICK-1421).
func WithImpactSets(n int) Option { return func(o *options) { o.impactSets = n } }

// WithImpactFold calls f in every access dry run, after its transaction and
// before it counts, so a test can hold, cancel or break one (TICK-1421).
func WithImpactFold(f func(ctx context.Context, tenant uuid.UUID)) Option {
	return func(o *options) { o.onImpactFold = f }
}

// WithLinkPageSize sets how many raw links a links read checks per round, so a
// test can reach the paging path with a few links.
func WithLinkPageSize(n int) Option { return func(o *options) { o.linkPageSize = n } }

// WithAuditMasker replaces the audit masker, so a test can make it fail.
func WithAuditMasker(m read.Masker) Option { return func(o *options) { o.auditMasker = m } }

// WithExportPaging sets the audit export's page size and a hook called inside
// each page's transaction with its start time and statement_timeout.
func WithExportPaging(pageSize int, onPage func(time.Time, string)) Option {
	return func(o *options) { o.exportPageSize, o.exportOnPage = pageSize, onPage }
}

// ExistsTermForTest is the EXISTS the list compiles for a ready data filter
// on the field fieldID of value type vt: its SQL with placeholders from $1
// and its arguments in order. The pushdown test EXPLAINs the real text.
func ExistsTermForTest(vt fieldindex.ValueType, fieldID uuid.UUID, op string, values ...any) (string, []any) {
	var args []any
	next := func(v any, cast string) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args)) + "::" + cast
	}
	return existsTerm([]listFilter{{prop: "f", op: op, values: values, idx: &pipeline.IndexField{ID: fieldID, ValueType: vt}}}, next), args
}

// WithCountDelay makes every list count statement sleep d (ADR-006-A2 D-7A2-5).
func WithCountDelay(d time.Duration) Option { return func(o *options) { o.countDelay = d } }

// WithSlowListThreshold replaces the 350 ms past which a data-filter list
// writes its "records list slow" line; 0 makes every one slow.
func WithSlowListThreshold(d time.Duration) Option {
	return func(o *options) { o.slowListAfter = &d }
}

// WithListStatement hands every list's page statement and arguments to f, so a
// test can EXPLAIN what the request ran (ADR-009 D12).
func WithListStatement(f func(sql string, args []any)) Option {
	return func(o *options) { o.listStatement = f }
}

// WithCountArm sets the (3e) arm: budget > 0 replaces CountBudget, parallel
// keeps max_parallel_workers_per_gather at the server value inside the count
// (ADR-006-E2 E2-4). WithCountArm(0, false) is the shipped behaviour.
func WithCountArm(budget time.Duration, parallel bool) Option {
	return func(o *options) { o.countBudgetOverride, o.countParallel = budget, parallel }
}

// WithListQuery hands every list's ListQuery and its rendered data-filter
// term to f, so the TICK-1108 spike can render candidate shapes over the real
// ACL predicate and arguments.
func WithListQuery(f func(lq pipeline.ListQuery, filter string)) Option {
	return func(o *options) { o.listQuery = f }
}

// WithSkipCount makes lists run no count; their total is unknown.
func WithSkipCount() Option { return func(o *options) { o.skipCount = true } }

// AddOrgUnitMasks is addOrgUnitMasks, so a test can call it in a transaction.
var AddOrgUnitMasks = addOrgUnitMasks //nolint:gochecknoglobals // test-only alias of an unexported function

// CallerTimeZoneErr runs callerNames against pool for p and reports whether
// it failed with errTenantTimeZoneMissing (ADR-013-E2 E2-3), and any other error.
func CallerTimeZoneErr(ctx context.Context, pool *pgxpool.Pool, p identity.Principal) (missing bool, err error) {
	h := &handlers{pool: pool}
	_, _, _, _, err = h.callerNames(ctx, p)
	return errors.Is(err, errTenantTimeZoneMissing), err
}

// NoStoreAPI exposes the Cache-Control wrapper so a test can drive statuses
// the real routes reach only with a database (TICK-1527).
func NoStoreAPI(h http.Handler) http.Handler { return noStoreAPI(h) }

// TenantListTransactionReadOnly runs SHOW transaction_read_only through the
// handler's own list transaction (tenantListRead) and returns the answer.
func TenantListTransactionReadOnly(ctx context.Context, p *pgxpool.Pool) (string, error) {
	h := &handlers{tenantListPool: p}
	var got string
	err := h.tenantListRead(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SHOW transaction_read_only").Scan(&got)
	})
	return got, err
}
