package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// ListQuery is one page of a list (P3-34). Where is a boolean SQL predicate
// over the records alias r whose placeholders are numbered from $3 (the
// store binds $1 = tenant and $2 = entity definition) and Args are its
// arguments: the caller puts the ACL predicate (authz.CompileRead) and the
// filters in it, and Total counts with exactly this predicate.
type ListQuery struct {
	TenantID, DefinitionID uuid.UUID
	Where                  string
	Args                   []any
	// SortColumn is a column listable accepts.
	SortColumn string
	// OrderColumn, when set, is the column a walked page orders by and the keyset
	// compares in place of SortColumn, which is still selected as the sort key:
	// px_list_at for the updated_at sort of a list with a promoted-field filter
	// (ADR-006-A3 P-1). Only "px_list_at" with the updated_at sort is accepted.
	OrderColumn string
	Desc        bool
	// LeadColumn, when set, is a column the list filters with IS NULL (ADR-013-A2
	// A2-2): a walked page puts r.<LeadColumn> first in its ORDER BY, in the
	// sort's direction, so the planner can walk the index that starts with it.
	// PostgreSQL does not treat IS NULL as fixing the column. It is NULL in every
	// row the page can return, so the order and the keyset do not change. Only
	// the three foreign-key columns are accepted, as for SortColumn; the
	// materialized (C3) forms ignore it.
	LeadColumn string
	// Keyset is a predicate over r placed after Where for the page only, with
	// placeholders numbered after Args; KeysetArgs are its arguments.
	Keyset     string
	KeysetArgs []any
	Limit      int

	// Branches, when it has two or more entries, are mutually exclusive
	// predicates over r (authz.ReadBranches) whose OR is the ACL; Where then
	// holds the filters alone. Each branch is read in index order with its own
	// LIMIT and the branches are merged, so a caller that sees a small share of
	// the tenant does not walk the whole sort index (TICK-644). Their rows and
	// order are those of Where AND (OR of Branches).
	Branches []string
	// CountDrivers, when set, has one entry per branch (or one for Where when
	// there are no branches): a CountDriver with a From drives that term's
	// count from the closure (authz.RegionDriver), so the count reads at most
	// TotalCap+1 records for it whatever the size of the region. The page
	// never uses them.
	CountDrivers []CountDriver
	// CountArgs are bound by the count statement alone, after Args.
	CountArgs []any
	// CountWhere, when set, replaces Where in the count statement, and
	// CountBranches, when set, replaces Branches (one per branch): the same
	// terms with a region leaf in its count form (authz.ListRead), binding
	// the same placeholders as the page's.
	CountWhere    string
	CountBranches []string
	// Materialize, when set, has one entry per page term (per branch, or one
	// for Where): true renders that term C3 (ADR-010-A2 A2-5), its rows read
	// into a MATERIALIZED CTE and then sorted, instead of walked in index
	// order. The rows are the same either way.
	Materialize []bool

	// UnionWhere, when set, is the second arm of ADR-009 D12's UNION ALL
	// shape: the filters' predicate for the records that lack a default in
	// storage and are still queued (or failed) for the backfill, with the ACL
	// predicate merged in the way Where's is (Where itself when Branches is
	// empty). The page is (the page of Where) UNION ALL (the page of
	// UnionWhere): both arms get the same Branches, the same Keyset and the
	// same ORDER BY, and the outer query orders and limits again. The caller
	// makes the arms disjoint (the second one ends in AND NOT <stored>), so
	// nothing is deduplicated. UnionCountWhere replaces UnionWhere in the
	// count, as CountWhere replaces Where. The placeholders of UnionWhere
	// follow those of Where in Args.
	UnionWhere      string
	UnionCountWhere string

	// BudgetCount is set for a list with a data filter (read through its side
	// table): its count runs under CountBudget in SAVEPOINT list_count.
	BudgetCount bool
	// CountDelay and SkipCount are test seams (ADR-006-A2 D-7A2-5): CountDelay
	// sleeps inside every count statement, SkipCount runs no count and leaves the
	// total unknown. The handler copies them only from fields that
	// internal/server/export_test.go sets.
	CountDelay time.Duration
	SkipCount  bool
	// CountBudgetOverride and CountParallel are test seams too (ADR-006-E2
	// E2-4 (3e)). CountBudgetOverride > 0 replaces CountBudget in
	// CountBudgetFor. CountParallel leaves out the count's
	// max_parallel_workers_per_gather = 0 (arm B, "server settings").
	CountBudgetOverride time.Duration
	CountParallel       bool
	// CountHold is a test seam too (TICK-1099 S9): a side count keeps its
	// connection, in flight, for CountHold after its count statement returns,
	// so a test can land a cancel after the count has ended.
	CountHold time.Duration

	// CountDriven, when set, makes the count start from the side table's value
	// index (ADR-006-A4 A4-1). The caller sets it only for a caller that reads
	// every row of the type, a list whose one filter is one side-table field,
	// no Branches, CountDrivers or UnionWhere, and a budgeted count.
	CountDriven *DrivenCount

	// CountIn, when set, runs a budgeted count (BudgetCount) beside the page
	// instead of after it (TICK-1099): List starts the count in a transaction
	// of its own, which CountIn opens on a pool of its own, so the list takes
	// about the longer of the two, not their sum. Under READ COMMITTED the
	// count reads its own snapshot, as it already did as the second statement
	// of the page's transaction. If CountIn has no connection by the time the
	// page is read, List gives up the wait and counts on the page's
	// transaction as before: a full count pool costs time, never a deadlock.
	CountIn CountRunner
}

// CountRunner runs fn in a new transaction scoped to the list's tenant:
// tenancy.InTenantTx with the request principal's tenant, never one from
// client input. It waits for its connection under actx
// (tenancy.AcquireContext) and runs everything else under ctx.
type CountRunner func(ctx, actx context.Context, fn func(pgx.Tx) error) error

// DrivenCount is the driver of ADR-006-A4's count: the side table, the compiled
// field id and the D7 comparison of that field. All of it comes from the plan
// entry the D7 EXISTS is rendered from (A4 S3, S5), never from a client id.
// Every placeholder is one of q.Args: the driver binds nothing of its own.
type DrivenCount struct {
	// Table is the side table (rfv_num, rfv_text, ...).
	Table string
	// FieldArg is the placeholder of the field id, with its cast (D7's).
	FieldArg string
	// Cmp is the D7 comparison over v.value; DedupeCmp is the same text over
	// w.value, the dedupe probe's alias.
	Cmp, DedupeCmp string
	// Shape is the kind of comparison Cmp is; it picks the statement's text.
	Shape DrivenShape
}

// DrivenShape is the kind of comparison a driven count starts from.
type DrivenShape int

const (
	// DrivenEq pins the value: the index returns matches in record order.
	DrivenEq DrivenShape = iota
	// DrivenIn is = ANY over several values.
	DrivenIn
	// DrivenRange is one or two bounds with no equality.
	DrivenRange
)

// CountDriver drives one count term (authz.RegionDriver): From is a FROM
// item, Key the column of it that each driven record's org_unit_id equals.
// A region driver's placeholders are among the term's own, so it binds
// nothing. Col, when set, is the records column Key equals instead of
// org_unit_id: "id" for ADR-010-A5's driver F, whose field and value are in
// ListQuery.CountArgs.
type CountDriver struct {
	From, Key, Col string
}

// TieBreaksOnUpdatedAt reports whether a list sorted by col orders by
// (col, updated_at, id) rather than (col, id): the sort indexes of state and
// the foreign keys end in updated_at DESC, id DESC.
func TieBreaksOnUpdatedAt(col string) bool { return col != "created_at" && col != "updated_at" }

// leadable reports whether col may be ListQuery.LeadColumn.
func leadable(col string) bool {
	switch col {
	case "requester_id", "assignee_id", "assignment_group_id":
		return true
	}
	return false
}

// listable reports whether col is a column a list may order by.
func listable(col string) bool {
	switch col {
	case "created_at", "updated_at", "state", "requester_id", "assignee_id", "assignment_group_id":
		return true
	}
	return false
}

// ListPage is a page of records and, for each, the sort column's text value
// (nil for NULL) that a keyset cursor carries.
type ListPage struct {
	Records  []*Record
	SortKeys []*string
	Total    int64
	// TotalCapped is true when more than TotalCap rows match and Total is TotalCap.
	TotalCapped bool
	// TotalState says what Total means: TotalExact or TotalCapped here.
	TotalState TotalState
	// PageDuration is how long the page statement took, and CountDuration how
	// long the count took, its savepoint included; CountRan is false when no
	// count ran (the first-page shortcut, SkipCount) (ADR-006-A4 A4-5).
	PageDuration, CountDuration time.Duration
	CountRan                    bool
	// CountAcquire is how long a side count (ListQuery.CountIn) waited for
	// its connection and BEGIN; CountSerial is true when a side count was
	// started but never got one, so the count ran on the page's transaction
	// (TICK-1099, C6).
	CountAcquire time.Duration
	CountSerial  bool
	// CountPath is the way a side count went (ADR-006-A6 A6-7); empty when
	// none was started.
	CountPath CountPath
}

// CountPath is the way a list's side count (ListQuery.CountIn) went
// (ADR-006-A6 A6-7).
type CountPath string

const (
	// CountPathLeg means the total came from the count beside the page.
	CountPathLeg CountPath = "leg"
	// CountPathFallback means the side count never got a connection, so the count
	// ran on the page's transaction after the page (A6-3).
	CountPathFallback CountPath = "fallback"
	// CountPathCancelled means a short first page made the count unnecessary and
	// stopped the side count unread (A6-5).
	CountPathCancelled CountPath = "cancelled"
)

// TotalState is how trustworthy ListPage.Total is (ADR-006-A2 A2-1).
type TotalState string

// The states of a list total. TotalUnknown means the count ran out of its time
// budget (CountBudget); the page is complete and the total is null.
const (
	TotalExact   TotalState = "exact"
	TotalCapped  TotalState = "capped"
	TotalUnknown TotalState = "unknown"
)

// TotalCap is the most the list counts: an exact count of a large tenant's
// matches alone misses the list p95 (P3-36), so past it Total is TotalCap and
// TotalCapped is set.
const TotalCap = 1000

// CountBudget is the time a list's count may take before its total is reported
// unknown instead (ADR-006-A2 A2-2). Not a setting. 170 ms is ADR-006-E2 E2-1:
// 350 - 94 - 6 - 35 - 40 = 175, rounded down.
const CountBudget = 170 * time.Millisecond

// List returns up to Limit records of the entity type matching Where and
// Keyset, ordered by SortColumn then id, and the count of rows matching Where
// alone. Row-level security still scopes both statements to the tenant.
func List(ctx context.Context, tx pgx.Tx, q ListQuery) (*ListPage, error) {
	if !listable(q.SortColumn) {
		return nil, fmt.Errorf("records/store: sort column %q is not listable", q.SortColumn)
	}
	// The page runs first and is read to the end (A2-3): a count that runs out
	// of budget then costs the caller only its total.
	sql, pageArgs, err := PageStatement(q)
	if err != nil {
		return nil, err
	}
	var side *sideCount
	if q.CountIn != nil && q.BudgetCount && !q.SkipCount {
		side = startSideCount(ctx, q)
		// Every return below waits for the count: no goroutine and no
		// connection outlives List.
		defer side.stop()
	}
	pageStart := time.Now()
	rows, err := tx.Query(ctx, sql, pageArgs...)
	if err != nil {
		return nil, fmt.Errorf("records/store: list records: %w", err)
	}
	defer rows.Close()
	page := &ListPage{}
	for rows.Next() {
		var key *string
		rec, err := scan(rowWithExtra{rows, &key})
		if err != nil {
			return nil, err
		}
		page.Records = append(page.Records, rec)
		page.SortKeys = append(page.SortKeys, key)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("records/store: list records: %w", err)
	}
	rows.Close()
	page.PageDuration = time.Since(pageStart)

	switch {
	case q.SkipCount:
		page.TotalState = TotalUnknown
	case q.Keyset == "" && len(page.Records) <= q.Limit-1:
		// First-page shortcut (A2-4): Limit is the fetch size, limit+1, so at
		// most limit rows means no next page and the page is the whole result.
		// A count started beside the page is cancelled and its result unread.
		page.Total, page.TotalState = int64(len(page.Records)), TotalExact
		if side != nil {
			page.CountPath = CountPathCancelled
		}
	case side != nil && side.claim():
		// The count is running on its own connection: wait for it.
		if err := side.wait(ctx, page); err != nil {
			return nil, err
		}
		page.CountPath = CountPathLeg
	default:
		// No side count, or it never got a connection: count here, as before.
		page.CountSerial = side != nil
		if side != nil {
			page.CountPath = CountPathFallback
		}
		countStart := time.Now()
		err := countInto(ctx, tx, q, page)
		page.CountDuration, page.CountRan = time.Since(countStart), true
		if err != nil {
			return nil, err
		}
	}
	return page, nil
}

// sideCount is a budgeted count running beside the page (ListQuery.CountIn),
// in a transaction of its own: BEGIN with the tenant, the budget's SET
// LOCALs, the count, ROLLBACK. It needs no savepoint: the settings end with
// the transaction.
type sideCount struct {
	giveUp context.CancelFunc // ends the wait for a connection, nothing else
	done   chan struct{}
	start  time.Time
	// state is sideWaiting until one side moves it: the count's transaction
	// to sideRunning when it has its connection, or List to sideAbandoned
	// when the page is read first. Whoever moves it first decides where the
	// count runs.
	state atomic.Int32

	// mu guards the leg's state machine (ADR-006-A6 S9): legNotSent until
	// the count statement is sent, legInFlight until it has returned, then
	// legEnded. A cancel request is sent only in legInFlight, under mu, so
	// the leg cannot end its transaction and release its connection, to
	// another list, before CancelRequest has returned.
	mu         sync.Mutex
	leg        legState
	cancel     func(context.Context) error // the leg's cancel request, set with legInFlight
	stopping   bool                        // List no longer wants the result: never send it
	cancelSent bool

	// Written by the count's goroutine before done closes.
	total    int64
	unknown  bool
	acquired time.Duration
	dur      time.Duration
	err      error
}

const (
	sideWaiting int32 = iota
	sideRunning
	sideAbandoned
)

type legState int

const (
	legNotSent legState = iota
	legInFlight
	legEnded
)

// errSideDone ends a side count's transaction with ROLLBACK, not COMMIT, once
// its result is read; errSideAbandoned ends one that got its connection after
// List had stopped waiting for it.
var (
	errSideDone      = errors.New("records/store: side count done")
	errSideAbandoned = errors.New("records/store: side count abandoned")
	errSideCancelled = errors.New("records/store: side count cancelled late; connection closed")
)

func startSideCount(ctx context.Context, q ListQuery) *sideCount {
	actx, giveUp := context.WithCancel(ctx)
	s := &sideCount{giveUp: giveUp, done: make(chan struct{}), start: time.Now()}
	go func() {
		defer close(s.done)
		defer giveUp()
		s.err = q.CountIn(ctx, actx, func(tx pgx.Tx) error { return s.run(ctx, tx, q) })
	}()
	return s
}

// run is the count's transaction body.
func (s *sideCount) run(ctx context.Context, tx pgx.Tx, q ListQuery) error {
	if !s.state.CompareAndSwap(sideWaiting, sideRunning) {
		return errSideAbandoned
	}
	s.acquired = time.Since(s.start)
	begun := time.Now()
	defer func() { s.dur = time.Since(begun) }()
	if _, err := tx.Exec(ctx, budgetSettings(q)); err != nil {
		return fmt.Errorf("records/store: open count budget: %w", err)
	}
	s.mu.Lock()
	if s.stopping {
		// A6-5 (a): stopped before it was sent, so it is never sent.
		s.mu.Unlock()
		return errSideAbandoned
	}
	s.cancel, s.leg = tenancy.Canceller(tx), legInFlight
	s.mu.Unlock()
	total, unknown, err := countRow(ctx, tx, q)
	if q.CountHold > 0 {
		time.Sleep(q.CountHold)
	}
	s.mu.Lock()
	s.leg = legEnded
	cancelled := s.cancelSent
	s.mu.Unlock()
	if cancelled {
		// S9 (3), M1 on TICK-1099: once a cancel was sent this connection
		// never goes back to the pool, whatever the count returned. A 57014
		// does not prove the cancel was used up: the count may have hit its
		// own statement_timeout while the cancel was still on its way,
		// through PgBouncer, to whatever the connection runs next. Close it:
		// the ROLLBACK then fails and InTenantTx's Release destroys it.
		_ = tenancy.CloseConn(context.WithoutCancel(ctx), tx)
		return errSideCancelled
	}
	if err != nil {
		return err
	}
	s.total, s.unknown = total, unknown
	return errSideDone
}

// claim reports whether the count got its connection before the page was
// read. When it did not, List gives up the wait and counts on its own
// transaction.
func (s *sideCount) claim() bool {
	if s.state.CompareAndSwap(sideWaiting, sideAbandoned) {
		s.giveUp()
		<-s.done
		return false
	}
	return true
}

// wait waits for the running count and fills page's total from it.
func (s *sideCount) wait(ctx context.Context, page *ListPage) error {
	<-s.done
	page.CountAcquire, page.CountDuration, page.CountRan = s.acquired, s.dur, true
	switch {
	case errors.Is(s.err, errSideDone):
	case ctx.Err() != nil:
		return fmt.Errorf("records/store: count records: %w", ctx.Err())
	case isQueryCanceled(s.err):
		// Out of budget on a live request (A2-2).
		page.Total, page.TotalState = 0, TotalUnknown
		return nil
	default:
		return fmt.Errorf("records/store: count records: %w", s.err)
	}
	fillTotal(page, s.total, s.unknown)
	return nil
}

// stop ends the side count, if it still runs, and waits for its transaction
// to end. A count still waiting for a connection gives up the wait; one in
// flight is stopped with a cancel request (C2), never by cancelling its
// context, which would close the connection. It is safe to call more than
// once.
func (s *sideCount) stop() {
	if s.state.CompareAndSwap(sideWaiting, sideAbandoned) {
		s.giveUp()
	}
	s.mu.Lock()
	s.stopping = true
	if s.leg == legInFlight {
		s.cancelSent = true
		cctx, cancel := context.WithTimeout(context.Background(), cancelRequestTimeout)
		// Best effort: a cancel that fails leaves the count to end at its
		// statement_timeout. mu is held until it returns (S9 (2)).
		_ = s.cancel(cctx)
		cancel()
	}
	s.mu.Unlock()
	<-s.done
}

// cancelRequestTimeout bounds a side count's cancel request.
const cancelRequestTimeout = time.Second

func isQueryCanceled(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "57014"
}

// budgetSettings is the SET LOCALs of a budgeted count: CountBudgetFor(q) as
// whole milliseconds (SET LOCAL takes no parameter), and serial (ADR-006-E2
// E2-2) unless CountParallel.
func budgetSettings(q ListQuery) string {
	stmt := "SET LOCAL statement_timeout = '" + strconv.FormatInt(CountBudgetFor(q).Milliseconds(), 10) + "'"
	if !q.CountParallel {
		stmt += "; SET LOCAL max_parallel_workers_per_gather = 0"
	}
	return stmt
}

// countInto runs the count of q and fills the page's total. With BudgetCount
// the count runs under CountBudget inside SAVEPOINT list_count (A2-2): a 57014
// on a live request leaves the total unknown instead of failing the list.
func countInto(ctx context.Context, tx pgx.Tx, q ListQuery, page *ListPage) error {
	if !q.BudgetCount {
		total, unknown, err := countRow(ctx, tx, q)
		if err != nil {
			return fmt.Errorf("records/store: count records: %w", err)
		}
		fillTotal(page, total, unknown)
		return nil
	}
	// One no-argument Exec: SET LOCAL cannot take a parameter and the value is
	// whole milliseconds. The count runs serial (ADR-006-E2 E2-2): worker start
	// and Gather cost more than they save inside the budget. ROLLBACK TO undoes
	// both settings.
	if _, err := tx.Exec(ctx, "SAVEPOINT list_count; "+budgetSettings(q)); err != nil {
		return fmt.Errorf("records/store: open count budget: %w", err)
	}
	total, unknown, countErr := countRow(ctx, tx, q)
	// Always ROLLBACK TO, never RELEASE: it undoes the SET LOCAL and, after a
	// 57014, returns the aborted transaction to a usable state.
	if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT list_count"); err != nil {
		if countErr != nil {
			return fmt.Errorf("records/store: count records: %w", countErr)
		}
		return fmt.Errorf("records/store: close count budget: %w", err)
	}
	if countErr != nil {
		if ctx.Err() == nil && isQueryCanceled(countErr) {
			page.Total, page.TotalState = 0, TotalUnknown
			return nil
		}
		return fmt.Errorf("records/store: count records: %w", countErr)
	}
	fillTotal(page, total, unknown)
	return nil
}

// countRow runs q's count statement on tx and reads its one row: the total,
// or unknown for A4-2's stale-driver state.
func countRow(ctx context.Context, tx pgx.Tx, q ListQuery) (total int64, unknown bool, err error) {
	// CountArgs (driver F, ADR-010-A5) follow every placeholder of the terms.
	args := append(append([]any{q.TenantID, q.DefinitionID}, q.Args...), q.CountArgs...)
	// The count reads records alone: the joins of the page only add columns (one
	// definition, at most one group per row), so they cannot change the count.
	stmt := CountStatement(q)
	if q.CountDelay > 0 {
		if q.CountDriven != nil {
			stmt = `SELECT c.driven, c.passed FROM (` + stmt + `) c`
		} else {
			stmt = `SELECT c.n FROM (` + stmt + `) c(n)`
		}
		stmt += ` CROSS JOIN LATERAL (SELECT pg_sleep(` + strconv.FormatFloat(q.CountDelay.Seconds(), 'f', 6, 64) + `)) s`
	}
	if q.CountDriven == nil {
		err = tx.QueryRow(ctx, stmt, args...).Scan(&total)
		return total, false, err
	}
	var driven, passed int64
	if err := tx.QueryRow(ctx, stmt, args...).Scan(&driven, &passed); err != nil {
		return 0, false, err
	}
	// A4-2: three states from the one row.
	switch {
	case passed > TotalCap:
		return passed, false, nil
	case driven <= TotalCap:
		return passed, false, nil
	default:
		// 1,001 driver rows and fewer than 1,001 passed: a stale side row.
		return 0, true, nil
	}
}

// fillTotal sets page's total from a count's result.
func fillTotal(page *ListPage, total int64, unknown bool) {
	if unknown {
		page.Total, page.TotalState = 0, TotalUnknown
		return
	}
	setTotal(page, total)
}

func setTotal(page *ListPage, total int64) {
	page.Total, page.TotalCapped, page.TotalState = min(total, TotalCap), total > TotalCap, TotalExact
	if page.TotalCapped {
		page.TotalState = TotalCapped
	}
}

// CountBudgetFor is the statement_timeout of q's budgeted count: CountBudget,
// or CountBudgetOverride when the (3e) arm seam sets it.
func CountBudgetFor(q ListQuery) time.Duration {
	if q.CountBudgetOverride > 0 {
		return q.CountBudgetOverride
	}
	return CountBudget
}

// rowWithExtra scans the record columns plus one trailing text column.
type rowWithExtra struct {
	rows  pgx.Rows
	extra **string
}

func (r rowWithExtra) Scan(dest ...any) error { return r.rows.Scan(append(dest, r.extra)...) }

// PageStatement is the SQL and arguments of the page statement of q. The
// tests EXPLAIN it, so what they check is what List runs.
func PageStatement(q ListQuery) (string, []any, error) {
	if q.OrderColumn != "" && (q.OrderColumn != OrderPxListAt || q.SortColumn != "updated_at") {
		return "", nil, fmt.Errorf("records/store: order column %q is not allowed", q.OrderColumn)
	}
	if q.LeadColumn != "" && !leadable(q.LeadColumn) {
		return "", nil, fmt.Errorf("records/store: lead column %q is not allowed", q.LeadColumn)
	}
	ob := q.SortColumn
	if q.OrderColumn != "" {
		ob = q.OrderColumn
	}
	if !listable(q.SortColumn) {
		return "", nil, fmt.Errorf("records/store: sort column %q is not listable", q.SortColumn)
	}
	args := append(append(append([]any{q.TenantID, q.DefinitionID}, q.Args...), q.KeysetArgs...), q.Limit)
	keyset := ""
	if q.Keyset != "" {
		keyset = " AND " + q.Keyset
	}
	// The only ORDER BY shapes the sort indexes serve (P3-34a/b): descending is
	// the index forward, ascending the same index backward. created_at and
	// updated_at end in id; state and the foreign keys tie-break on updated_at.
	dir, nulls := "ASC", "NULLS LAST"
	if q.Desc {
		dir, nulls = "DESC", "NULLS FIRST"
	}
	order := dir + " " + nulls
	if TieBreaksOnUpdatedAt(q.SortColumn) {
		order += ", r.updated_at " + dir
	}
	order += ", r.id " + dir
	// walkedOrder is what a walked (not materialized) page orders by.
	walkedOrder := "r." + ob + " " + order
	if q.LeadColumn != "" {
		walkedOrder = "r." + q.LeadColumn + " " + dir + " " + nulls + ", " + walkedOrder
	}
	if branched(q) || q.UnionWhere != "" {
		return branchedPage(q, args, keyset, order, walkedOrder), args, nil
	}
	if q.materialize(0) {
		// C3: the term's rows, then sorted; acl_m keeps the alias r so the
		// select list and the ORDER BY read as the walked form's. It names the
		// columns they read, so no other (dormant_data, ADR-015) is carried.
		return `WITH acl_m AS MATERIALIZED (SELECT r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
       r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
       r.data, r.causation_origin_id, r.causation_depth FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND ` + q.Where + keyset + `)
SELECT r.tenant_id, r.id, r.entity_definition_id, d.key, r.version, r.schema_version, r.number, r.state,
       r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
       r.data, r.causation_origin_id, coalesce(r.causation_depth, 0), coalesce(g.deleted_at IS NOT NULL, false),
       r.` + q.SortColumn + `::text FROM acl_m r
JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
LEFT JOIN groups g ON g.tenant_id = r.tenant_id AND g.id = r.assignment_group_id
ORDER BY r.` + q.SortColumn + ` ` + order + ` LIMIT $` + fmt.Sprint(len(args)), args, nil
	}
	return `SELECT r.tenant_id, r.id, r.entity_definition_id, d.key, r.version, r.schema_version, r.number, r.state,
       r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
       r.data, r.causation_origin_id, coalesce(r.causation_depth, 0), coalesce(g.deleted_at IS NOT NULL, false),
       r.` + q.SortColumn + `::text FROM records r
JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
LEFT JOIN groups g ON g.tenant_id = r.tenant_id AND g.id = r.assignment_group_id
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND ` + q.Where + keyset +
		` ORDER BY ` + walkedOrder + ` LIMIT $` + fmt.Sprint(len(args)), args, nil
}

// branched reports whether q is answered branch by branch.
func branched(q ListQuery) bool { return len(q.Branches) > 1 }

// CountStatement counts the rows of q (the tenant, definition, Where and ACL
// predicate), up to TotalCap+1; the tests and the bench EXPLAIN it. With Branches each branch counts apart,
// capped by itself, and the exclusive branches add up. A term with a
// CountDriver (the region branch) is counted from its driver
// (countArm), always, so it reads at most TotalCap+1 records (SP-1d decision
// 1 on TICK-946: K = 1,000 = TotalCap).
func CountStatement(q ListQuery) string {
	w := q.Where
	if q.CountWhere != "" {
		w = q.CountWhere
	}
	where := ` WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND ` + w
	cap1 := fmt.Sprint(TotalCap + 1)
	if d := q.CountDriven; d != nil {
		return drivenCountStatement(d, w, cap1)
	}
	if !branched(q) && q.UnionWhere == "" {
		return `SELECT count(*) FROM ` + countArm(q.driver(0), where, cap1) + ` c`
	}
	// The second arm of a UNION ALL page counts apart too, each arm capped by
	// itself, and the disjoint arms add up (D12: total uses the same shape).
	wheres := []string{where}
	if q.UnionWhere != "" {
		w2 := q.UnionWhere
		if q.UnionCountWhere != "" {
			w2 = q.UnionCountWhere
		}
		wheres = append(wheres, ` WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND `+w2)
	}
	branches := []string{""}
	if branched(q) {
		branches = q.Branches
		if len(q.CountBranches) == len(q.Branches) {
			branches = q.CountBranches
		}
	}
	var arms []string
	for _, wh := range wheres {
		for i, b := range branches {
			if b != "" {
				arms = append(arms, countArm(q.driver(i), wh+` AND `+b, cap1))
			} else {
				arms = append(arms, countArm(q.driver(i), wh, cap1))
			}
		}
	}
	return `SELECT count(*) FROM (SELECT 1 FROM (` + strings.Join(arms, ` UNION ALL `) + `) u LIMIT ` + cap1 + `) c`
}

// drivenCountStatement is ADR-006-A4 A4-1: at most cap1 driver rows from the
// value index, one per record (the first matching array element: the NOT EXISTS
// on a lower ord), each checked against the full count predicate on records.
// The inner LIMIT gives the planner a row goal, so the CTE is an index scan.
//
// For in and a range the value index does not return record order, and the
// planner turns the NOT EXISTS into an anti-join that reads every match first
// (ADR-006-E7). OFFSET 0 stops that pull-up (PostgreSQL 16
// simplify_EXISTS_query), so the dedupe is one probe per driver row. A range is
// also ordered as rfv_<t>_value, which keeps a broad one on that index; in is
// not, because PostgreSQL 16 would sort every match to order = ANY (TICK-1299).
func drivenCountStatement(d *DrivenCount, countWhere, cap1 string) string {
	var pin, order string
	if d.Shape != DrivenEq {
		pin = ` OFFSET 0`
	}
	if d.Shape == DrivenRange {
		order = ` ORDER BY v.value, v.record_id`
	}
	return `WITH d AS MATERIALIZED (SELECT v.record_id FROM ` + d.Table + ` v WHERE v.tenant_id = $1 AND v.field_id = ` + d.FieldArg +
		` AND ` + d.Cmp + ` AND NOT EXISTS (SELECT 1 FROM ` + d.Table + ` w WHERE w.tenant_id = v.tenant_id AND w.record_id = v.record_id AND w.field_id = v.field_id AND w.ord < v.ord AND ` + d.DedupeCmp +
		pin + `)` + order + ` LIMIT ` + cap1 + `) SELECT (SELECT count(*) FROM d) AS driven, count(*) AS passed FROM d CROSS JOIN LATERAL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND r.id = d.record_id AND ` +
		countWhere + `) x`
}

// countArm is one capped count term over records filtered by where. Driven,
// it is P3: the driver's units and closure, then for each closure descendant
// a LATERAL read of that unit's records (records_org_unit), every one also
// meeting where, so the term's rows are exactly where's and the cap stops
// the read early.
//
// With Col "id" it is ADR-010-A5's driver F: the distinct records holding a
// value, each fetched by primary key. The inner LIMIT is the fence: it stops
// PostgreSQL from merging the LATERAL subquery into the outer one, so records
// can only be the inner side of a nested loop. Do not remove it.
func countArm(d CountDriver, where, cap1 string) string {
	if d.From == "" {
		return `(SELECT 1 FROM records r` + where + ` LIMIT ` + cap1 + `)`
	}
	col := d.Col
	if col == "" {
		col = "org_unit_id"
	}
	return `(SELECT 1 FROM ` + d.From + ` CROSS JOIN LATERAL (SELECT 1 FROM records r` + where +
		` AND r.` + col + ` = ` + d.Key + ` LIMIT ` + cap1 + `) acl_x LIMIT ` + cap1 + `)`
}

// driver is the count driver of term i, or none.
func (q ListQuery) driver(i int) CountDriver {
	if i < len(q.CountDrivers) {
		return q.CountDrivers[i]
	}
	return CountDriver{}
}

// materialize reports whether page term i renders C3.
func (q ListQuery) materialize(i int) bool { return i < len(q.Materialize) && q.Materialize[i] }

// branchedPage is the page statement of a branched q: one arm per branch, each
// ordered and limited by the index it can use, merged by the outer ORDER BY
// and LIMIT, then joined to the definition and group of the at most Limit rows.
func branchedPage(q ListQuery, args []any, keyset, order, walkedOrder string) string {
	limit := `LIMIT $` + fmt.Sprint(len(args))
	cols := `r.tenant_id, r.id, r.entity_definition_id, r.version, r.schema_version, r.number, r.state,
  r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
  r.data, r.causation_origin_id, r.causation_depth, r.` + q.SortColumn + ` AS sort_key`
	// One arm per branch, and with a UnionWhere the same again over its
	// predicate (ADR-009 D12). A page that is not branched has one "branch"
	// with no predicate of its own: the ACL is in Where.
	branches := q.Branches
	if !branched(q) {
		branches = []string{""}
	}
	wheres := []string{q.Where}
	if q.UnionWhere != "" {
		wheres = append(wheres, q.UnionWhere)
	}
	var arms []string
	for _, w := range wheres {
		for i, b := range branches {
			pred := w
			if b != "" {
				pred += ` AND ` + b
			}
			term := `SELECT ` + cols + ` FROM records r
WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND ` + pred + keyset
			if q.materialize(i) {
				// C3: the branch's rows, then sorted, never walked.
				// It sorts by SortColumn, not the walked order: a P-1 page's rows all have px_list_at = updated_at.
				arms = append(arms, `(WITH acl_m AS MATERIALIZED (`+term+`) SELECT * FROM acl_m r ORDER BY r.`+q.SortColumn+` `+order+` `+limit+`)`)
				continue
			}
			arms = append(arms, `(`+term+` ORDER BY `+walkedOrder+` `+limit+`)`)
		}
	}
	outer := strings.NewReplacer("r.updated_at", "updated_at", "r.id", "id").Replace(order)
	// The sort column's ORDER BY term leads; order starts with its direction.
	return `SELECT x.tenant_id, x.id, x.entity_definition_id, d.key, x.version, x.schema_version, x.number, x.state,
       x.requester_id, x.assignee_id, x.assignment_group_id, x.org_unit_id, x.created_by, x.created_at, x.updated_at,
       x.data, x.causation_origin_id, coalesce(x.causation_depth, 0), coalesce(g.deleted_at IS NOT NULL, false),
       x.sort_key::text FROM (
` + strings.Join(arms, "\nUNION ALL\n") + `
ORDER BY sort_key ` + outer + ` ` + limit + `
) x
JOIN entity_definitions d ON d.tenant_id = x.tenant_id AND d.id = x.entity_definition_id
LEFT JOIN groups g ON g.tenant_id = x.tenant_id AND g.id = x.assignment_group_id
ORDER BY x.sort_key ` + strings.NewReplacer("updated_at", "x.updated_at", "id", "x.id").Replace(outer)
}

// OrderPxListAt is the one OrderColumn a list accepts: px_list_at, the list sort
// key of a record that holds a promoted slot (ADR-006-A3 A3-1, P-1). It equals
// updated_at wherever a slot is set, so the page orders by the slot indexes'
// own (px_list_at, id) and still selects updated_at as the sort key.
const OrderPxListAt = "px_list_at"
