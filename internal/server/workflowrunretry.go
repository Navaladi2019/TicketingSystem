package server

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/records/cascade"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/workflowruns"
)

// RetryWorkflowRun serves POST /api/v1/workflow-runs/{id}:retry (ADR-024 D9).
// Check order: the caller (403, before the run is looked up), a run they may see
// (404), then cascade.ClaimRetryStart's own checks (409). The new run's start,
// the audit entry and the Idempotency-Key's completion are one transaction.
func (h *handlers) RetryWorkflowRun(ctx context.Context, req api.RetryWorkflowRunRequestObject) (api.RetryWorkflowRunResponseObject, error) {
	var resp api.RetryWorkflowRun200JSONResponse
	err := h.asAdminPerson(ctx, func(tx pgx.Tx, p identity.Principal) error {
		if h.acl == nil {
			return notImplemented()
		}
		id, err := uuid.Parse(req.Id)
		if err != nil {
			return workflowruns.ErrNotFound
		}
		run, rec, err := h.visibleRun(ctx, tx, h.runReader(tx, p), p, id)
		if err != nil {
			return err
		}
		claim, err := cascade.ClaimRetryStart(ctx, tx, run.ID)
		if errors.Is(err, cascade.ErrAppliedUnknown) {
			return h.appliedUnknown(ctx, tx, p, run)
		}
		if err != nil {
			return err
		}
		next, err := outbox.EnqueueRetryStart(ctx, tx, claim)
		if err != nil {
			return err
		}
		if err := auditRetry(ctx, tx, p, claim, rec); err != nil {
			return err
		}
		out, err := h.workflowRun(ctx, tx, p, next)
		if err != nil {
			return err
		}
		resp = api.RetryWorkflowRun200JSONResponse(*out)
		return idempotency.CompleteInTx(ctx, tx, resp.VisitRetryWorkflowRunResponse)
	})
	switch {
	case runNotFound(err), errors.Is(err, cascade.ErrRecordNotFound): // the latter: purged since it was read
		return h.notFound(ctx), nil
	case errors.Is(err, cascade.ErrNotRetryable):
		return nil, &problemError{problem.NotRetryable, nil, err}
	case errors.Is(err, cascade.ErrAppliedUnknown):
		return nil, &problemError{problem.AppliedUnknown, nil, err}
	case errors.Is(err, cascade.ErrAlreadyRetried):
		return nil, &problemError{problem.AlreadyRetried, nil, err}
	case errors.Is(err, cascade.ErrWorkflowOff):
		return nil, &problemError{problem.WorkflowOff, nil, err}
	case err != nil:
		return nil, workflowError(err)
	}
	return resp, nil
}

// appliedUnknown is the refusal of a run whose AI step did something unknown. The
// code alone says that the run passed an AI step, so it is ErrNotRetryable for a
// person who may not know why the run failed (ADR-024-E4 E4-8).
func (h *handlers) appliedUnknown(ctx context.Context, tx pgx.Tx, p identity.Principal, run *workflowruns.Visible) error {
	r := h.runReader(tx, p)
	walks, err := r.Walks(ctx, run.ID)
	if err != nil {
		return err
	}
	if r.Page(run, walks).Failure == nil {
		return cascade.ErrNotRetryable
	}
	return cascade.ErrAppliedUnknown
}

// auditRetry writes the entry of a retry: the person, both runs, the record and
// the failed run's loop origin, null if it is no longer known: the new run has an
// origin of its own, so this is what still ties the two chains together. Neither
// the workflow nor the step is named, as in auditStop.
func auditRetry(ctx context.Context, tx pgx.Tx, p identity.Principal, c cascade.RetryClaim, rec *pipeline.Record) error {
	after, err := json.Marshal(map[string]*uuid.UUID{"new_run_id": new(c.OutboxID()), "record_id": &rec.ID, "old_origin_id": c.FailedOrigin()})
	if err != nil {
		return err
	}
	return auditRun(ctx, tx, p, audit.ActionRetry, c.FailedRun(), rec, after)
}

// retryReason is why the run can't be retried, nil if only the caller's role is
// in the way. The reasons that say how the run failed or which steps it passed are
// left out if the reader may not know why it failed.
func retryReason(r cascade.Refusal, failureShown bool) *api.WorkflowRunRetryReason {
	if r == "" {
		return nil
	}
	if !failureShown {
		switch r {
		case cascade.RefusedLoopLimit, cascade.RefusedOther, cascade.RefusedAIStep, cascade.RefusedAppliedUnknown:
			return nil
		}
	}
	return new(api.WorkflowRunRetryReason(r))
}
