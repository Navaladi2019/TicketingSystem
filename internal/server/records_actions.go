package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/records/actionrun"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// runActionPattern is the mux pattern of runRecordAction.
const runActionPattern = "POST " + baseURL + "/api/v1/records/{entity}/{id}/actions/{key}"

// parseRunActionBody returns the `inputs` member as sent, nil when there is
// none; actionrun checks it once the caller may know of the action. Any other
// member is a 400 unknown_field and is not echoed.
func parseRunActionBody(body *api.RunRecordActionJSONRequestBody) (json.RawMessage, error) {
	if body == nil || len(*body) == 0 {
		return nil, nil
	}
	members, fe := decodeBody(*body)
	if fe != nil {
		return nil, &problemError{problem.ActionInputsInvalid, []problem.FieldError{*fe}, errors.New("invalid action body")}
	}
	for name := range members {
		if name != "inputs" {
			return nil, &problemError{problem.UnknownField, nil, errors.New("unknown field in action body")}
		}
	}
	return members["inputs"], nil
}

// RunRecordAction serves POST /api/v1/records/{entity}/{id}/actions/{key}
// (ADR-019-A3). The checks and the write are package actionrun's; the key's
// claim and its completion are in the same transaction.
func (h *handlers) RunRecordAction(ctx context.Context, req api.RunRecordActionRequestObject) (api.RunRecordActionResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if h.pool == nil || h.actions == nil {
		return nil, notImplemented()
	}
	id, idErr := uuid.Parse(req.Id)
	var resp api.RunRecordAction200JSONResponse
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		// The replay check comes first (I4): a taken key ends the
		// transaction here, whatever the rest of the request says.
		b := &pgx.Batch{}
		if err := idempotency.QueueHold(ctx, tx, b); err != nil {
			return err
		}
		if err := idempotency.ResolveClaim(ctx, tx, tx.SendBatch(ctx, b).Close()); err != nil {
			return err
		}
		inputs, err := parseRunActionBody(req.Body)
		if err != nil {
			return err
		}
		if impossibleKey(req.Entity) || idErr != nil {
			return pipeline.ErrNotFound
		}
		versions, _ := ifMatchVersions(req.Params.IfMatch)
		res, err := h.actions.Run(ctx, tx, actionrun.Request{
			EntityKey: req.Entity, RecordID: id, Action: req.Key, Versions: versions, Inputs: inputs,
			// Causation stays empty on purpose: origin and depth never come
			// from the request (TICK-88 security review).
			Actor: p, Source: pipeline.SourceUser,
		})
		if err != nil {
			return err
		}
		resp = api.RunRecordAction200JSONResponse{
			Body:    api.RecordActionRun{RecordId: id, Action: req.Key, DocumentVersion: int32(res.DocumentVersion), Version: res.Version}, //nolint:gosec // an integer column
			Headers: api.RunRecordAction200ResponseHeaders{ETag: etag(res.Version)},
		}
		return idempotency.CompleteInTx(ctx, tx, resp.VisitRunRecordActionResponse)
	}, tenancy.BeginInFirstBatch())
	if err != nil {
		return h.runActionRefusal(ctx, p, id, err)
	}
	return resp, nil
}

// runActionRefusal is the answer to a run that failed with err; its
// transaction has rolled back.
func (h *handlers) runActionRefusal(ctx context.Context, p identity.Principal, id uuid.UUID, err error) (api.RunRecordActionResponseObject, error) {
	var (
		stale *actionrun.StaleError
		in    *actionrun.InputsError
	)
	switch {
	case errors.Is(err, idempotency.ErrSettled):
		// The middleware answers from the key; this response is dropped.
		return settledRunAction{}, nil
	case errors.Is(err, pipeline.ErrNotFound):
		return h.notFound(ctx), nil
	case errors.Is(err, actionrun.ErrNoVersion):
		return nil, &problemError{problem.IfMatchRequired, nil, err}
	case errors.As(err, &stale):
		return h.versionConflict(ctx, stale.Current), nil
	case errors.Is(err, pipeline.ErrVersionConflict):
		// A writer committed between the checks and the write.
		current, rerr := h.currentVersion(ctx, p.TenantID, id)
		if errors.Is(rerr, pipeline.ErrNotFound) {
			return h.notFound(ctx), nil
		}
		if rerr != nil {
			return nil, rerr
		}
		return h.versionConflict(ctx, current), nil
	case errors.As(err, &in):
		fields := make([]problem.FieldError, len(in.Problems))
		for i, f := range in.Problems {
			fields[i] = invalid(f.Pointer, f.Rule)
		}
		return nil, &problemError{problem.ActionInputsInvalid, fields, err}
	case errors.Is(err, actionrun.ErrCriteria):
		return nil, &problemError{problem.ActionCriteriaFailed, nil, err}
	}
	return nil, h.recordError(ctx, err, nil, "")
}

// settledRunAction is settledCreate for RunRecordAction.
type settledRunAction struct{}

func (settledRunAction) VisitRunRecordActionResponse(http.ResponseWriter) error { return nil }

func (r *notFoundResponse) VisitRunRecordActionResponse(w http.ResponseWriter) error {
	return r.write(w)
}

func (r *versionConflictResponse) VisitRunRecordActionResponse(w http.ResponseWriter) error {
	return r.VisitPatchRecordResponse(w)
}
