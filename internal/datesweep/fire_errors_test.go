package datesweep

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/condition"
	"github.com/Navaladi2019/TicketingSystem/internal/records/cascade"
)

// The statements of Fire run against real PostgreSQL in
// internal/records/pipeline/datedue_integration_test.go; these pin its error
// paths on a transaction that answers from a script: every failure returns an
// error naming its step, and nothing runs after it.

var errBoom = errors.New("boom")

type rowFunc func(dest ...any) error

func (f rowFunc) Scan(dest ...any) error { return f(dest...) }

// scriptTx answers QueryRow with rows in turn and Exec with execs in turn.
// Any other method panics (nil embedded Tx), which fails the test.
type scriptTx struct {
	pgx.Tx
	rows  []rowFunc
	execs []error
	ran   []string
}

func (x *scriptTx) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	x.ran = append(x.ran, "query")
	r := x.rows[0]
	x.rows = x.rows[1:]
	return r
}

func (x *scriptTx) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	x.ran = append(x.ran, "exec "+args[len(args)-1].(string))
	err := x.execs[0]
	x.execs = x.execs[1:]
	return pgconn.NewCommandTag("INSERT 0 1"), err
}

func tenantRow(dest ...any) error {
	*dest[0].(*string) = uuid.NewString()
	return nil
}

func firedRow(fired bool) rowFunc {
	return func(dest ...any) error {
		*dest[0].(*bool) = fired
		return nil
	}
}

func falseWhen(t *testing.T) *condition.Node {
	t.Helper()
	n, problems := condition.Parse([]byte(`{"field": {"path": "/status", "op": "eq", "value": "active"}}`))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	return &n
}

func claimer(claimed bool, err error) Claimer {
	return func(context.Context, pgx.Tx, cascade.Key) (cascade.Claim, bool, error) {
		return cascade.Claim{}, claimed, err
	}
}

func noSuppressed(cascade.Claim) error { return nil }

func TestFireErrors(t *testing.T) {
	ctx := context.Background()
	value := day("2027-03-31")
	for _, tc := range []struct {
		name       string
		tx         *scriptTx
		when       bool
		claim      Claimer
		suppressed func(cascade.Claim) error
		want       string
		ran        []string
	}{
		{
			name: "tenant read fails",
			tx:   &scriptTx{rows: []rowFunc{func(...any) error { return errBoom }}},
			want: "datesweep: tenancy: read tenant: boom",
			ran:  []string{"query"},
		},
		{
			name: "fired read fails",
			tx:   &scriptTx{rows: []rowFunc{tenantRow, func(...any) error { return errBoom }}},
			want: "datesweep: read fired row: boom",
			ran:  []string{"query", "query"},
		},
		{
			name: "skipped row fails",
			tx:   &scriptTx{rows: []rowFunc{tenantRow, firedRow(false)}, execs: []error{errBoom}},
			when: true,
			want: "datesweep: write fired row: boom",
			ran:  []string{"query", "query", "exec skipped"},
		},
		{
			name:  "claim fails",
			tx:    &scriptTx{rows: []rowFunc{tenantRow, firedRow(false)}},
			claim: claimer(false, errBoom),
			want:  "datesweep: claim start: boom",
			ran:   []string{"query", "query"},
		},
		{
			name:       "suppressed fails",
			tx:         &scriptTx{rows: []rowFunc{tenantRow, firedRow(false)}},
			claim:      claimer(false, nil),
			suppressed: func(cascade.Claim) error { return errBoom },
			want:       "boom",
			ran:        []string{"query", "query"},
		},
		{
			name:  "started row fails",
			tx:    &scriptTx{rows: []rowFunc{tenantRow, firedRow(false)}, execs: []error{errBoom}},
			claim: claimer(true, nil),
			want:  "datesweep: write fired row: boom",
			ran:   []string{"query", "query", "exec started"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := Trigger{DefinitionID: uuid.New(), VersionID: uuid.New(), Field: "end_date"}
			if tc.when {
				tr.When = falseWhen(t)
			}
			claim, suppressed := tc.claim, tc.suppressed
			if claim == nil {
				claim = claimer(true, nil)
			}
			if suppressed == nil {
				suppressed = noSuppressed
			}
			o, err := Fire(ctx, tc.tx, tr, uuid.New(), value, map[string]any{}, uuid.Nil, claim, suppressed)
			if !errors.Is(err, errBoom) || err.Error() != tc.want {
				t.Errorf("err = %v, want %q wrapping boom", err, tc.want)
			}
			if o != "" {
				t.Errorf("outcome %q on an error, want none", o)
			}
			if strings.Join(tc.tx.ran, ",") != strings.Join(tc.ran, ",") {
				t.Errorf("ran %q, want %q (nothing after the failure)", tc.tx.ran, tc.ran)
			}
		})
	}
}

// A claim EnqueueStart refuses (here, one that is not really claimed) fails
// Fire after the started row, which the caller's rollback removes.
func TestFireEnqueueFailure(t *testing.T) {
	tx := &scriptTx{rows: []rowFunc{tenantRow, firedRow(false)}, execs: []error{nil}}
	_, err := Fire(context.Background(), tx, Trigger{DefinitionID: uuid.New(), VersionID: uuid.New()}, uuid.New(),
		day("2027-03-31"), nil, uuid.Nil, claimer(true, nil), noSuppressed)
	if err == nil || !strings.HasPrefix(err.Error(), "datesweep: enqueue start: ") {
		t.Fatalf("err = %v, want the enqueue failure", err)
	}
}

func TestFireNeedsItsCallbacks(t *testing.T) {
	tx := &scriptTx{}
	for _, tc := range []struct {
		claim      Claimer
		suppressed func(cascade.Claim) error
	}{{nil, noSuppressed}, {claimer(true, nil), nil}} {
		if _, err := Fire(context.Background(), tx, Trigger{}, uuid.New(), day("2027-03-31"), nil, uuid.Nil, tc.claim, tc.suppressed); err == nil {
			t.Error("Fire accepted a missing callback")
		}
	}
	if len(tx.ran) != 0 {
		t.Errorf("ran %q before refusing, want nothing", tx.ran)
	}
}

// AlreadyFired runs nothing after the read.
func TestFireAlreadyFired(t *testing.T) {
	tx := &scriptTx{rows: []rowFunc{tenantRow, firedRow(true)}}
	o, err := Fire(context.Background(), tx, Trigger{DefinitionID: uuid.New()}, uuid.New(), day("2027-03-31"), nil,
		uuid.Nil, claimer(true, errBoom), noSuppressed)
	if err != nil || o != AlreadyFired {
		t.Fatalf("Fire = %q, %v; want already_fired", o, err)
	}
}
