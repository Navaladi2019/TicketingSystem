package server

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/cursor"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workflowdefs"
	"github.com/Navaladi2019/TicketingSystem/internal/workflowruns"
)

// The board of a workflow (ADR-024 D8, ADR-024-E4 E4-6 and E4-7; TICK-1969).
// What is counted, and as what, is decided in internal/workflowruns.

// getWorkflowBoardRoute names the list of cards in its cursors.
const getWorkflowBoardRoute = "getWorkflowBoard"

func (r *notFoundResponse) VisitGetWorkflowBoardResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *jsonResponse) VisitGetWorkflowBoardResponse(w http.ResponseWriter) error {
	return r.write(w)
}

// GetWorkflowBoard serves GET /api/v1/workflow-definitions/{key}/board: the
// number of runs by step, or with runs the cards of one entry. Everything a
// request reads is one snapshot, so the numbers add up.
func (h *handlers) GetWorkflowBoard(ctx context.Context, req api.GetWorkflowBoardRequestObject) (api.GetWorkflowBoardResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if h.pool == nil || h.cursors == nil || h.acl == nil {
		return nil, notImplemented()
	}
	cards, err := h.boardCards(ctx, req)
	if err != nil {
		return nil, err
	}
	var out any
	err = tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		if _, err := readWorkflows(ctx, tx, p); err != nil {
			return err
		}
		if !workflowdefs.KeyPattern.MatchString(req.Key) {
			return workflowruns.ErrNotFound
		}
		r := h.runReader(tx, p)
		wf, err := r.Workflow(ctx, req.Key, req.Params.Version)
		if err != nil {
			return err
		}
		if cards != nil {
			out, err = h.cardPage(ctx, tx, p, r, wf, cards)
			return err
		}
		b, err := r.Board(ctx, wf)
		if err == nil {
			out = boardBody(wf, b)
		}
		return err
	}, tenancy.ReadOnlySnapshot())
	if runNotFound(err) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, workflowError(err)
	}
	return newJSONResponse(http.StatusOK, out)
}

func boardBody(wf *workflowruns.Workflow, b *workflowruns.Board) api.WorkflowBoard {
	out := api.WorkflowBoard{Failed: runCount(b.Failed), Steps: make([]api.WorkflowBoardStep, len(b.Steps)), Hidden: runCountOrNull(b.Hidden)}
	out.Workflow.Key, out.Workflow.Name, out.Workflow.CurrentVersion = wf.Key, b.Name, b.Current
	for i, s := range b.Steps {
		out.Steps[i] = api.WorkflowBoardStep{Id: s.ID, Key: s.Key, Label: s.Label, InCurrentVersion: s.InCurrent, Version: s.Version, Runs: runCount(s.Runs)}
	}
	return out
}

// runCount leaves the number out if not every run was counted: it would tell
// how many were read and not shown.
func runCount(c workflowruns.Count) api.WorkflowRunCount {
	if c.NotAll {
		return api.WorkflowRunCount{NotAllCounted: true}
	}
	return api.WorkflowRunCount{Count: &c.N}
}

func runCountOrNull(c *workflowruns.Count) *api.WorkflowRunCountOrNull {
	if c == nil {
		return nil
	}
	out := api.WorkflowRunCountOrNull(runCount(*c))
	return &out
}

// boardCards is what a request for cards asks for.
type boardCards struct {
	entry  workflowruns.Entry
	claims cursor.Claims
	after  uuid.UUID
	limit  int
}

// boardCards reads the parameters of a request for cards, nil if it is for the
// numbers.
func (h *handlers) boardCards(ctx context.Context, req api.GetWorkflowBoardRequestObject) (*boardCards, error) {
	if req.Params.Runs == nil {
		return nil, nil //nolint:nilnil // no cards asked for
	}
	out := &boardCards{limit: defaultListLimit}
	switch runs := *req.Params.Runs; runs {
	case "failed":
		out.entry.Failed = true
	case "hidden":
		out.entry.Hidden = true
	default:
		// uuid.Parse also takes other spellings than the one the board gives.
		id, err := uuid.Parse(runs)
		if err != nil || len(runs) != len(uuid.Nil.String()) {
			return nil, listInvalid("/query/runs", "enum")
		}
		out.entry.Step = id
	}
	if req.Params.Limit != nil {
		out.limit = *req.Params.Limit
	}
	filter := url.Values{"key": {req.Key}, "runs": {out.entry.Step.String(), strconv.FormatBool(out.entry.Failed), strconv.FormatBool(out.entry.Hidden)}}
	if v := req.Params.Version; v != nil {
		filter.Set("version", strconv.FormatInt(*v, 10))
	}
	var err error
	if out.claims, err = cursor.ClaimsFor(ctx, getWorkflowBoardRoute, filter); err != nil {
		return nil, err
	}
	if req.Params.Cursor != nil {
		pos, err := h.cursors.Decode(out.claims, *req.Params.Cursor)
		if err == nil {
			out.after, err = uuid.FromBytes(pos)
		}
		if err != nil {
			return nil, &problemError{problem.InvalidCursor, nil, err}
		}
	}
	return out, nil
}

func (h *handlers) cardPage(ctx context.Context, tx pgx.Tx, p identity.Principal, r *workflowruns.Reader, wf *workflowruns.Workflow, ask *boardCards) (*api.WorkflowBoardCardList, error) {
	cards, more, err := r.Cards(ctx, wf, ask.entry, ask.after, ask.limit)
	if err != nil {
		return nil, err
	}
	out := &api.WorkflowBoardCardList{Items: make([]api.WorkflowBoardCard, len(cards))}
	if len(cards) == 0 {
		return out, nil
	}
	recs := make([]*pipeline.Record, len(cards))
	batch := &pgx.Batch{}
	for i, c := range cards {
		pipeline.QueueGet(batch, p.TenantID, c.RecordID, &recs[i])
	}
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return nil, fmt.Errorf("read the records of workflow runs: %w", err)
	}
	title, err := h.titles(ctx, tx, p, wf.Entity)
	if err != nil {
		return nil, err
	}
	for i, c := range cards {
		rec := recs[i]
		if rec == nil {
			return nil, fmt.Errorf("workflow run %s has no record", c.ID)
		}
		card := api.WorkflowBoardCard{
			Id: c.ID, State: api.WorkflowBoardCardState(c.CardState()), NeedsAttention: c.NeedsAttention(),
			Since: utc(c.Since), EndedAt: utc(c.EndedAt()),
		}
		card.Record.Entity, card.Record.Id, card.Record.Number, card.Record.Title = rec.EntityKey, rec.ID, rec.Number, title(rec)
		if f := r.Failure(c.Visible); f != nil {
			card.Failure = &struct {
				Code  string  `json:"code"`
				Exact bool    `json:"exact"`
				Label *string `json:"label"`
				Step  string  `json:"step"`
			}{f.Code, f.Exact, f.Label, f.Step}
		}
		out.Items[i] = card
	}
	if more {
		last := cards[len(cards)-1].ID
		next, err := h.cursors.Encode(ask.claims, last[:])
		if err != nil {
			return nil, err
		}
		out.NextCursor = &next
	}
	return out, nil
}
