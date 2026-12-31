//go:build integration

// The log of a run's steps (ADR-024 D6, TICK-1946), as the real interpreter
// writes it: read back by the tests of the position it is written with.

package pipeline_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
)

// walked is one workflow_walk_log row.
type walked struct {
	Walk     uuid.UUID
	At       time.Time
	From     *uuid.UUID
	FromExit *uuid.UUID
	Steps    []uuid.UUID
}

// walkLog is a run's log by the time of each entry.
func walkLog(t *testing.T, e env, tenant, run uuid.UUID) []walked {
	t.Helper()
	rows, err := e.super.Query(context.Background(), `SELECT walk_step_id, at, from_step_id, from_exit, steps
		FROM workflow_walk_log WHERE tenant_id = $1 AND run_id = $2 ORDER BY at, walk_step_id`, tenant, run)
	if err != nil {
		t.Error(err)
		return nil
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[walked])
	if err != nil {
		t.Error(err)
	}
	return out
}

// logged is a log entry by the keys of its steps; steps is a list in a string.
type logged struct {
	walk, from string
	exit       workerguard.Exit
	steps      string
}

func wantLog(t *testing.T, e env, r *interpRun, want []logged) {
	t.Helper()
	key := func(id *uuid.UUID) string {
		if id == nil {
			return ""
		}
		for k, v := range r.v.StepIDs {
			if v == *id {
				return k
			}
		}
		return id.String()
	}
	var got []logged
	for _, w := range walkLog(t, e, r.tenant, r.ref) {
		l := logged{walk: key(&w.Walk), from: key(w.From)}
		for _, x := range []workerguard.Exit{workerguard.ExitNext, workerguard.ExitOnTimeout, workerguard.ExitOnRejected} {
			if w.FromExit != nil && *w.FromExit == workerguard.ExitID(x) {
				l.exit = x
			}
		}
		keys := make([]string, 0, len(w.Steps))
		for _, s := range w.Steps {
			keys = append(keys, key(&s))
		}
		l.steps = strings.Join(keys, " ")
		got = append(got, l)
	}
	if !slices.Equal(got, want) {
		t.Errorf("the log is\n%+v\nwant\n%+v", got, want)
	}
}

// wholeLog is the log of a run of positionDefinition whose signal never came,
// or of chainDefinition, from its start to its end.
func wholeLog(v *interp.Version) []logged {
	if _, ok := v.StepIDs["ask"]; ok {
		return []logged{
			{walk: "pause", steps: "pause"},
			{walk: "check", from: "pause", exit: workerguard.ExitNext, steps: "check ask"},
			{walk: "apply", from: "ask", exit: workerguard.ExitOnTimeout, steps: "apply"},
			{walk: "done", from: "apply", exit: workerguard.ExitNext, steps: "done"},
		}
	}
	return []logged{
		{walk: "first", steps: "first"},
		{walk: "second", from: "first", exit: workerguard.ExitNext, steps: "second"},
		{walk: "apply", from: "second", exit: workerguard.ExitNext, steps: "apply"},
		{walk: "done", from: "apply", exit: workerguard.ExitNext, steps: "done"},
	}
}
