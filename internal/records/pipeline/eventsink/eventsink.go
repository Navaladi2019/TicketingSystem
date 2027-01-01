// Package eventsink is the records pipeline's EventSink from S11b on (PLAN-003
// P3-42, D-3-14). In the write's transaction it:
//
//  1. starts nava.interpreter once for each published definition whose
//     current version's trigger matches the write's entity type and op: the
//     start is keyed by cascade.ClaimStart (ADR-001 A5) and enqueued by
//     outbox.EnqueueStart, with target_key nava.interpreter:<outbox id>
//     (D-3-13 as amended 2026-11-01). On a repeat claim it enqueues nothing
//     and writes the cascade_cycle entry through pipeline.AuditSuppressed
//     (A5-4);
//  2. signals each open interpreter run on the record that is waiting on
//     record_changed (workflow_ref.record_changed_signal_id is set), through
//     outbox.EnqueueSignal, with payload {"signal": <that id>}. It never
//     signals Event.WorkflowRef, the run whose own write this is (D-3-14), and
//     never a run that is not waiting (R9 head-of-line).
//
// outbox.EnqueueStart and outbox.EnqueueSignal write each row's
// workflow_cause row in the same transaction (D-3-29). Nothing here reads a
// payload, a definition body or record data: the tenant comes from the
// transaction, the causation from the record row (ClaimStart) or the write
// (Event.Causation), and record_changed_signal_id is copied as an opaque id.
package eventsink

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/records/cascade"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// The trigger_on values of workflow_definition_versions.
const (
	onCreated = def.OnRecordCreated
	onUpdated = def.OnRecordUpdated
	onDateDue = def.OnDateDue
)

// kindVersion is the kind_version of both interpreter rows.
const kindVersion = outbox.InterpreterKindVersion

const (
	// triggeredSQL finds the current published version of every definition
	// a write fires that is switched on (ADR-024 D5), record and date
	// triggers alike, with its stored trigger
	// and the tenant's time zone (index workflow_definition_versions_trigger,
	// a primary-key probe of workflow_definitions and one of tenants): one
	// query, as before date triggers. Ordered by definition, so two writes
	// claim their keys in one order.
	triggeredSQL = `SELECT v.definition_id, v.id, v.trigger_on, v.body->'trigger', t.time_zone FROM workflow_definition_versions v
JOIN workflow_definitions d ON d.tenant_id = v.tenant_id AND d.id = v.definition_id AND d.current_version = v.version
JOIN tenants t ON t.id = v.tenant_id
WHERE v.tenant_id = $1 AND v.trigger_entity_definition_id = $2 AND v.trigger_on IN ($3, '` + onDateDue + `') AND d.enabled
ORDER BY v.definition_id`
	// createTriggeredSQL is triggeredSQL's question for a create, as a
	// column of the pipeline's prefetch read of the entity type (aliased e):
	// is there anything to start? The same index serves it.
	createTriggeredSQL = `EXISTS (SELECT 1 FROM workflow_definition_versions v
JOIN workflow_definitions d ON d.tenant_id = v.tenant_id AND d.id = v.definition_id AND d.current_version = v.version
WHERE v.tenant_id = e.tenant_id AND v.trigger_entity_definition_id = e.id AND v.trigger_on IN ('` + onCreated + `', '` + onDateDue + `') AND d.enabled)`
	// waitingSQL finds the open interpreter runs on the record that wait on
	// record_changed, but the writing run (index workflow_ref_waiting).
	// Ascending by id: each EnqueueSignal locks its run's row until commit,
	// after the record's (ADR-012 D11's lock order).
	waitingSQL = `SELECT outbox_id, record_changed_signal_id FROM workflow_ref
WHERE tenant_id = $1 AND record_id = $2 AND kind = $3 AND closed_at IS NULL
  AND record_changed_signal_id IS NOT NULL AND outbox_id <> $4
ORDER BY outbox_id`
)

// Sink is the EventSink. It is safe for concurrent use.
type Sink struct {
	// Now is the clock a save's date.due check takes today from; nil is
	// time.Now.
	Now func() time.Time
}

var (
	_ pipeline.EventSink           = Sink{}
	_ pipeline.CreateTriggerQueuer = Sink{}
)

// CreateTriggeredSQL is true, on the pipeline's read of an entity type e,
// when a create of e fires a published definition, record.created or
// date.due. A create has no run on its record yet, so with none the sink has
// nothing to do (pipeline.CreateTriggerQueuer).
func (Sink) CreateTriggeredSQL() string { return createTriggeredSQL }

// RecordChanged starts the definitions ev fires and signals the runs waiting
// on the record, in tx (see the package comment). Any error rolls the write
// back.
func (s Sink) RecordChanged(ctx context.Context, tx pgx.Tx, ev pipeline.Event) error {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return fmt.Errorf("eventsink: %w", err)
	}
	if err := s.start(ctx, tx, tenant, ev); err != nil {
		return err
	}
	return signal(ctx, tx, tenant, ev)
}

func (s Sink) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// triggered is one definition a write may fire, at its current version: its
// trigger_on, its stored trigger and the tenant's time zone.
type triggered struct {
	definition, version uuid.UUID
	on                  string
	trigger             []byte
	zone                string
}

func (s Sink) start(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, ev pipeline.Event) error {
	on := onUpdated
	if ev.Op == pipeline.OpCreate {
		on = onCreated
	}
	rows, err := tx.Query(ctx, triggeredSQL, tenant, ev.EntityDefinitionID, on)
	if err != nil {
		return fmt.Errorf("eventsink: find triggered definitions: %w", err)
	}
	fired, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (triggered, error) {
		var t triggered
		err := r.Scan(&t.definition, &t.version, &t.on, &t.trigger, &t.zone)
		return t, err
	})
	if err != nil {
		return fmt.Errorf("eventsink: find triggered definitions: %w", err)
	}
	for _, t := range fired {
		tr, err := t.decode()
		if err != nil {
			return err
		}
		if t.on == onDateDue {
			if err := s.dueOnSave(ctx, tx, ev, t, tr); err != nil {
				return err
			}
			continue
		}
		// when is tested on the values after the write, on every write that
		// leaves it true: not edge-triggered (PLAN-019 C4). False starts
		// nothing and audits nothing.
		if tr.When != nil {
			_, after, err := values(ev)
			if err != nil {
				return err
			}
			if !tr.When.Holds(after) {
				continue
			}
		}
		c, claimed, err := cascade.ClaimStart(ctx, tx, cascade.Key{RecordID: ev.RecordID, DefinitionID: t.definition})
		if err != nil {
			return fmt.Errorf("eventsink: claim start: %w", err)
		}
		if !claimed {
			if err := pipeline.AuditSuppressed(ctx, tx, c, ev); err != nil {
				return err
			}
			continue
		}
		if _, err := outbox.EnqueueStart(ctx, tx, c, ev.WorkflowRef, outbox.InterpreterStart(c, t.version)); err != nil {
			return fmt.Errorf("eventsink: enqueue start: %w", err)
		}
	}
	return nil
}

// decode reads the stored trigger. A version stored with none (only a
// record trigger, written before triggers had members) reads as no when; a
// trigger the code can't read fails the write.
func (t triggered) decode() (def.Trigger, error) {
	var tr def.Trigger
	if len(t.trigger) != 0 {
		if err := json.Unmarshal(t.trigger, &tr); err != nil {
			return def.Trigger{}, fmt.Errorf("eventsink: read the trigger of definition %s version %s: %w", t.definition, t.version, err)
		}
	}
	if t.on == onDateDue && (tr.On != onDateDue || tr.Field == "") {
		return def.Trigger{}, fmt.Errorf("eventsink: definition %s version %s: stored as %s with no date.due trigger", t.definition, t.version, onDateDue)
	}
	return tr, nil
}

// dueOnSave fires a date.due trigger on a save that set an already-due date
// (ADR-019 D11, "Already due when saved"): only on a create, or a write that
// changed the field's date. The claim is cascade.ClaimStart, never a root
// claim, so the start keeps the write's cause and depth (I9). sweep_from
// limits sweeps only and does not apply here.
func (s Sink) dueOnSave(ctx context.Context, tx pgx.Tx, ev pipeline.Event, t triggered, tr def.Trigger) error {
	before, after, err := values(ev)
	if err != nil {
		return err
	}
	value, ok := datesweep.DueValue(after, tr.Field)
	if !ok {
		return nil
	}
	if ev.Op != pipeline.OpCreate {
		// The same date sent again is no change.
		if old, had := datesweep.DueValue(before, tr.Field); had && old.Equal(value) {
			return nil
		}
	}
	today, err := datesweep.Today(s.now(), t.zone)
	if err != nil {
		return fmt.Errorf("eventsink: %w", err)
	}
	if !datesweep.IsDue(value, tr.OffsetDays(), today) {
		return nil
	}
	_, err = datesweep.Fire(ctx, tx, datesweep.Trigger{
		DefinitionID: t.definition, VersionID: t.version,
		Field: tr.Field, OffsetDays: tr.OffsetDays(), When: tr.When,
	}, ev.RecordID, value, after, ev.WorkflowRef, cascade.ClaimStart, func(c cascade.Claim) error {
		return pipeline.AuditSuppressed(ctx, tx, c, ev)
	})
	if err != nil {
		return fmt.Errorf("eventsink: %w", err)
	}
	return nil
}

// values is ev.Values, which the pipeline always sets.
func values(ev pipeline.Event) (before, after map[string]any, err error) {
	if ev.Values == nil {
		return nil, nil, errors.New("eventsink: the event carries no values")
	}
	before, after, err = ev.Values()
	if err != nil {
		return nil, nil, fmt.Errorf("eventsink: %w", err)
	}
	return before, after, nil
}

// waiting is one run waiting on record_changed: its ref and the signal id
// it waits on.
type waiting struct{ ref, signal uuid.UUID }

func signal(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, ev pipeline.Event) error {
	rows, err := tx.Query(ctx, waitingSQL, tenant, ev.RecordID, outbox.InterpreterKind, ev.WorkflowRef)
	if err != nil {
		return fmt.Errorf("eventsink: find waiting runs: %w", err)
	}
	runs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (waiting, error) {
		var w waiting
		err := r.Scan(&w.ref, &w.signal)
		return w, err
	})
	if err != nil {
		return fmt.Errorf("eventsink: find waiting runs: %w", err)
	}
	for _, w := range runs {
		payload, err := json.Marshal(map[string]uuid.UUID{"signal": w.signal})
		if err != nil {
			return fmt.Errorf("eventsink: signal payload: %w", err)
		}
		_, err = outbox.EnqueueSignal(ctx, tx, w.ref, outbox.Entry{
			Kind:        outbox.InterpreterSignalKind,
			KindVersion: kindVersion,
			DedupeKey:   SignalDedupeKey(w.ref, ev.Version),
			RecordID:    ev.RecordID,
			Target:      outbox.TargetSignal{Kind: outbox.InterpreterKind, SignalName: outbox.InterpreterSignalKind},
			Causation:   ev.Causation,
			Payload:     payload,
		}, ev.Version)
		// The run closed after the lookup (a concurrent CloseWorkflowRef):
		// there is nobody to tell, and the write goes ahead.
		if errors.Is(err, outbox.ErrNoOpenWorkflow) {
			continue
		}
		if err != nil {
			return fmt.Errorf("eventsink: enqueue signal: %w", err)
		}
	}
	return nil
}

// StartDedupeKey is outbox.StartDedupeKey.
func StartDedupeKey(outboxID uuid.UUID) string { return outbox.StartDedupeKey(outboxID) }

// SignalDedupeKey is the dedupe_key of the record_changed signal to the run
// ref for the write that left its record at version: one per run and
// write, as every write moves the version.
func SignalDedupeKey(ref uuid.UUID, version int64) string {
	return fmt.Sprintf("%s:%s:%d", outbox.InterpreterSignalKind, ref, version)
}
