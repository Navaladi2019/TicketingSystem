//go:build integration

// A refused change of a workflow step that can go on (ADR-024 D14, TICK-1881;
// CI-16): the worker's RecordWriter.Apply through the real pipeline, as
// nava_worker under RLS, and the row it leaves in record_write_keys.

package pipeline_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/records/store"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
	"github.com/Navaladi2019/TicketingSystem/internal/workflowdefs"
)

// pausedDefinition is the incident type with a first state, paused, that only
// leads to open: a step that closes a paused record is refused, and is legal
// once somebody opened it.
func pausedDefinition() metadata.Definition {
	d := definition(strings.Replace(schemaV1, `["open", "closed"]`, `["paused", "open", "closed"]`, 1))
	d.States = metadata.StateModel{Initial: "paused", States: []string{"paused", "open", "closed"},
		Transitions: []metadata.Transition{{From: "paused", To: "open"}, {From: "open", To: "closed"}}}
	return d
}

func (r closingRun) applyOut(t *testing.T, w worker, set map[string]any) (workerguard.Exit, error) {
	t.Helper()
	var exit workerguard.Exit
	err := asRun(t, r.f.id, r.run, func(ctx context.Context) (err error) {
		exit, err = w.writer.Apply(ctx, r.f.id, r.record, uuid.New(), r.cause, r.key.String(), set)
		return err
	})
	return exit, err
}

func (r closingRun) wantExit(t *testing.T, w worker, set map[string]any, want workerguard.Exit) {
	t.Helper()
	if got, err := r.applyOut(t, w, set); err != nil || got != want {
		t.Errorf("Apply = %q, %v; want %q", got, err, want)
	}
}

// keyRow is the step's record_write_keys row, "" for none:
// action/way_out/version/schema_version/whether it has an audit entry.
func (r closingRun) keyRow(t *testing.T, e env) string {
	t.Helper()
	var s string
	err := e.super.QueryRow(context.Background(), `SELECT concat_ws('/', k.action, coalesce(k.way_out, '-'), k.version, k.schema_version, k.audit_entry_id IS NOT NULL)
		FROM record_write_keys k JOIN records r ON r.tenant_id = k.tenant_id AND r.id = k.record_id AND r.entity_definition_id = k.definition_id
		WHERE k.tenant_id = $1 AND k.idempotency_key = $2 AND k.record_id = $3 AND k.actor_principal_id IS NULL`, r.f.id, r.key.String(), r.record).Scan(&s)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal(err)
	}
	return s
}

// closes is a step's set that a paused record refuses and an open one takes.
func closes() map[string]any { return map[string]any{"status": "closed"} }

// open moves the run's record from paused to open, as a person would.
func (r closingRun) open(t *testing.T, e env) {
	t.Helper()
	v := versionOf(t, e, r.record)
	if _, err := write(context.Background(), e, newPipeline(e, nil), r.f.id, updateCmd(r.f, r.record, v, map[string]any{"status": "open"})); err != nil {
		t.Fatal(err)
	}
}

// CI-16: a change the record's rules refuse answers on_rejected, writes its
// key row and nothing else, and answers the same when it is asked again, also
// after the record was corrected and the cause went stale. A saved change
// answers next the same way.
func TestApplyStoresTheWayOutWithTheKey(t *testing.T) {
	e := migrated(t)
	f := seedTenantWith(t, e, pausedDefinition())
	w := newWorker(t, e)
	for name, set := range map[string]map[string]any{
		"validation":                {"priority": "urgent"},
		"illegal state change":      closes(),
		"after the row was changed": {"summary": "https://user:secret@example.test/x"},
	} {
		t.Run("refused by "+name, func(t *testing.T) {
			r := newClosingRun(t, e, f)
			before := footprintOf(t, e, f.id, r.record)
			before.writeKeys++
			for _, repeat := range []string{"the first attempt", "a repeat"} {
				r.wantExit(t, w, set, workerguard.ExitOnRejected)
				if got := footprintOf(t, e, f.id, r.record); got != before {
					t.Errorf("after %s %+v, want %+v: the key row and nothing else", repeat, got, before)
				}
				if got := r.keyRow(t, e); got != "no_write/on_rejected/1/1/f" {
					t.Errorf("after %s the key row is %q", repeat, got)
				}
			}
		})
	}
	t.Run("the record was corrected", func(t *testing.T) {
		r := newClosingRun(t, e, f)
		r.wantExit(t, w, closes(), workerguard.ExitOnRejected)
		r.open(t, e)
		seedCauseRow(t, e, f.id, r.run, uuid.New(), 0, time.Now().Add(time.Minute))
		before := footprintOf(t, e, f.id, r.record)
		r.wantExit(t, w, closes(), workerguard.ExitOnRejected)
		if got := footprintOf(t, e, f.id, r.record); got != before {
			t.Errorf("the repeat left %+v, want %+v", got, before)
		}
	})
	t.Run("saved", func(t *testing.T) {
		r := newClosingRun(t, e, f)
		r.wantExit(t, w, map[string]any{"summary": "x"}, workerguard.ExitNext)
		seedCauseRow(t, e, f.id, r.run, uuid.New(), 0, time.Now().Add(time.Minute))
		saved := footprintOf(t, e, f.id, r.record)
		// The set would be refused now: a repeat does not look at it.
		r.wantExit(t, w, closes(), workerguard.ExitNext)
		if got := footprintOf(t, e, f.id, r.record); got != saved || saved.version != 2 {
			t.Errorf("after the repeat %+v, want %+v at version 2", got, saved)
		}
		if got := r.keyRow(t, e); got != "update/next/2/1/t" {
			t.Errorf("the key row is %q", got)
		}
	})
	t.Run("a step without on_rejected", func(t *testing.T) {
		r := newClosingRun(t, e, f)
		if err := r.apply(t, w); err != nil {
			t.Fatal(err)
		}
		if got := r.keyRow(t, e); got != "update/-/2/1/t" {
			t.Errorf("the key row is %q, want no way out", got)
		}
	})
}

// CI-16: what is no refusal by the record's rules is an error, with
// on_rejected as without it, and stores no way out.
func TestApplyDoesNotGoOnAfterOtherFailures(t *testing.T) {
	e := migrated(t)
	f := seedTenant(t, e)
	w := newWorker(t, e)
	set := map[string]any{"summary": "x"}
	for name, tc := range map[string]struct {
		change func(r *closingRun)
		want   error
	}{
		"the loop limit": {func(r *closingRun) {
			r.cause = seedCauseRow(t, e, f.id, r.run, uuid.New(), config.CascadeDepthLimit, time.Now().Add(time.Minute))
		}, interp.ErrLoopLimit},
		"a refused right": {func(r *closingRun) { r.cause = uuid.New() }, interp.ErrForbidden},
		"a closed run": {func(r *closingRun) {
			mustExec(t, e.super, `UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped' WHERE outbox_id = $1`, r.run)
		}, interp.ErrRunClosed},
		"no record": {func(r *closingRun) { r.record = uuid.New() }, interp.ErrNotFound},
		"a key of another record": {func(r *closingRun) {
			other := *r
			other.record = mustCreate(t, e, newPipeline(e, nil), f, map[string]any{"title": "other"}).RecordID
			other.wantExit(t, w, set, workerguard.ExitNext)
		}, interp.ErrValidation},
	} {
		t.Run(name, func(t *testing.T) {
			r := newClosingRun(t, e, f)
			tc.change(&r)
			if got, err := r.applyOut(t, w, set); !errors.Is(err, tc.want) || got != "" {
				t.Errorf("Apply = %q, %v; want %v", got, err, tc.want)
			}
			if got := r.keyRow(t, e); got != "" {
				t.Errorf("it stored %q", got)
			}
		})
	}
}

// heldDefinitions stops the first Current read until release is closed: after
// Apply looked its key up, and before it evaluates the change.
type heldDefinitions struct {
	entitytypes.Store
	held, release chan struct{}
}

func (d heldDefinitions) Current(ctx context.Context, tx pgx.Tx, key string) (*metadata.Compiled, int, error) {
	select {
	case d.held <- struct{}{}:
		<-d.release
	case <-d.release:
	}
	return d.Store.Current(ctx, tx, key)
}

// Two attempts at once take one way out. Attempt 1 looked its key up, found
// nothing and is held before its key insert; attempt 2 is refused and stores
// on_rejected; attempt 1 goes on, its change is valid, and it still writes
// nothing. Once the record was corrected in between, so attempt 1 also finds a
// newer version; once it was not, so attempt 1 gets as far as the insert.
func TestTwoAttemptsTakeOneWayOut(t *testing.T) {
	e := migrated(t)
	f := seedTenantWith(t, e, pausedDefinition())
	w := newWorker(t, e)
	for name, tc := range map[string]struct {
		set     map[string]any // attempt 1's
		correct bool
	}{
		"the record was corrected": {closes(), true},
		"the record did not move":  {map[string]any{"summary": "x"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			r := newClosingRun(t, e, f)
			defs := heldDefinitions{held: make(chan struct{}), release: make(chan struct{})}
			first := newWorker(t, e)
			first.writer.Pipeline = pipeline.New(authz.ACL{Policies: authz.PolicyStore{}, Definitions: entitytypes.Store{}}, defs,
				pipeline.NoopSink{}, pipeline.PoolRunner{Pool: first.pipePool}, pipeline.SystemClock{})
			type answer struct {
				exit workerguard.Exit
				err  error
			}
			done := make(chan answer, 1)
			go func() {
				exit, err := r.applyOut(t, first, tc.set)
				done <- answer{exit, err}
			}()
			select {
			case <-defs.held:
			case a := <-done:
				t.Fatalf("attempt 1 ended before it was held: %+v", a)
			}

			r.wantExit(t, w, closes(), workerguard.ExitOnRejected)
			if tc.correct {
				r.open(t, e)
			}
			before := footprintOf(t, e, f.id, r.record)
			close(defs.release)
			if a := <-done; a.err != nil || a.exit != workerguard.ExitOnRejected {
				t.Errorf("attempt 1 = %q, %v; want on_rejected", a.exit, a.err)
			}
			if got := footprintOf(t, e, f.id, r.record); got != before {
				t.Errorf("after attempt 1 %+v, want %+v: no write", got, before)
			}
		})
	}
}

// The other order: attempt 1 has saved the change but not committed when
// attempt 2 is refused. Attempt 2 waits for the key, and answers next too.
func TestRefusedAttemptAnswersTheSavedOne(t *testing.T) {
	e := migrated(t)
	f := seedTenantWith(t, e, pausedDefinition())
	w := newWorker(t, e)
	r := newClosingRun(t, e, f)
	ctx := context.Background()
	tx := holder(t, e)
	if _, err := tx.Exec(ctx, `INSERT INTO record_write_keys (tenant_id, idempotency_key, definition_id, action, record_id, number, version, schema_version, audit_entry_id, way_out)
		SELECT r.tenant_id, $2, r.entity_definition_id, 'update', r.id, '', 2, 1, gen_random_uuid(), 'next' FROM records r WHERE r.id = $1`, r.record, r.key.String()); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.wantExit(t, w, closes(), workerguard.ExitNext)
	}()
	waitForWorkerLockWait(t, e, 1)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	<-done
	if got := r.keyRow(t, e); got != "update/next/2/1/t" {
		t.Errorf("the key row is %q, want attempt 1's alone", got)
	}
}

// Stored rows: a saved change with no way out took next; a no_write row is no
// saved change, for Replayed or for the pipeline's own repeat check.
func TestStoredRowsOfASavedChangeAndOfNoWrite(t *testing.T) {
	e := migrated(t)
	f := seedTenantWith(t, e, pausedDefinition())
	w := newWorker(t, e)
	ctx := context.Background()

	saved := newClosingRun(t, e, f)
	if err := saved.apply(t, w); err != nil {
		t.Fatal(err)
	}
	saved.wantExit(t, w, closes(), workerguard.ExitNext)

	refused := newClosingRun(t, e, f)
	refused.wantExit(t, w, closes(), workerguard.ExitOnRejected)
	inTx(t, e, f.id, func(tx pgx.Tx) error {
		for _, tc := range []struct {
			r    closingRun
			want bool
		}{{saved, true}, {refused, false}} {
			if got, err := pipeline.Replayed(ctx, tx, f.system(), tc.r.record, tc.r.key.String()); err != nil || got != tc.want {
				t.Errorf("Replayed of %s = %t, %v; want %t", tc.r.keyRow(t, e), got, err, tc.want)
			}
		}
		return nil
	})
	cmd := stepCmd(f, refused.record, 1, "x", map[string]any{"summary": "y"})
	cmd.IdempotencyKey = refused.key.String()
	_, err := write(ctx, e, newPipeline(e, nil), f.id, cmd)
	if conflict := (*pipeline.ErrIdempotencyConflict)(nil); !errors.As(err, &conflict) {
		t.Errorf("a Write with a no_write row's key = %v, want *ErrIdempotencyConflict", err)
	}
}

// Closed run: the run is stopped between the refusal and the insert of the key
// row. The attempt is ErrRunClosed and leaves nothing.
func TestRefusedStepStoresNothingOnceItsRunIsClosed(t *testing.T) {
	e := migrated(t)
	f := seedTenantWith(t, e, pausedDefinition())
	w := newWorker(t, e)
	ctx := context.Background()
	for name, during := range map[string]string{
		"stopped": `UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped' WHERE outbox_id = $1`,
		"purged":  `DELETE FROM workflow_ref WHERE outbox_id = $1`,
	} {
		t.Run(name, func(t *testing.T) {
			r := newClosingRun(t, e, f)
			before := footprintOf(t, e, f.id, r.record)
			// The refusal itself waits for no lock, so the attempt stops where
			// it locks the run.
			tx := holder(t, e)
			if _, err := tx.Exec(ctx, during, r.run); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				_, err := r.applyOut(t, w, closes())
				done <- err
			}()
			waitForWorkerLockWait(t, e, 1)
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			if err := <-done; !errors.Is(err, interp.ErrRunClosed) {
				t.Errorf("Apply = %v, want ErrRunClosed", err)
			}
			if got := footprintOf(t, e, f.id, r.record); got != before {
				t.Errorf("after the refusal %+v, want %+v", got, before)
			}
		})
	}
}

// Isolation: a worker in tenant A's transaction neither reads nor inserts a
// no_write row of tenant B, and A's own step under B's key is A's.
func TestNoWriteRowsAreTheirTenantsOwn(t *testing.T) {
	e := migrated(t)
	a, b := seedTenantWith(t, e, pausedDefinition()), seedTenantWith(t, e, pausedDefinition())
	w := newWorker(t, e)
	ctx := context.Background()
	ofB := newClosingRun(t, e, b)
	ofB.wantExit(t, w, closes(), workerguard.ExitOnRejected)

	err := tenancy.InTenantTx(ctx, w.pool, a.id, func(tx pgx.Tx) error {
		if k, err := store.WriteKeyByKey(ctx, tx, b.id, nil, ofB.key.String()); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("tenant A read tenant B's row: %+v, %v", k, err)
		}
		if out, found, err := pipeline.StoredWayOut(ctx, tx, a.system(), ofB.record, ofB.key.String()); err != nil || found {
			t.Errorf("StoredWayOut in tenant A = %q, %t, %v; want nothing", out, found, err)
		}
		if _, _, err := pipeline.StoredWayOut(ctx, tx, b.system(), ofB.record, ofB.key.String()); !errors.Is(err, authz.ErrForbidden) {
			t.Errorf("StoredWayOut naming tenant B's actor = %v, want ErrForbidden", err)
		}
		hook := func(context.Context, pgx.Tx) error { return nil }
		n := pipeline.NoWrite{Actor: a.system(), RecordID: ofB.record, Version: 1, IdempotencyKey: "k", WayOut: "on_rejected", AfterLock: hook}
		if err := pipeline.StoreNoWrite(ctx, tx, n); !errors.Is(err, pipeline.ErrNotFound) {
			t.Errorf("StoreNoWrite of tenant B's record in tenant A = %v, want ErrNotFound", err)
		}
		n.Actor = b.system()
		if err := pipeline.StoreNoWrite(ctx, tx, n); !errors.Is(err, authz.ErrForbidden) {
			t.Errorf("StoreNoWrite as tenant B's actor = %v, want ErrForbidden", err)
		}
		var def uuid.UUID
		if err := e.super.QueryRow(ctx, `SELECT entity_definition_id FROM records WHERE id = $1`, ofB.record).Scan(&def); err != nil {
			return err
		}
		return store.InsertWriteKey(ctx, tx, &store.WriteKey{TenantID: b.id, IdempotencyKey: "forged", DefinitionID: def,
			Action: "no_write", RecordID: ofB.record, Version: 1, SchemaVersion: 1, WayOut: "on_rejected"})
	})
	var pe *pgconn.PgError
	if !errors.As(err, &pe) || pe.Code != "42501" {
		t.Errorf("inserting tenant B's no_write row in tenant A's transaction: %v, want the RLS refusal 42501", err)
	}
	ofA := newClosingRun(t, e, a)
	ofA.key = ofB.key
	ofA.wantExit(t, w, map[string]any{"summary": "x"}, workerguard.ExitNext)
	if got := ofB.keyRow(t, e); got != "no_write/on_rejected/1/1/f" {
		t.Errorf("tenant B's row is %q", got)
	}
}

const goesOnDefinition = `{"format": "nava.workflow/v1", "trigger": {"on": "record.created", "entity": "incident"},
  "start": "close", "steps": [
    {"key": "close", "type": "update_record", "set": {"status": "closed"}, "next": "closed", "on_rejected": "note"},
    {"key": "note", "type": "update_record", "set": {"summary": "not closed"}, "next": "refused"},
    {"key": "closed", "type": "end", "result": "closed"},
    {"key": "refused", "type": "end", "result": "refused"}]}`

// Read, not publish: publish refuses a definition with on_rejected and result
// and writes nothing, and the same definition stored as a version loads through
// the worker's reader, and its steps run: the refused one goes on at
// on_rejected, the next one answers nothing.
func TestAStoredVersionWithOnRejectedRunsThoughPublishRefusesIt(t *testing.T) {
	e := migrated(t)
	f := seedTenantWith(t, e, pausedDefinition())
	w := newWorker(t, e)
	ctx := context.Background()

	for _, dry := range []bool{true, false} {
		err := tenancy.InTenantTx(ctx, e.app, f.id, func(tx pgx.Tx) error {
			_, err := workflowdefs.Store{}.Publish(ctx, tx, f.id, workflowdefs.PublishInput{
				Key: "goes_on", PublishedBy: f.principal.PrincipalID, Body: []byte(goesOnDefinition), DryRun: dry})
			return err
		})
		if inv := (*workflowdefs.InvalidError)(nil); !errors.As(err, &inv) || len(inv.Fields) != 3 || inv.Fields[0].Rule != workflowdefs.RuleNotAvailable {
			t.Errorf("Publish (dry run %t) = %v, want three not_available entries", dry, err)
		}
	}
	if n := count(t, e.super, `SELECT count(*) FROM workflow_definitions WHERE tenant_id = $1`, f.id); n != 0 {
		t.Errorf("the refused publishes left %d definitions", n)
	}

	ids := interpVersion(t, goesOnDefinition).StepIDs
	raw, err := json.Marshal(ids)
	if err != nil {
		t.Fatal(err)
	}
	version := uuid.New()
	mustExec(t, e.super, `WITH v AS (INSERT INTO workflow_definition_versions (tenant_id, id, definition_id, version, body, body_sha256,
			step_ids, trigger_on, trigger_entity_definition_id, published_by)
			SELECT $1, $2, $3, 1, $4::text::json, sha256(convert_to($4::text, 'UTF8')), $5::text::jsonb, 'record.created', d.id, $6
			FROM entity_definitions d WHERE d.tenant_id = $1 AND d.key = $7 RETURNING tenant_id, definition_id, version)
		INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, version_after, actor_system, source, content_sha256)
		SELECT tenant_id, gen_random_uuid(), 'config', 'publish', 'workflow_definition', definition_id, version, 'system', 'system', sha256(''::bytea) FROM v`,
		f.id, version, workflowDefinition(t, e, f), goesOnDefinition, string(raw), f.principal.PrincipalID, entityKey)

	r := newClosingRun(t, e, f)
	acts := &interp.Activities{Tenants: workerguard.TenantStates{Pool: w.pool}, Definitions: workflowdefs.Reader{Pool: w.pool},
		Records: w.reader, Writer: w.writer}
	step := func(key string) (res *interp.ApplyResult) {
		t.Helper()
		if err := asRun(t, f.id, r.run, func(ctx context.Context) (err error) {
			res, err = acts.ApplyStep(ctx, interp.StepRef{DefinitionVersionID: version, RecordID: r.record, Step: ids[key], Cause: r.cause})
			return err
		}); err != nil {
			t.Fatalf("ApplyStep of %s: %v", key, err)
		}
		return res
	}
	want := interp.ApplyResult{Next: ids["note"], Exit: workerguard.ExitID(workerguard.ExitOnRejected)}
	if got := step("close"); got == nil || *got != want {
		t.Errorf("the refused step answered %+v, want %+v", got, want)
	}
	if got := step("note"); got != nil {
		t.Errorf("a step without on_rejected answered %+v, want nothing", got)
	}
	if got := footprintOf(t, e, f.id, r.record); got.version != 2 || got.summary != "not closed" || got.writeKeys != 2 {
		t.Errorf("record %+v, want the second step's write and both key rows", got)
	}
}
