package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/runview"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// What an AI agent said and did (TICK-1357, S39; ADR-012-A3 P11), for a holder
// of ai.runs.read. Who sees how much of a run is decided by
// internal/ai/runview.

// aiRunShown is what every reader of an AI run gets, and all that one with a
// mask gets. It is a type of its own, so that a field added to the others can't
// slip in here.
type aiRunShown struct {
	ID       uuid.UUID `json:"id"`
	Workflow uuid.UUID `json:"workflow_id"`
	Step     string    `json:"step_id"`
	Agent    struct {
		Key     string `json:"key"`
		Version int    `json:"version"`
	} `json:"agent"`
	CreatedAt     time.Time `json:"created_at"`
	OutcomeHidden bool      `json:"outcome_hidden"`
}

// aiRunItem is a run in the list for a reader from whom nothing is hidden.
type aiRunItem struct {
	aiRunShown
	Status     string     `json:"status"`
	ClosedAt   *time.Time `json:"closed_at"`
	Exit       *string    `json:"exit"`
	Applied    *bool      `json:"applied"`
	CostMicros *int64     `json:"cost_micros"`
	Currency   *string    `json:"currency"`
}

type aiRunUsage struct {
	InputTokens  int64 `json:"input_tokens"`
	OutputTokens int64 `json:"output_tokens"`
}

// aiRunBody is one run for a reader from whom nothing is hidden.
type aiRunBody struct {
	aiRunItem
	Autonomy          string               `json:"autonomy"`
	ModelVersion      int                  `json:"model_version"`
	Model             *string              `json:"model"`
	InstallationModel *string              `json:"installation_model"`
	Usage             aiRunUsage           `json:"usage"`
	TextExpired       bool                 `json:"text_expired"`
	Turns             []runview.Turn       `json:"turns"`
	Actions           []runview.Action     `json:"actions"`
	Suggestions       []runview.Suggestion `json:"suggestions"`
	ChainHead         *string              `json:"chain_head"`
	ChainVerified     bool                 `json:"chain_verified"`
}

func newAIRunShown(r *runview.Run) aiRunShown {
	out := aiRunShown{ID: r.ID, Workflow: r.Workflow, Step: r.Step, CreatedAt: r.CreatedAt.UTC(), OutcomeHidden: r.Level != runview.Full}
	out.Agent.Key, out.Agent.Version = r.AgentKey, r.AgentVersion
	return out
}

func (h *handlers) newAIRunItem(r *runview.Run) aiRunItem {
	o := r.Outcome
	return aiRunItem{
		aiRunShown: newAIRunShown(r), Status: o.Status, ClosedAt: utc(o.ClosedAt), Exit: o.Exit, Applied: o.Applied,
		CostMicros: o.CostMicros, Currency: nullable(h.ai.Currency()),
	}
}

func (r aiResponse) VisitGetAIRunResponse(w http.ResponseWriter) error        { return r.write(w) }
func (r aiResponse) VisitListAIRunsResponse(w http.ResponseWriter) error      { return r.write(w) }
func (r *notFoundResponse) VisitGetAIRunResponse(w http.ResponseWriter) error { return r.write(w) }

func (h *handlers) aiRunReader(tx pgx.Tx, p identity.Principal) *runview.Reader {
	return &runview.Reader{
		Tx: tx, Tenant: p.TenantID, Runs: h.runReader(tx, p),
		Readable: func(ctx context.Context, entity string, record uuid.UUID) (bool, error) {
			_, _, err := h.recordForRead(ctx, tx, p, entity, record)
			if isNotFound(err) {
				return false, nil
			}
			return err == nil, err
		},
	}
}

// readAIRuns runs fn for a holder of ai.runs.read. The permission is checked
// before anything is read.
func (h *handlers) readAIRuns(ctx context.Context, fn func(*runview.Reader) error) error {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return errNoPrincipal
	}
	if h.pool == nil || h.acl == nil {
		return notImplemented()
	}
	return tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		if err := authz.RequireAIPermission(ctx, tx, p, authz.PermAIRunsRead); err != nil {
			return err
		}
		return fn(h.aiRunReader(tx, p))
	}, tenancy.ReadOnlySnapshot())
}

// GetAIRun serves GET /api/v1/ai/runs/{id}.
func (h *handlers) GetAIRun(ctx context.Context, req api.GetAIRunRequestObject) (api.GetAIRunResponseObject, error) {
	var body any
	err := h.readAIRuns(ctx, func(r *runview.Reader) error {
		id, err := uuid.Parse(req.Id)
		if err != nil {
			return runview.ErrNotFound
		}
		run, err := r.Get(ctx, id)
		if err != nil {
			return err
		}
		if run.Level != runview.Full {
			body = newAIRunShown(run)
			return nil
		}
		d, err := r.Detail(ctx, run)
		if err != nil {
			return err
		}
		body = aiRunBody{
			aiRunItem: h.newAIRunItem(run), Autonomy: d.Autonomy, ModelVersion: d.ModelVersion, Model: d.Model, InstallationModel: d.InstallationModel,
			Usage: aiRunUsage{d.InputTokens, d.OutputTokens}, TextExpired: d.TextExpired, Turns: d.Turns, Actions: d.Actions, Suggestions: d.Suggestions,
			ChainHead: d.ChainHead, ChainVerified: d.ChainVerified,
		}
		return nil
	})
	if errors.Is(err, runview.ErrNotFound) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, aiError(err)
	}
	return aiResponse{http.StatusOK, -1, body}, nil
}

// ListAIRuns serves GET /api/v1/ai/runs?workflow_id=.
func (h *handlers) ListAIRuns(ctx context.Context, req api.ListAIRunsRequestObject) (api.ListAIRunsResponseObject, error) {
	items := []any{} // [] in JSON, never null
	err := h.readAIRuns(ctx, func(r *runview.Reader) error {
		runs, err := r.OfWorkflow(ctx, req.Params.WorkflowId)
		for _, run := range runs {
			if run.Level == runview.Full {
				items = append(items, h.newAIRunItem(run))
			} else {
				items = append(items, newAIRunShown(run))
			}
		}
		return err
	})
	if err != nil {
		return nil, aiError(err)
	}
	return aiResponse{http.StatusOK, -1, map[string]any{"items": items}}, nil
}

// aiRunIDs are the ids of the workflow run's AI runs by the key of their step:
// those that the caller may see, and none without ai.runs.read.
func (h *handlers) aiRunIDs(ctx context.Context, tx pgx.Tx, p identity.Principal, workflow uuid.UUID) (map[string]uuid.UUID, error) {
	err := authz.RequireAIPermission(ctx, tx, p, authz.PermAIRunsRead)
	if errors.Is(err, authz.ErrForbidden) {
		return nil, nil //nolint:nilnil // none to show
	}
	if err != nil {
		return nil, err
	}
	runs, err := h.aiRunReader(tx, p).OfWorkflow(ctx, workflow)
	if err != nil {
		return nil, err
	}
	out := make(map[string]uuid.UUID, len(runs))
	for _, r := range runs {
		out[r.Step] = r.ID
	}
	return out, nil
}
