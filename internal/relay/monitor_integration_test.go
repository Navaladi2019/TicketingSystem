//go:build integration

// The relay's outage gauges and the claim limit (ADR-027 D6, contract C1)
// against a real PostgreSQL as nava_relay (see relay_integration_test.go).

package relay

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
)

// backlogRow is an unsent outbox row: due is its available_at and age its
// created_at, both as how long ago.
type backlogRow struct {
	tenant   uuid.UUID
	kind     string
	start    bool // target_key names the row itself, else another start
	due, age time.Duration
	attempts int
}

func addRow(t *testing.T, conn *pgx.Conn, r backlogRow) uuid.UUID {
	t.Helper()
	id, target := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	if r.kind == "" {
		r.kind = "ticket.approval"
	}
	if r.start {
		target = id
	}
	mustExec(t, conn, `INSERT INTO outbox (id, tenant_id, kind, dedupe_key, target_key, target_seq, payload, available_at, created_at, attempts)
		VALUES ($1::uuid, $2, $3, $1::uuid::text, $3 || ':' || $4::text, 1, '{"record_id":"0190a000-0000-7000-8000-000000000000"}',
		        now() - make_interval(secs => $5), now() - make_interval(secs => $6), $7)`,
		id, r.tenant, r.kind, target.String(), r.due.Seconds(), r.age.Seconds(), r.attempts)
	return id
}

// startMonitor runs a Monitor as nava_relay until the test ends.
func startMonitor(t *testing.T, e env, tel *telemetry.Telemetry, logs *syncBuffer, limit time.Duration) {
	t.Helper()
	m, err := NewMonitor(e.relay, tel.MeterProvider, jsonLog(logs), MonitorOptions{Interval: 20 * time.Millisecond, QueryTimeout: limit})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); m.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
}

// eventually fails the test unless ok holds within 20 s.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("not within 20 s: %s", what)
		}
	}
}

// gaugeIs waits until name is exported with a value in [low, low+60).
func gaugeIs(t *testing.T, tel *telemetry.Telemetry, name string, low float64) {
	t.Helper()
	eventually(t, name, func() bool {
		v, ok := exposed(t, tel)[name]
		return ok && v >= low && (v < low+60) && (low > 0 || v == 0)
	})
}

// AC: the retry gauge ignores a row's first attempt, counts its second by the
// row's age, and returns to 0 when the row is sent.
func TestOldestRetryingFollowsAttempts(t *testing.T) {
	e := migrated(t)
	ctx := context.Background()
	id := addRow(t, e.super, backlogRow{tenant: uuid.New(), start: true, due: time.Minute, age: time.Hour})
	r := newProbe(t, e.relay, Options{})
	claim := func() Claimed {
		t.Helper()
		cs, err := r.Claim(ctx)
		if err != nil || len(cs) != 1 || cs[0].ID != id {
			t.Fatalf("claim %+v, %v; want the row", cs, err)
		}
		return cs[0]
	}
	oldest := func() float64 {
		t.Helper()
		row, err := readOldest(ctx, e.relay, oldestRetryingSQL)
		if err != nil {
			t.Fatal(err)
		}
		return row.seconds
	}

	if _, err := r.Backoff(ctx, claim(), "relay: test"); err != nil {
		t.Fatal(err)
	}
	if got := oldest(); got != 0 {
		t.Errorf("after the first attempt %v, want 0", got)
	}
	mustExec(t, e.super, "UPDATE outbox SET available_at = now() - interval '1 second' WHERE id = $1", id)
	second := claim()
	if got := oldest(); got < 3600 || got > 3660 {
		t.Errorf("after the second attempt %v, want the row's age, about 3600", got)
	}
	if err := r.MarkDispatched(ctx, second); err != nil {
		t.Fatal(err)
	}
	if got := oldest(); got != 0 {
		t.Errorf("after the row was sent %v, want 0", got)
	}
}

// AC: a row booked for later is not due. With due rows in two tenants the
// gauge shows the older one, and one log line names its tenant.
func TestOldestDueAcrossTenants(t *testing.T) {
	e := migrated(t)
	tel := newTelemetry(t)
	var logs syncBuffer
	future := uuid.New()
	addRow(t, e.super, backlogRow{tenant: future, due: -time.Hour, age: time.Hour})
	startMonitor(t, e, tel, &logs, 0)
	gaugeIs(t, tel, OldestDueMetric, 0)

	newer, older := uuid.New(), uuid.New()
	addRow(t, e.super, backlogRow{tenant: newer, due: 10 * time.Minute, age: 5 * time.Hour})
	addRow(t, e.super, backlogRow{tenant: older, due: time.Minute, age: time.Hour})
	want := addRow(t, e.super, backlogRow{tenant: older, due: 2 * time.Hour, age: 3 * time.Hour})
	gaugeIs(t, tel, OldestDueMetric, 7200)
	gaugeIs(t, tel, OldestRetryingMetric, 0)

	// The two inserts before want may have been read, and logged, first; the
	// limit of one line in 10 minutes then hides want's. Read afresh.
	var fresh syncBuffer
	startMonitor(t, e, newTelemetry(t), &fresh, 0)
	eventually(t, "a log line", func() bool { return fresh.String() != "" })
	time.Sleep(200 * time.Millisecond) // about ten more reads
	lines := logLines(t, fresh.String(), oldestRowMsg)
	if len(lines) != 1 || lines[0]["tenant_id"] != older.String() || lines[0]["outbox_id"] != want.String() ||
		lines[0]["gauge"] != OldestDueMetric {
		t.Errorf("logged %v, want one line naming tenant %s, row %s", lines, older, want)
	}
}

// AC: a claim behind a lock ends at ClaimTimeout, claims nothing and moves the
// poll time on; claims work again once the lock is gone.
func TestClaimTimeoutBehindALock(t *testing.T) {
	e := migrated(t)
	ctx := context.Background()
	id := addRow(t, e.super, backlogRow{tenant: uuid.New(), start: true, due: time.Minute, age: time.Hour})
	tel := newTelemetry(t)
	var logs syncBuffer
	r, err := New(e.relay, tel.MeterProvider, jsonLog(&logs), Options{})
	if err != nil {
		t.Fatal(err)
	}
	d, err := NewDispatcher(r, nopTemporal{}, tel.TracerProvider, tel.MeterProvider, jsonLog(&logs), DispatcherOptions{ClaimTimeout: 300 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	started := exposed(t, tel)[LastPollMetric]

	lock, err := e.super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback(ctx) }()
	if _, err := lock.Exec(ctx, "LOCK TABLE outbox IN EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	// Bounds the test when the limit does not work.
	pollCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	begin := time.Now()
	if n, err := d.Poll(pollCtx); n != 0 || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Poll behind the lock = %d, %v; want a deadline error", n, err)
	}
	if took := time.Since(begin); took > 5*time.Second {
		t.Errorf("the claim ended after %v, want about 300 ms", took)
	}
	if got := exposed(t, tel)[LastPollMetric]; got < started+0.3 {
		t.Errorf("poll time %v after a failed poll, want at least %v", got, started+0.3)
	}
	// The client cancels the statement too: it does not wait on for the lock.
	eventually(t, "the claim's session is gone", func() bool {
		var waiting int
		if err := lock.QueryRow(ctx, "SELECT count(*) FROM pg_locks WHERE NOT granted AND relation = 'outbox'::regclass").Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		return waiting == 0
	})
	if err := lock.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	if n := count(t, e.super, "SELECT attempts FROM outbox WHERE id = $1", id); n != 0 {
		t.Errorf("attempts %d after the timed-out claim, want 0", n)
	}
	if n, err := d.Poll(ctx); err != nil || n != 1 {
		t.Errorf("Poll after the lock = %d, %v; want the row", n, err)
	}
}

// AC: with the poll loop blocked for good, the poll time stands still while
// both row gauges go on.
func TestGaugesOutliveABlockedPollLoop(t *testing.T) {
	e := migrated(t)
	tel := newTelemetry(t)
	var logs syncBuffer
	addRow(t, e.super, backlogRow{tenant: uuid.New(), start: true, due: time.Minute, age: time.Hour})
	r, err := New(e.relay, tel.MeterProvider, jsonLog(&logs), Options{})
	if err != nil {
		t.Fatal(err)
	}
	d, err := NewDispatcher(r, nopTemporal{}, tel.TracerProvider, tel.MeterProvider, jsonLog(&logs), DispatcherOptions{})
	if err != nil {
		t.Fatal(err)
	}
	blocked, release := make(chan struct{}), make(chan struct{})
	d.beforeStart = func(context.Context, Claimed) { close(blocked); <-release }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); d.Run(ctx, time.Hour) }()
	defer func() { cancel(); close(release); <-done }()
	<-blocked
	stands := exposed(t, tel)[LastPollMetric]
	startMonitor(t, e, tel, &logs, 0)

	gaugeIs(t, tel, OldestDueMetric, 0)
	gaugeIs(t, tel, OldestRetryingMetric, 0)
	id := addRow(t, e.super, backlogRow{tenant: uuid.New(), due: 2 * time.Hour, age: 3 * time.Hour, attempts: 2})
	gaugeIs(t, tel, OldestDueMetric, 7200)
	gaugeIs(t, tel, OldestRetryingMetric, 10800)
	mustExec(t, e.super, "UPDATE outbox SET dispatched_at = now() WHERE id = $1", id)
	gaugeIs(t, tel, OldestDueMetric, 0)
	gaugeIs(t, tel, OldestRetryingMetric, 0)
	if got := exposed(t, tel)[LastPollMetric]; got != stands || stands == 0 {
		t.Errorf("poll time %v while the loop is blocked, want it to stay %v", got, stands)
	}
}

// AC: each row Claim kills for its age raises outcome="dead" by 1, under the
// op dispatch would give it.
func TestClaimCountsKilledRows(t *testing.T) {
	e := migrated(t)
	old := backlogRow{due: time.Minute, age: 25 * time.Hour, attempts: 3}
	for _, r := range []backlogRow{{start: true}, {}, {kind: outbox.FieldIndexRemoveKind}} {
		old.tenant, old.start, old.kind = uuid.New(), r.start, r.kind
		addRow(t, e.super, old)
	}
	tel := newTelemetry(t)
	var logs syncBuffer
	r, err := New(e.relay, tel.MeterProvider, jsonLog(&logs), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if cs, err := r.Claim(context.Background()); err != nil || len(cs) != 0 {
		t.Fatalf("Claim = %v, %v; want every row killed", cs, err)
	}
	if n := count(t, e.super, "SELECT count(*) FROM outbox WHERE dead_at IS NOT NULL"); n != 3 {
		t.Fatalf("%d dead rows, want 3", n)
	}
	got := exposed(t, tel)
	for _, op := range []string{"start", "signal", "signal_with_start"} {
		if got[deadSeries(op)] != 1 {
			t.Errorf("%s = %v, want 1", deadSeries(op), got[deadSeries(op)])
		}
	}
}

// AC: when the queries can't answer within their limit both row gauges are
// gone, and they return after the next good read.
func TestGaugesWithdrawnWhileTheTableIsLocked(t *testing.T) {
	e := migrated(t)
	ctx := context.Background()
	tel := newTelemetry(t)
	var logs syncBuffer
	addRow(t, e.super, backlogRow{tenant: uuid.New(), due: 2 * time.Hour, age: 3 * time.Hour, attempts: 2})
	startMonitor(t, e, tel, &logs, 300*time.Millisecond)
	gaugeIs(t, tel, OldestDueMetric, 7200)

	lock, err := e.super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lock.Rollback(ctx) }()
	if _, err := lock.Exec(ctx, "LOCK TABLE outbox IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "both row gauges withdrawn", func() bool { return len(exposed(t, tel)) == 0 })
	if err := lock.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	gaugeIs(t, tel, OldestDueMetric, 7200)
	gaugeIs(t, tel, OldestRetryingMetric, 10800)
}

// AC: as nava_relay each query uses its index, on the data shape of
// docs/adr/ADR-027/spikes/postgres/round-1 at a tenth of its size: 200
// tenants, one with half the rows, 20,000 rows sent and 15,000 failing.
func TestMonitorPlans(t *testing.T) {
	e := migrated(t)
	ctx := context.Background()
	const insert = `INSERT INTO outbox (id, tenant_id, kind, dedupe_key, target_key, target_seq, payload, created_at, available_at, attempts, dispatched_at)
		SELECT gen_random_uuid(), md5('t' || CASE WHEN i % 2 = 0 THEN 0 ELSE i % 200 END)::uuid, 'audit.seal', $1::text || i, $1::text || ':' || i, i,
		       '{"record_id":"0190a000-0000-7000-8000-000000000000"}', `
	mustExec(t, e.super, insert+`at, at, 1, at FROM (SELECT i, now() - interval '6 days' + i * interval '20 s' AS at
		FROM generate_series(1, 20000) i) s`, "d")
	mustExec(t, e.super, insert+`now() - interval '20 h' + i * interval '4 s', now() + (i % 300) * interval '1 s', 5, NULL
		FROM generate_series(1, 15000) i`, "e")
	mustExec(t, e.super, "ANALYZE outbox")

	for sql, index := range map[string]string{
		oldestDueSQL:      "outbox_pending_available",
		oldestRetryingSQL: "outbox_retrying_created",
	} {
		rows, err := e.relay.Query(ctx, "EXPLAIN (COSTS OFF) "+sql)
		if err != nil {
			t.Fatal(err)
		}
		lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		plan := strings.Join(lines, "\n")
		if !strings.Contains(plan, index) || strings.Contains(plan, "Seq Scan") || strings.Contains(plan, "Bitmap") {
			t.Errorf("want an index scan of %s:\n%s", index, plan)
		}
	}
	if row, err := readOldest(ctx, e.relay, oldestRetryingSQL); err != nil || row.seconds < 71900 || row.seconds > 72060 {
		t.Errorf("oldest failing row %+v, %v; want about 20 h", row, err)
	}
}
