package datesweep

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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
