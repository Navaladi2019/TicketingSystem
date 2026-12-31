package actionrun

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/records/cascade"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
)

// currentWorkflowSQL is the one place that says which version of a workflow
// an action starts: the current one of the tenant's workflow with this key on
// this record type. It also says whether the workflow is switched on.
const currentWorkflowSQL = `SELECT d.id, v.id, d.enabled FROM workflow_definitions d
JOIN workflow_definition_versions v ON v.tenant_id = d.tenant_id AND v.definition_id = d.id AND v.version = d.current_version
WHERE d.tenant_id = $1 AND d.entity_definition_id = $2 AND d.key = $3`

// errNoWorkflow is a defect: publish checks that the workflow exists, and
// nothing removes one.
var errNoWorkflow = errors.New("actionrun: the action starts a workflow that doesn't exist")

// startWorkflows starts the action's workflows on rec, the record as the
// action's save left it, whatever their own trigger and "when" say. Each
// start is claimed under the save's cause (I9), so a chain of actions that
// start each other's workflows ends: a workflow that already ran on this
// record for the same cause is refused, and audited as cascade_cycle. A
// workflow that is switched off (ADR-024 D5) is refused too, before a claim, so
// it leaves no cascade_cycle entry and can start for this cause later.
func startWorkflows(ctx context.Context, tx pgx.Tx, req Request, t *target, rec *pipeline.Record) (started, refused []string, err error) {
	for _, s := range t.action.SideEffects {
		var definition, version uuid.UUID
		var enabled bool
		err := tx.QueryRow(ctx, currentWorkflowSQL, t.tenant, rec.EntityDefinitionID, s.Workflow).Scan(&definition, &version, &enabled)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, fmt.Errorf("%w: %s", errNoWorkflow, s.Workflow)
		}
		if err != nil {
			return nil, nil, fmt.Errorf("actionrun: read the workflow: %w", err)
		}
		if !enabled {
			refused = append(refused, s.Workflow)
			continue
		}
		claim, claimed, err := cascade.ClaimStart(ctx, tx, cascade.Key{RecordID: rec.ID, DefinitionID: definition})
		if err != nil {
			return nil, nil, fmt.Errorf("actionrun: %w", err)
		}
		if !claimed {
			ev := pipeline.Event{ActorID: req.Actor.PrincipalID, Source: req.Source}
			if err := pipeline.AuditSuppressedOnce(ctx, tx, claim, ev); err != nil {
				return nil, nil, fmt.Errorf("actionrun: %w", err)
			}
			refused = append(refused, s.Workflow)
			continue
		}
		// uuid.Nil: only people run actions (Request.Source), so no run started
		// this workflow. A caller that is a workflow step must pass its run.
		if _, err := outbox.EnqueueStart(ctx, tx, claim, uuid.Nil, outbox.InterpreterStart(claim, version)); err != nil {
			return nil, nil, fmt.Errorf("actionrun: start the workflow: %w", err)
		}
		started = append(started, s.Workflow)
	}
	return started, refused, nil
}
