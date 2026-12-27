//go:build integration

// Command.AfterLock (TICK-1676, ADR-024 "Stop and retry", row ApplyStep)
// against a real PostgreSQL, as nava_app and nava_worker under RLS.

package pipeline_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// stepCmd is an update as a workflow step sends it: a system write with a
// write key.
func stepCmd(f tenantFixture, id uuid.UUID, version int64, key string, patch map[string]any) pipeline.Command {
	cmd := updateCmd(f, id, version, patch)
	cmd.Actor, cmd.Source, cmd.IdempotencyKey, cmd.Causation = f.system(), pipeline.SourceWorkflow, "wf:"+key, workflowCausation()
	return cmd
}

// footprint is everything an update of a record may leave behind.
type footprint struct {
	version           int64
	summary           any
	audits, writeKeys int
}

func footprintOf(t *testing.T, e env, tenant, record uuid.UUID) footprint {
	t.Helper()
	data, _, _, v, _ := storedData(t, e, record)
	return footprint{version: v, summary: data["summary"], audits: recordEntries(t, e, record),
		writeKeys: count(t, e.super, `SELECT count(*) FROM record_write_keys WHERE tenant_id = $1 AND record_id = $2`, tenant, record)}
}

// The hook runs once, in the write's transaction, while the record is locked
// and before anything is written; then the write goes ahead. The workflow's
// write runs as nava_worker, the role that will use the hook.
func TestAfterLockRunsUnderTheRecordLockBeforeTheWrite(t *testing.T) {
	e := migrated(t)
	f := seedTenant(t, e)
	p := newPipeline(e, nil)
	ctx := context.Background()
	asWorker := e
	asWorker.app = newWorker(t, e).pool
	envs := map[string]env{"user": e, "workflow": asWorker}
	for name, command := range map[string]func(id uuid.UUID) pipeline.Command{
		"user": func(id uuid.UUID) pipeline.Command { return updateCmd(f, id, 1, map[string]any{"summary": "new"}) },
		"workflow": func(id uuid.UUID) pipeline.Command {
			return stepCmd(f, id, 1, "order", map[string]any{"summary": "new"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			id := mustCreate(t, e, p, f, map[string]any{"title": "t"}).RecordID
			cmd := command(id)
			calls := 0
			cmd.AfterLock = func(ctx context.Context, tx pgx.Tx) error {
				calls++
				var version int64
				var audits, keys int
				if err := tx.QueryRow(ctx, `SELECT version,
						(SELECT count(*) FROM audit_log WHERE subject_type = 'record' AND subject_id = $1),
						(SELECT count(*) FROM record_write_keys WHERE record_id = $1)
					FROM records WHERE id = $1`, id).Scan(&version, &audits, &keys); err != nil {
					return err
				}
				if version != 1 || audits != 1 || keys != 0 {
					t.Errorf("in the hook: version %d, %d audit entries, %d write keys; want 1, 1, 0: the write came first", version, audits, keys)
				}
				_, err := e.super.Exec(ctx, `SELECT 1 FROM records WHERE id = $1 FOR SHARE NOWAIT`, id)
				var pe *pgconn.PgError
				if !errors.As(err, &pe) || pe.Code != "55P03" {
					t.Errorf("in the hook, another transaction's FOR SHARE NOWAIT = %v, want 55P03: the record is not locked", err)
				}
				return nil
			}
			res, err := write(ctx, envs[name], p, f.id, cmd)
			if err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Errorf("the hook ran %d times, want 1", calls)
			}
			if got := footprintOf(t, e, f.id, id); res.Version != 2 || got.version != 2 || got.summary != "new" || got.audits != 2 {
				t.Errorf("result version %d, stored %+v; want the write at version 2", res.Version, got)
			}
		})
	}
}

// The hook's error comes back as the same value, never wrapped or mapped, and
// nothing is written, even when the caller commits the transaction anyway.
func TestAfterLockErrorIsUnchangedAndWritesNothing(t *testing.T) {
	e := migrated(t)
	f := seedTenant(t, e)
	sink := &countingSink{}
	p := newPipeline(e, sink)
	for name, want := range map[string]error{
		"a sentinel":                    errors.New("run closed"),
		"one the pipeline also returns": fmt.Errorf("hook: %w", pipeline.ErrVersionConflict),
		// Write maps its own deadlocks to ErrRetryable; the hook's stay its own.
		"a deadlock": &pgconn.PgError{Code: "40P01"},
	} {
		t.Run(name, func(t *testing.T) {
			id := mustCreate(t, e, p, f, map[string]any{"title": "t"}).RecordID
			before, told := footprintOf(t, e, f.id, id), sink.calls()
			cmd := stepCmd(f, id, 1, name, map[string]any{"summary": "new"})
			cmd.AfterLock = func(context.Context, pgx.Tx) error { return want }
			inTx(t, e, f.id, func(tx pgx.Tx) error {
				res, err := p.Write(context.Background(), tx, cmd)
				if err != want { //nolint:errorlint // the same value is the contract
					t.Errorf("err = %#v, want the hook's own %#v", err, want)
				}
				if res != (pipeline.Result{}) {
					t.Errorf("result %+v with an error", res)
				}
				return nil
			})
			if got := footprintOf(t, e, f.id, id); got != before {
				t.Errorf("after the refusal %+v, want %+v", got, before)
			}
			if n := sink.calls() - told; n != 0 {
				t.Errorf("the sink was told %d times", n)
			}
		})
	}
}

// While another transaction holds the record, the write waits and the hook
// has not run; once it does, it sees what that transaction committed. This is
// the case the hook is for: the run is closed while its step waits.
func TestAfterLockSeesWhatCommittedDuringTheWait(t *testing.T) {
	e := migrated(t)
	f := seedTenant(t, e)
	p := newPipeline(e, nil)
	ctx := context.Background()
	errClosed := errors.New("run closed")

	// race parks the write behind a holder of the record's lock that runs
	// during and commits, and returns the hook's calls and the write's error.
	race := func(t *testing.T, id, run uuid.UUID, during string, args ...any) (int, error) {
		t.Helper()
		// Its own connection: waitForLockWait polls on e.super.
		conn, err := pgx.ConnectConfig(ctx, e.super.Config())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close(ctx) }()
		holder, err := conn.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = holder.Rollback(ctx) }()
		if _, err := holder.Exec(ctx, `SELECT 1 FROM records WHERE id = $1 FOR UPDATE`, id); err != nil {
			t.Fatal(err)
		}
		if _, err := holder.Exec(ctx, during, args...); err != nil {
			t.Fatal(err)
		}
		calls := 0
		cmd := stepCmd(f, id, 1, id.String(), map[string]any{"summary": "new"})
		cmd.AfterLock = func(ctx context.Context, tx pgx.Tx) error {
			calls++
			var open bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM workflow_ref
				WHERE tenant_id = $1 AND outbox_id = $2 AND closed_at IS NULL)`, f.id, run).Scan(&open); err != nil {
				return err
			}
			if !open {
				return errClosed
			}
			return nil
		}
		done := make(chan error, 1)
		go func() {
			_, err := write(ctx, e, p, f.id, cmd)
			done <- err
		}()
		waitForLockWait(t, e)
		if err := holder.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		err = <-done
		return calls, err
	}

	t.Run("the run is closed", func(t *testing.T) {
		id := mustCreate(t, e, p, f, map[string]any{"title": "t"}).RecordID
		run, _ := openRun(t, e, f, id, false)
		before := footprintOf(t, e, f.id, id)
		calls, err := race(t, id, run, `UPDATE workflow_ref SET closed_at = now() WHERE outbox_id = $1`, run)
		if !errors.Is(err, errClosed) || calls != 1 {
			t.Errorf("err = %v after %d hook calls, want the hook's refusal after 1", err, calls)
		}
		if got := footprintOf(t, e, f.id, id); got != before {
			t.Errorf("after the refusal %+v, want %+v", got, before)
		}
	})
	t.Run("nothing changed", func(t *testing.T) {
		id := mustCreate(t, e, p, f, map[string]any{"title": "t"}).RecordID
		run, _ := openRun(t, e, f, id, false)
		if calls, err := race(t, id, run, `SELECT 1`); err != nil || calls != 1 {
			t.Errorf("err = %v after %d hook calls, want nil after 1", err, calls)
		}
		if got := footprintOf(t, e, f.id, id); got.version != 2 {
			t.Errorf("record at version %d, want 2", got.version)
		}
	})
}

// A write that lost the race to another write of the record is a version
// conflict before the hook: the hook never runs for a write that cannot
// happen.
func TestAfterLockDoesNotRunOnAStaleRecord(t *testing.T) {
	e := migrated(t)
	f := seedTenant(t, e)
	p := newPipeline(e, nil)
	ctx := context.Background()
	id := mustCreate(t, e, p, f, map[string]any{"title": "t"}).RecordID
	called := false
	late := stepCmd(f, id, 1, "late", map[string]any{"summary": "late"})
	late.AfterLock = func(context.Context, pgx.Tx) error { called = true; return nil }

	done := make(chan error, 1)
	inTx(t, e, f.id, func(tx pgx.Tx) error {
		if _, err := p.Write(ctx, tx, updateCmd(f, id, 1, map[string]any{"summary": "first"})); err != nil {
			return err
		}
		go func() {
			_, err := write(ctx, e, p, f.id, late)
			done <- err
		}()
		waitForLockWait(t, e)
		return nil
	})
	if err := <-done; !errors.Is(err, pipeline.ErrVersionConflict) {
		t.Errorf("err = %v, want ErrVersionConflict", err)
	}
	if called {
		t.Error("the hook ran for a stale write")
	}
	if got := footprintOf(t, e, f.id, id); got.version != 2 || got.summary != "first" {
		t.Errorf("stored %+v, want the first write alone", got)
	}
}

// A repeat whose write was already saved answers with the saved result before
// the hook, which would refuse it by now, and writes nothing.
func TestAfterLockIsSkippedByASavedRepeat(t *testing.T) {
	e := migrated(t)
	f := seedTenant(t, e)
	p := newPipeline(e, nil)
	ctx := context.Background()
	id := mustCreate(t, e, p, f, map[string]any{"title": "t"}).RecordID
	calls := 0
	var refuse error
	cmd := stepCmd(f, id, 1, "repeat", map[string]any{"summary": "new"})
	cmd.AfterLock = func(context.Context, pgx.Tx) error { calls++; return refuse }
	first, err := write(ctx, e, p, f.id, cmd)
	if err != nil || calls != 1 {
		t.Fatalf("first write: %v after %d hook calls, want nil after 1", err, calls)
	}
	saved := footprintOf(t, e, f.id, id)

	refuse = errors.New("run closed")
	again, err := write(ctx, e, p, f.id, cmd)
	if err != nil || again != first {
		t.Errorf("repeat = %+v, %v; want %+v", again, err, first)
	}
	if calls != 1 {
		t.Errorf("the hook ran %d times, want 1", calls)
	}
	if got := footprintOf(t, e, f.id, id); got != saved {
		t.Errorf("after the repeat %+v, want %+v", got, saved)
	}
}

// Another tenant's record is not found: the hook does not run, so it can
// never be reached for a record the transaction's tenant does not own.
func TestAfterLockDoesNotRunForAnotherTenantsRecord(t *testing.T) {
	e := migrated(t)
	a, b := seedTenant(t, e), seedTenant(t, e)
	p := newPipeline(e, nil)
	id := mustCreate(t, e, p, a, map[string]any{"title": "t"}).RecordID
	before := footprintOf(t, e, a.id, id)
	called := false
	cmd := stepCmd(b, id, 1, "cross", map[string]any{"summary": "b"})
	cmd.AfterLock = func(context.Context, pgx.Tx) error { called = true; return nil }
	if _, err := write(context.Background(), e, p, b.id, cmd); !errors.Is(err, pipeline.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
	if called {
		t.Error("the hook ran for another tenant's record")
	}
	if got := footprintOf(t, e, a.id, id); got != before {
		t.Errorf("tenant A's record %+v, want %+v", got, before)
	}
}

// Without the hook an update sends exactly the statements it did before; with
// it, one more: the lock, right before the UPDATE.
func TestAfterLockCostsNothingWhenUnset(t *testing.T) {
	e := migrated(t)
	f := seedTenant(t, e)
	p := newPipeline(e, nil)
	log := &sqlLog{}
	cfg := serverPoolConfig(t, appDSN(t, e.platform))
	cfg.ConnConfig.Tracer = log
	traced := e
	traced.app = newPool(t, cfg)

	statements := func(hook func(context.Context, pgx.Tx) error) []string {
		id := mustCreate(t, e, p, f, map[string]any{"title": "t"}).RecordID
		cmd := stepCmd(f, id, 1, id.String(), map[string]any{"summary": "new"})
		cmd.AfterLock = hook
		var out []string
		if err := tenancy.InTenantTx(context.Background(), traced.app, f.id, func(tx pgx.Tx) error {
			log.take()
			_, err := p.Write(context.Background(), tx, cmd)
			out = log.take()
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	const lock = "FOR NO KEY UPDATE"
	without := statements(nil)
	with := statements(func(context.Context, pgx.Tx) error { return nil })
	if n := statementsWith(without, lock); n != 0 {
		t.Errorf("%d lock statements without the hook, want 0", n)
	}
	if len(with) != len(without)+1 || statementsWith(with, lock) != 1 {
		t.Fatalf("%d statements with the hook (%d locks), %d without; want one more, the lock", len(with), statementsWith(with, lock), len(without))
	}
	for i, sql := range with {
		if strings.Contains(sql, lock) && (i+1 == len(with) || !strings.HasPrefix(strings.TrimSpace(with[i+1]), "UPDATE records")) {
			t.Errorf("the statement after the lock is not the record's UPDATE")
		}
	}
}

func statementsWith(sqls []string, part string) (n int) {
	for _, s := range sqls {
		if strings.Contains(s, part) {
			n++
		}
	}
	return n
}

// sqlLog is a pgx.QueryTracer that keeps the text of every single statement.
type sqlLog struct {
	mu   sync.Mutex
	sqls []string
}

func (l *sqlLog) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sqls = append(l.sqls, d.SQL)
	return ctx
}

func (*sqlLog) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// take returns the statements logged since the last take.
func (l *sqlLog) take() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := l.sqls
	l.sqls = nil
	return out
}
