package workflowruns

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype/registry"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/visibility"
)

// failingTx passes on to answer and fails the query number failAt, or breaks off
// its rows if late.
type failingTx struct {
	pgx.Tx
	answer func(n int) []func([]any) error
	failAt int
	late   bool
	n      int
}

func (f *failingTx) Query(context.Context, string, ...any) (pgx.Rows, error) {
	f.n++
	a := answer{rows: f.answer(f.n)}
	if f.n == f.failAt {
		if !f.late {
			return nil, errDown
		}
		a.end = errDown
	}
	return &scriptedRows{answer: a}, nil
}

// Whichever read of the board or of the cards fails, the answer is that error: a
// number that leaves runs out would look like one that counts them all.
func TestAFailedReadIsNoCount(t *testing.T) {
	version := uuid.New()
	step := uuid.New()
	wf := func() *Workflow {
		return &Workflow{ID: uuid.New(), Key: "w", Entity: "ticket", entityID: uuid.New(), current: version}
	}
	ids := func(d []any) error { *d[0].(*uuid.UUID) = step; return nil }
	tally := func(d []any) error { *d[0].(*uuid.UUID), *d[1].(*int) = step, 3; return nil }
	log := func(d []any) error { *d[0].(*uuid.UUID), *d[2].(*uuid.UUID) = uuid.New(), step; return nil }
	full := func(d []any) error { *d[0].(*uuid.UUID), *d[7].(*int) = step, countLimit+1; return nil }
	stored := versionRow(version, "ticket")
	none := []func([]any) error{}
	one := func(f func([]any) error) []func([]any) error { return []func([]any) error{f} }
	// Each list is what the queries give, in their order.
	for name, c := range map[string]struct {
		all     bool // the reader's rule admits every record
		answers [][]func([]any) error
		call    func(*Reader) error
	}{
		"the workflow": {false, [][]func([]any) error{none}, func(r *Reader) error { _, err := r.Workflow(t.Context(), "w", nil); return err }},
		"failed runs of a list": {false, [][]func([]any) error{none}, func(r *Reader) error {
			_, err := r.FailedRuns(t.Context(), []string{"w"})
			return err
		}},
		"the numbers, run by run": {false, [][]func([]any) error{one(stored), none, one(ids), none},
			func(r *Reader) error { _, err := r.Board(t.Context(), wf()); return err }},
		"the numbers of a full step": {false, [][]func([]any) error{one(stored), none, one(ids), one(full), one(stored), one(stored)},
			func(r *Reader) error { _, err := r.Board(t.Context(), wf()); return err }},
		"the numbers from the index": {true, [][]func([]any) error{one(stored), one(tally), one(ids), one(tally), none},
			func(r *Reader) error { _, err := r.Board(t.Context(), wf()); return err }},
		"the hidden cards": {false, [][]func([]any) error{one(stored), one(ids), none},
			func(r *Reader) error {
				_, _, err := r.Cards(t.Context(), wf(), Entry{Hidden: true}, uuid.Nil, 5)
				return err
			}},
		"the cards of a step": {false, [][]func([]any) error{one(runRow(version, uuid.Nil)), one(stored)},
			func(r *Reader) error {
				_, _, err := r.Cards(t.Context(), wf(), Entry{Failed: true}, uuid.Nil, 5)
				return err
			}},
		"when they came there": {false, [][]func([]any) error{one(log)},
			func(r *Reader) error {
				return r.since(t.Context(), Entry{Step: step}, []Card{{Visible: &Visible{Run: &Run{ID: uuid.New()}}}})
			}},
	} {
		t.Run(name, func(t *testing.T) {
			run := func(failAt int, late bool) (int, error) {
				tx := &failingTx{failAt: failAt, late: late, answer: func(n int) []func([]any) error {
					if n > len(c.answers) {
						t.Fatalf("%d queries, want %d", n, len(c.answers))
					}
					return c.answers[n-1]
				}}
				err := c.call(&Reader{Tx: tx, Tenant: uuid.New(), Types: registry.ByName,
					Mask: func(context.Context, string) (visibility.Mask, error) {
						return visibility.MaskOf(&authz.Policy{}, identity.Principal{}, nil), nil
					},
					Read: func(context.Context, string, int) (authz.ListRead, error) {
						return authz.ListRead{AllRows: c.all, CountWhere: "true"}, nil
					},
					NothingMasked: func(context.Context) (bool, error) { return true, nil }})
				return tx.n, err
			}
			if n, err := run(0, false); n != len(c.answers) || (err != nil && !errors.Is(err, ErrNotFound)) {
				t.Fatalf("without a failure: %d queries and %v, want %d", n, err, len(c.answers))
			}
			for i := range c.answers {
				for _, late := range []bool{false, true} {
					if _, err := run(i+1, late); !errors.Is(err, errDown) || errors.Is(err, ErrNotFound) {
						t.Errorf("query %d fails (late %v): %v, want the database's error", i+1, late, err)
					}
				}
			}
		})
	}
}

// The reader's rights and masks can fail to load, too.
func TestAFailedRuleIsNoCount(t *testing.T) {
	version := uuid.New()
	for _, name := range []string{"mask", "read", "nothing masked"} {
		fails := func(what string) error {
			if what == name {
				return errDown
			}
			return nil
		}
		tx := &failingTx{answer: func(n int) []func([]any) error {
			if n == 1 {
				return []func([]any) error{versionRow(version, "ticket")}
			}
			return nil
		}}
		r := &Reader{Tx: tx, Tenant: uuid.New(), Types: registry.ByName,
			Mask:          func(context.Context, string) (visibility.Mask, error) { return visibility.Mask{}, fails("mask") },
			Read:          func(context.Context, string, int) (authz.ListRead, error) { return authz.ListRead{}, fails("read") },
			NothingMasked: func(context.Context) (bool, error) { return true, fails("nothing masked") }}
		if b, err := r.Board(t.Context(), &Workflow{ID: uuid.New(), Entity: "ticket", current: version}); !errors.Is(err, errDown) {
			t.Errorf("%s fails: %+v, %v", name, b, err)
		}
	}
}

// The rule of several record types keeps each to its own type; with one type the
// statement doesn't refer to the step's row, so the records are read once.
func TestReadableRule(t *testing.T) {
	a, b := &Workflow{Entity: "a", entityID: uuid.New()}, &Workflow{Entity: "b", entityID: uuid.New()}
	for _, c := range []struct {
		name string
		all  map[string]bool
		wfs  []*Workflow
		want string
		args int
	}{
		{"every record", map[string]bool{"a": true, "b": true}, []*Workflow{a, b}, "", 0},
		{"one type", nil, []*Workflow{a, a}, "r.entity_definition_id = $5::uuid AND ((x) OR (y))", 2},
		{"two types, one in full", map[string]bool{"b": true}, []*Workflow{a, b},
			"r.entity_definition_id = s.entity AND ((r.entity_definition_id = $5::uuid AND ((x) OR (y))) OR (r.entity_definition_id = $7::uuid))", 3},
	} {
		r := &Reader{Read: func(_ context.Context, entity string, _ int) (authz.ListRead, error) {
			if c.all[entity] {
				return authz.ListRead{AllRows: true}, nil
			}
			return authz.ListRead{CountBranches: []string{"x", "y"}, Args: []any{1}}, nil
		}}
		got, args, err := r.readable(t.Context(), c.wfs, 4)
		if err != nil || got != c.want || len(args) != c.args {
			t.Errorf("%s: %q with %d arguments, %v; want %q with %d", c.name, got, len(args), err, c.want, c.args)
		}
	}
}

// sqlTx keeps the statement and fails.
type sqlTx struct {
	pgx.Tx
	sql string
}

func (s *sqlTx) Query(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
	s.sql = sql
	return nil, errDown
}

// Each step gives up to a batch of runs. Without a limit over all of them, the
// last run of a batch could lie beyond runs of another step that were not read,
// and the next batch starts after it.
func TestABatchOfCardsIsLimitedAsAWhole(t *testing.T) {
	for _, parts := range [][]string{{"SELECT 1{next}"}, {"SELECT 1{next}", "SELECT 2{next}"}} {
		tx := &sqlTx{}
		if _, err := (&cardQuery{parts: parts}).read(t.Context(), tx, uuid.Nil, 7); !errors.Is(err, errDown) {
			t.Fatal(err)
		}
		next, _, _ := strings.Cut(tx.sql, ") SELECT x.*")
		if !strings.HasSuffix(next, "p ORDER BY outbox_id LIMIT 7") {
			t.Errorf("%d parts: the batch is %s", len(parts), next)
		}
	}
}
