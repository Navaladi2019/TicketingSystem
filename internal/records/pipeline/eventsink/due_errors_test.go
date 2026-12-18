package eventsink_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline/eventsink"
)

// The error paths of when and of a date.due trigger on a save (TICK-1576),
// on a transaction whose statements answer from a script. The paths that
// succeed run against real PostgreSQL in
// internal/records/pipeline/datedue_integration_test.go.

// triggeredRow is one row of the triggered-definitions query.
type triggeredRow struct {
	on, trigger, zone string
}

// rowsOf is a result with the given triggered rows.
type rowsOf struct {
	pgx.Rows
	rows []triggeredRow
	i    int
}

func (*rowsOf) Close()                        {}
func (r *rowsOf) Next() bool                  { r.i++; return r.i <= len(r.rows) }
func (*rowsOf) Err() error                    { return nil }
func (*rowsOf) CommandTag() pgconn.CommandTag { return pgconn.NewCommandTag("SELECT 1") }

func (r *rowsOf) Scan(dest ...any) error {
	row := r.rows[r.i-1]
	*dest[0].(*uuid.UUID) = uuid.New()
	*dest[1].(*uuid.UUID) = uuid.New()
	*dest[2].(*string) = row.on
	*dest[3].(*[]byte) = []byte(row.trigger)
	*dest[4].(*string) = row.zone
	return nil
}

// dueTx answers QueryRow from rows in turn (the tenant first), and its one
// Query with the triggered rows. It has no Exec: any write panics.
type dueTx struct {
	pgx.Tx
	rows      []rowFunc
	triggered []triggeredRow
}

func (x *dueTx) QueryRow(context.Context, string, ...any) pgx.Row {
	r := x.rows[0]
	x.rows = x.rows[1:]
	return r
}

func (x *dueTx) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return &rowsOf{rows: x.triggered}, nil
}

const (
	dueTrigger  = `{"on": "date.due", "entity": "incident", "field": "end_date", "offset": "P0D"}`
	whenTrigger = `{"on": "record.updated", "entity": "incident", "when": {"field": {"path": "/status", "op": "eq", "value": "open"}}}`
)

func valuesOf(before, after map[string]any, err error) func() (map[string]any, map[string]any, error) {
	return func() (map[string]any, map[string]any, error) { return before, after, err }
}

func TestDueAndWhenErrors(t *testing.T) {
	ctx := context.Background()
	tenant := uuid.New()
	due := map[string]any{"end_date": "2000-01-01", "status": "open"}
	for _, tc := range []struct {
		name   string
		tr     triggeredRow
		values func() (map[string]any, map[string]any, error)
		rows   []rowFunc // after the tenant row
		want   string
	}{
		{
			name: "no values on a date trigger",
			tr:   triggeredRow{"date.due", dueTrigger, "UTC"},
			want: "eventsink: the event carries no values",
		},
		{
			name:   "values fail on a date trigger",
			tr:     triggeredRow{"date.due", dueTrigger, "UTC"},
			values: valuesOf(nil, nil, errBoom),
			want:   "eventsink: boom",
		},
		{
			name:   "values fail on a when",
			tr:     triggeredRow{"record.updated", whenTrigger, "UTC"},
			values: valuesOf(nil, nil, errBoom),
			want:   "eventsink: boom",
		},
		{
			name:   "unknown zone",
			tr:     triggeredRow{"date.due", dueTrigger, "Nowhere/Atlantis"},
			values: valuesOf(nil, due, nil),
			want:   `eventsink: datesweep: unknown time zone "Nowhere/Atlantis": unknown time zone Nowhere/Atlantis`,
		},
		{
			name:   "fire fails",
			tr:     triggeredRow{"date.due", dueTrigger, "UTC"},
			values: valuesOf(nil, due, nil),
			rows:   []rowFunc{func(...any) error { return errBoom }},
			want:   "eventsink: datesweep: tenancy: read tenant: boom",
		},
		{
			name:   "claim fails when when holds",
			tr:     triggeredRow{"record.updated", whenTrigger, "UTC"},
			values: valuesOf(nil, due, nil),
			rows:   []rowFunc{func(...any) error { return errBoom }},
			want:   "eventsink: claim start: cascade: lock record: tenancy: read tenant: boom",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx := &dueTx{rows: append([]rowFunc{tenantRow(tenant)}, tc.rows...), triggered: []triggeredRow{tc.tr}}
			ev := pipeline.Event{Op: pipeline.OpCreate, EntityDefinitionID: uuid.New(), RecordID: uuid.New(), Version: 1, Values: tc.values}
			// The zero Sink: the clock is time.Now, and 2000-01-01 is due.
			err := eventsink.Sink{}.RecordChanged(ctx, tx, ev)
			if err == nil || err.Error() != tc.want {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
			if strings.Contains(tc.want, "boom") && !errors.Is(err, errBoom) {
				t.Errorf("err = %v, want it to wrap boom", err)
			}
		})
	}
}

// A when that is false, a date that is absent, unchanged or not yet due: no
// statement after the triggered query but the signal lookup, which the fake
// cannot answer, so each case stops before it with a closed when or date.
func TestDueAndWhenThatDoNothing(t *testing.T) {
	future := time.Now().AddDate(1, 0, 0).Format(time.DateOnly)
	for _, tc := range []struct {
		name   string
		tr     triggeredRow
		op     pipeline.Op
		before map[string]any
		after  map[string]any
	}{
		{"when false", triggeredRow{"record.updated", whenTrigger, "UTC"}, pipeline.OpUpdate, nil, map[string]any{"status": "closed"}},
		{"no date", triggeredRow{"date.due", dueTrigger, "UTC"}, pipeline.OpCreate, nil, map[string]any{}},
		{"same date", triggeredRow{"date.due", dueTrigger, "UTC"}, pipeline.OpUpdate,
			map[string]any{"end_date": "2000-01-01"}, map[string]any{"end_date": "2000-01-01"}},
		{"not due", triggeredRow{"date.due", dueTrigger, "UTC"}, pipeline.OpCreate, nil, map[string]any{"end_date": future}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx := &signalFails{dueTx: dueTx{rows: []rowFunc{tenantRow(uuid.New())}, triggered: []triggeredRow{tc.tr}}}
			ev := pipeline.Event{Op: tc.op, EntityDefinitionID: uuid.New(), RecordID: uuid.New(), Version: 2,
				Values: valuesOf(tc.before, tc.after, nil)}
			err := eventsink.Sink{}.RecordChanged(context.Background(), tx, ev)
			// Reaching the signal lookup proves nothing was claimed or written.
			if err == nil || err.Error() != "eventsink: find waiting runs: boom" {
				t.Errorf("err = %v, want the signal lookup's", err)
			}
		})
	}
}

// signalFails answers the triggered query, then fails the signal lookup.
type signalFails struct {
	dueTx
	n int
}

func (x *signalFails) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	x.n++
	if x.n == 1 {
		return x.dueTx.Query(ctx, sql, args...)
	}
	return nil, errBoom
}
