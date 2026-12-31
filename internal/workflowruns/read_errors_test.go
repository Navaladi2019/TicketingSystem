package workflowruns

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype/registry"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/visibility"
)

var errDown = errors.New("db down")

// answer is one scripted Query: rows fill Scan's destinations in turn, and the
// query fails before them (query) or after them (end).
type answer struct {
	rows       []func(dest []any) error
	query, end error
}

// scriptedTx is a pgx.Tx that gives its answers in order. A call past them
// fails the test.
type scriptedTx struct {
	pgx.Tx
	t       *testing.T
	answers []answer
	tag     string
	// failExec is the Exec that fails, counted from 1; 0 is none.
	failExec, execs int
}

func (s *scriptedTx) Query(context.Context, string, ...any) (pgx.Rows, error) {
	s.t.Helper()
	if len(s.answers) == 0 {
		s.t.Fatal("unexpected query")
	}
	a := s.answers[0]
	s.answers = s.answers[1:]
	if a.query != nil {
		return nil, a.query
	}
	return &scriptedRows{answer: a}, nil
}

func (s *scriptedTx) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	if s.execs++; s.execs == s.failExec {
		return pgconn.CommandTag{}, errDown
	}
	return pgconn.NewCommandTag(s.tag), nil
}

type scriptedRows struct {
	pgx.Rows
	answer
	n int
}

func (r *scriptedRows) Next() bool                  { r.n++; return r.n <= len(r.rows) }
func (r *scriptedRows) Scan(dest ...any) error      { return r.rows[r.n-1](dest) }
func (r *scriptedRows) Err() error                  { return r.end }
func (*scriptedRows) Close()                        {}
func (*scriptedRows) CommandTag() pgconn.CommandTag { return pgconn.CommandTag{} }

func badRow([]any) error { return errDown }

// runRow is a run of the version, started by a run of the version by if it is
// not nil.
func runRow(version, by uuid.UUID) func([]any) error {
	return func(d []any) error {
		*d[0].(*uuid.UUID), *d[2].(*time.Time), *d[3].(**uuid.UUID) = uuid.New(), at(0), &version
		*d[12].(*bool) = true
		if by != uuid.Nil {
			*d[13].(*[]uuid.UUID), *d[14].(*[]uuid.UUID) = []uuid.UUID{by}, []uuid.UUID{uuid.New()}
		}
		return nil
	}
}

// versionRow is a version of a workflow on the record type entity.
func versionRow(id uuid.UUID, entity string) func([]any) error {
	return func(d []any) error {
		*d[0].(*uuid.UUID), *d[2].(*string) = id, entity
		*d[6].(*string) = `{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"` + entity + `"},"start":"z","steps":[{"key":"z","type":"end"}]}`
		return nil
	}
}

// A read that fails is an error. It never reads as "no such run", as a shorter
// list or as a run that is hidden.
func TestAFailedReadIsNoAnswer(t *testing.T) {
	version, starter := uuid.New(), uuid.New()
	run := answer{rows: []func([]any) error{runRow(version, starter)}}
	mask := func(failFor string) func(context.Context, string) (visibility.Mask, error) {
		return func(_ context.Context, entity string) (visibility.Mask, error) {
			if entity == failFor {
				return visibility.Mask{}, errDown
			}
			return visibility.Mask{}, nil
		}
	}
	versions := answer{rows: []func([]any) error{versionRow(version, "ticket"), versionRow(starter, "asset")}}

	get := func(r *Reader) (any, error) { return r.Get(t.Context(), uuid.New()) }
	see := func(r *Reader) (any, error) {
		return r.See(t.Context(), &Run{version: &version, chain: true, starterVersions: []uuid.UUID{starter}, starterSteps: []uuid.UUID{uuid.New()}})
	}
	list := func(r *Reader) (any, error) { return r.List(t.Context(), uuid.New(), time.Time{}, uuid.Nil, 10) }
	walks := func(r *Reader) (any, error) { return r.Walks(t.Context(), uuid.New()) }

	links := func(r *Reader) (any, error) {
		of, by, err := r.Links(t.Context(), &Run{ID: uuid.New(), retryOf: &starter})
		return []*Link{of, by}, err
	}

	for _, tc := range []struct {
		name     string
		call     func(*Reader) (any, error)
		answers  []answer
		maskFail string
	}{
		{"a run: query", get, []answer{{query: errDown}}, ""},
		{"a run: row", get, []answer{{rows: []func([]any) error{badRow}}}, ""},
		{"its version: query", see, []answer{{query: errDown}}, ""},
		{"its version: row", see, []answer{{rows: []func([]any) error{badRow}}}, ""},
		{"its version: the rows break off", see, []answer{{rows: versions.rows[:1], end: errDown}}, ""},
		{"the mask of its record type", see, []answer{versions}, "ticket"},
		{"the mask of its starter's record type", see, []answer{versions}, "asset"},
		{"the list: query", list, []answer{{query: errDown}}, ""},
		{"the list: row", list, []answer{{rows: []func([]any) error{badRow}}}, ""},
		{"the list: the rows break off", list, []answer{{rows: run.rows, end: errDown}}, ""},
		{"the list: versions", list, []answer{run, {query: errDown}}, ""},
		{"the list: mask", list, []answer{run, versions}, "ticket"},
		{"the step log: query", walks, []answer{{query: errDown}}, ""},
		{"the step log: row", walks, []answer{{rows: []func([]any) error{badRow}}}, ""},
		{"the linked runs: query", links, []answer{{query: errDown}}, ""},
		{"the linked runs: row", links, []answer{{rows: []func([]any) error{badRow}}}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx := &scriptedTx{t: t, answers: tc.answers}
			got, err := tc.call(&Reader{Tx: tx, Tenant: uuid.New(), Types: registry.ByName, Mask: mask(tc.maskFail)})
			if !errors.Is(err, errDown) || errors.Is(err, ErrNotFound) {
				t.Errorf("got %v, %v; want the database's error", got, err)
			}
			if len(tx.answers) != 0 {
				t.Errorf("%d scripted reads were not made", len(tx.answers))
			}
		})
	}
}

// A stop that the database refuses is no stop, and not "already closed" either.
func TestStopErrors(t *testing.T) {
	none := answer{}
	agent := answer{rows: []func([]any) error{func(d []any) error { *d[0].(*uuid.UUID) = uuid.New(); return nil }}}
	for _, tc := range []struct {
		name, tag string
		failExec  int
		answers   []answer
		want      error
		execs     int
	}{
		{"no agents", "SELECT 1", 0, []answer{none, none}, nil, 2},
		{"an agent", "SELECT 1", 0, []answer{agent, agent}, nil, 3},
		{"no open run", "SELECT 0", 0, nil, ErrClosed, 1},
		{"lock the run", "", 1, nil, errDown, 1},
		{"lock the agents' refs: query", "SELECT 1", 0, []answer{{query: errDown}}, errDown, 1},
		{"lock the agents' refs: the rows break off", "SELECT 1", 0, []answer{{rows: agent.rows, end: errDown}}, errDown, 1},
		{"lock the agents' runs", "SELECT 1", 0, []answer{agent, {query: errDown}}, errDown, 1},
		{"close the runs", "SELECT 1", 2, []answer{agent, agent}, errDown, 2},
		{"cancel the agents", "SELECT 1", 3, []answer{agent, agent}, errDown, 3},
	} {
		tx := &scriptedTx{t: t, tag: tc.tag, failExec: tc.failExec, answers: tc.answers}
		err := Stop(t.Context(), tx, uuid.New(), uuid.New())
		if !errors.Is(err, tc.want) || errors.Is(err, ErrClosed) != errors.Is(tc.want, ErrClosed) {
			t.Errorf("%s: %v, want %v", tc.name, err, tc.want)
		}
		if tx.execs != tc.execs || len(tx.answers) != 0 {
			t.Errorf("%s: %d statements and %d reads left, want %d and none", tc.name, tx.execs, len(tx.answers), tc.execs)
		}
	}
}
