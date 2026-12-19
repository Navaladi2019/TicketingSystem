package datesweep

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type countStep struct {
	scan func(dest []any) error
	err  error
}

// countTx replays the two QueryRows of CountDue: the registry row, then the count.
type countTx struct {
	pgx.Tx
	t     *testing.T
	steps []countStep
	execs []string
}

type countRow struct{ s countStep }

func (r countRow) Scan(dest ...any) error {
	if r.s.err != nil {
		return r.s.err
	}
	return r.s.scan(dest)
}

func (c *countTx) QueryRow(context.Context, string, ...any) pgx.Row {
	if len(c.steps) == 0 {
		c.t.Fatal("unexpected database call")
	}
	s := c.steps[0]
	c.steps = c.steps[1:]
	return countRow{s}
}

// Exec is the planner setting round the count.
func (c *countTx) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	c.execs = append(c.execs, sql)
	return pgconn.CommandTag{}, nil
}

func registry(state, storage, valueType string) countStep {
	return countStep{scan: func(d []any) error {
		*d[0].(*uuid.UUID) = uuid.New()
		*d[1].(*string), *d[2].(*string), *d[3].(*string) = state, storage, valueType
		return nil
	}}
}

func counted(n int) countStep {
	return countStep{scan: func(d []any) error { *d[0].(*int) = n; return nil }}
}

func TestCountDuePaths(t *testing.T) {
	today := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	run := func(limit int, steps ...countStep) (*DueCount, error) {
		return CountDue(context.Background(), &countTx{t: t, steps: steps}, uuid.New(), uuid.Nil, uuid.New(), "due", 0, today, limit)
	}
	for name, steps := range map[string][]countStep{
		"no registry row":       {{err: pgx.ErrNoRows}},
		"backfilling":           {registry("backfilling", "side", "ts")},
		"removing":              {registry("removing", "side", "ts")},
		"not a date":            {registry("ready", "side", "text")},
		"a missing storage row": {{err: pgx.ErrNoRows}},
	} {
		if got, err := run(0, steps...); got != nil || err != nil {
			t.Errorf("%s: got %+v, %v; want nil, nil", name, got, err)
		}
	}
	if _, err := run(0, countStep{err: errors.New("db down")}); err == nil || !strings.Contains(err.Error(), "read field index") {
		t.Errorf("registry error: %v", err)
	}
	if _, err := run(0, registry("ready", "side", "ts"), countStep{err: errors.New("db down")}); err == nil || !strings.Contains(err.Error(), "count due records") {
		t.Errorf("count error: %v", err)
	}
	for _, storage := range []string{"side", "slot"} {
		for _, state := range []string{"ready", "promoting", "demoting"} {
			if got, err := run(0, registry(state, storage, "ts"), counted(7)); err != nil || got == nil || got.Count != 7 || got.Capped {
				t.Errorf("%s %s: %+v, %v", storage, state, got, err)
			}
		}
	}
	// The setting is put back, so the rest of a publish plans as before.
	tx := &countTx{t: t, steps: []countStep{registry("ready", "slot", "ts"), counted(1)}}
	if _, err := CountDue(context.Background(), tx, uuid.New(), uuid.Nil, uuid.New(), "due", 0, today, 0); err != nil ||
		!slices.Equal(tx.execs, []string{pageOrderOnSQL, pageOrderOffSQL}) {
		t.Errorf("planner setting: %q, %v", tx.execs, err)
	}
	// One more than the limit is capped at the limit; the default limit applies at zero.
	if got, _ := run(5, registry("ready", "side", "ts"), counted(6)); got == nil || got.Count != 5 || !got.Capped {
		t.Errorf("capped: %+v", got)
	}
	if got, _ := run(5, registry("ready", "side", "ts"), counted(5)); got == nil || got.Count != 5 || got.Capped {
		t.Errorf("exactly the limit: %+v", got)
	}
	if got, _ := run(0, registry("ready", "side", "ts"), counted(DefaultCountLimit+1)); got == nil || got.Count != DefaultCountLimit || !got.Capped {
		t.Errorf("default limit: %+v", got)
	}
}

// Query is the page read; it fails so the test stops after the call order is known.
func (c *countTx) Query(context.Context, string, ...any) (pgx.Rows, error) {
	c.execs = append(c.execs, "page query")
	return nil, errors.New("stop")
}

// The page read turns the planner setting on before its query. Without it,
// on a records table VACUUM has not caught up with, a page can read every
// due record and sort (the plan test sets it itself, so only this catches
// its removal from the sweep).
func TestReadPageSetsPageOrder(t *testing.T) {
	tx := &countTx{t: t, steps: []countStep{registry("ready", "slot", "ts")}}
	tg := &target{entity: uuid.New(), hi: time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)}
	var out []row
	if err := readPageIn(context.Background(), tx, uuid.New(), tg, 500, &out); err == nil {
		t.Fatal("want the scripted page error")
	}
	if !slices.Equal(tx.execs, []string{pageOrderOnSQL, "page query"}) {
		t.Errorf("calls: %q; want the setting, then the page", tx.execs)
	}
}
