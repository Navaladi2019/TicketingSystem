package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype"
	"github.com/Navaladi2019/TicketingSystem/internal/workflowdefs"
)

// The step types, and the check and publish of a draft (TICK-1883, ADR-024 D1,
// D13). As in workflowdrafts.go, who may ask is the first statement of the one
// transaction.

// checkDraftPattern is the mux pattern of checkWorkflowDefinitionDraft, a POST
// that writes nothing and so takes no Idempotency-Key.
const checkDraftPattern = "POST " + baseURL + "/api/v1/workflow-definitions/{key}/draft:check"

// publishDraftPattern is the mux pattern of publishWorkflowDefinitionDraft. Its
// If-Match names what is published, so it is part of the Idempotency-Key's
// request; so is that of deleteDraftPattern.
const publishDraftPattern = "POST " + baseURL + "/api/v1/workflow-definitions/{key}/draft:publish"

// deleteDraftPattern is the mux pattern of deleteWorkflowDefinitionDraft.
const deleteDraftPattern = "DELETE " + baseURL + "/api/v1/workflow-definitions/{key}/draft"

func (r *jsonResponse) VisitListWorkflowStepTypesResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *jsonResponse) VisitCheckWorkflowDefinitionDraftResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *jsonResponse) VisitPublishWorkflowDefinitionDraftResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitCheckWorkflowDefinitionDraftResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitPublishWorkflowDefinitionDraftResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *workflowDefResponse) VisitPublishWorkflowDefinitionDraftResponse(w http.ResponseWriter) error {
	return r.write(w)
}

// ListWorkflowStepTypes serves GET /api/v1/workflow-step-types.
func (h *handlers) ListWorkflowStepTypes(ctx context.Context, _ api.ListWorkflowStepTypesRequestObject) (api.ListWorkflowStepTypesResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok {
		return nil, errNoPrincipal
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	if err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		_, err := readWorkflows(ctx, tx, p)
		return err
	}); err != nil {
		return nil, workflowError(err)
	}
	out := struct {
		StepTypes []steptype.Description `json:"step_types"`
	}{[]steptype.Description{}}
	for _, t := range h.workflows.PublishableTypes() {
		d, err := t.Describe()
		if err != nil {
			return nil, err
		}
		out.StepTypes = append(out.StepTypes, d)
	}
	return newJSONResponse(http.StatusOK, out)
}

type workflowProblem struct {
	Step    *string `json:"step"`
	Pointer string  `json:"pointer"`
	Code    string  `json:"code"`
}

// workflowProblems is list as an answer shows it, never null.
func workflowProblems(list []workflowdefs.Problem) []workflowProblem {
	out := make([]workflowProblem, len(list))
	for i, p := range list {
		out[i] = workflowProblem(p)
	}
	return out
}

type workflowOpenRuns struct {
	Version int `json:"version"`
	Count   int `json:"count"`
}

// CheckWorkflowDefinitionDraft serves POST /api/v1/workflow-definitions/{key}/draft:check.
func (h *handlers) CheckWorkflowDefinitionDraft(ctx context.Context, req api.CheckWorkflowDefinitionDraftRequestObject) (api.CheckWorkflowDefinitionDraftResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok {
		return nil, errNoPrincipal
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	var c *workflowdefs.DraftCheck
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) (err error) {
		if err = authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		c, err = h.workflows.CheckDraft(ctx, tx, p.TenantID, req.Key, p.PrincipalID, h.fieldMasked(p))
		return err
	})
	if errors.Is(err, workflowdefs.ErrNotFound) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, workflowError(err)
	}
	runs := make([]workflowOpenRuns, len(c.OpenRuns))
	for i, r := range c.OpenRuns {
		runs[i] = workflowOpenRuns(r)
	}
	return newJSONResponse(http.StatusOK, struct {
		Problems       []workflowProblem  `json:"problems"`
		Warnings       []workflowProblem  `json:"warnings"`
		DateTrigger    any                `json:"date_trigger"`
		BaseVersion    int                `json:"base_version"`
		CurrentVersion int                `json:"current_version"`
		OpenRuns       []workflowOpenRuns `json:"open_runs"`
		OpenRunsCapped bool               `json:"open_runs_capped"`
	}{workflowProblems(c.Problems), workflowProblems(c.Warnings), dateTriggerJSON(c.DateTrigger), c.BaseVersion, c.CurrentVersion, runs, c.OpenRunsCapped})
}

// versionChanged is the 409 of a draft publish: which version is current, who
// published it, and when.
func (h *handlers) versionChanged(ctx context.Context, c *workflowdefs.VersionChangedError) (*jsonResponse, error) {
	body := struct {
		problem.Body
		CurrentVersion int             `json:"current_version"`
		PublishedBy    *workflowPerson `json:"published_by"`
		PublishedAt    *time.Time      `json:"published_at"`
	}{Body: h.reg.Body(ctx, problem.VersionChanged), CurrentVersion: c.Version}
	if c.PublishedBy != nil {
		body.PublishedBy = &workflowPerson{c.PublishedBy.ID, c.PublishedBy.DisplayName}
	}
	if c.PublishedAt != nil {
		at := c.PublishedAt.UTC()
		body.PublishedAt = &at
	}
	return newJSONResponse(http.StatusConflict, body)
}

// PublishWorkflowDefinitionDraft serves POST /api/v1/workflow-definitions/{key}/draft:publish.
func (h *handlers) PublishWorkflowDefinitionDraft(ctx context.Context, req api.PublishWorkflowDefinitionDraftRequestObject) (api.PublishWorkflowDefinitionDraftResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	var raw json.RawMessage
	if req.Body != nil {
		raw = *req.Body
	}
	var resp *workflowDefResponse
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		if err := authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		if err := checkWorkflowKey(req.Key); err != nil {
			return err
		}
		include, perr := parseDraftPublish(raw)
		if perr != nil {
			return perr
		}
		tags := parseDraftTags(req.Params.IfMatch)
		if len(tags) == 0 {
			return errIfMatchRequired
		}
		v, err := h.workflows.PublishDraft(ctx, tx, p.TenantID, workflowdefs.PublishDraftInput{
			Key: req.Key, PublishedBy: p.PrincipalID, IfMatch: tags, IncludeAlreadyDue: include, FieldMasked: h.fieldMasked(p)})
		if err != nil {
			return err
		}
		resp = &workflowDefResponse{status: http.StatusCreated, v: v, published: true}
		// The key completes in this transaction, with the write (TICK-482).
		return idempotency.CompleteInTx(ctx, tx, resp.VisitPublishWorkflowDefinitionDraftResponse)
	})
	if c, ok := errors.AsType[*workflowdefs.DraftConflictError](err); ok {
		return h.draftConflict(ctx, c.Current)
	}
	if c, ok := errors.AsType[*workflowdefs.VersionChangedError](err); ok {
		return h.versionChanged(ctx, c)
	}
	if errors.Is(err, workflowdefs.ErrNotFound) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, workflowError(err)
	}
	h.log.InfoContext(ctx, "workflow draft published",
		slog.String("tenant_id", p.TenantID.String()), slog.String("definition_key", resp.v.Key), slog.Int("version", resp.v.Version))
	return resp, nil
}

// parseDraftPublish reads {include_already_due?}.
func parseDraftPublish(raw json.RawMessage) (include bool, _ *problemError) {
	fields, perr := workflowBody(raw, "include_already_due")
	if perr != nil {
		return false, perr
	}
	if v, ok := fields["include_already_due"]; ok && (isNull(v) || json.Unmarshal(v, &include) != nil) {
		return false, workflowBodyProblem(problem.ValidationFailed, "/include_already_due", "type")
	}
	return include, nil
}
