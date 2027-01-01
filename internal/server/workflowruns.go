package server

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/jsondiff"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/cursor"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/requestid"
	"github.com/Navaladi2019/TicketingSystem/internal/records/cascade"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype/registry"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/visibility"
	"github.com/Navaladi2019/TicketingSystem/internal/workflowruns"
)

// The workflow runs of a record, one run, and the stop; the retry is in
// workflowrunretry.go (ADR-024 D7, D8, D11,
// D12; TICK-1958). What a reader may see of a run is decided by
// internal/workflow/visibility and nowhere else.

// listRecordRunsRoute names the list in its cursors.
const listRecordRunsRoute = "listRecordRuns"

func (r *notFoundResponse) VisitListRecordRunsResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitGetWorkflowRunResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitStopWorkflowRunResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitRetryWorkflowRunResponse(w http.ResponseWriter) error {
	return r.write(w)
}

// ListRecordRuns serves GET /api/v1/records/{entity}/{id}/runs: 404 for a
// record the caller can't read, then 403 for the person who raised it, unless
// they are a tenant admin or an auditor (ADR-024 D8).
func (h *handlers) ListRecordRuns(ctx context.Context, req api.ListRecordRunsRequestObject) (api.ListRecordRunsResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if h.pool == nil || h.cursors == nil || h.acl == nil {
		return nil, notImplemented()
	}
	id, perr := uuid.Parse(req.Id)
	if impossibleKey(req.Entity) || perr != nil {
		return h.notFound(ctx), nil
	}
	limit := defaultListLimit
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
	}
	claims, err := cursor.ClaimsFor(ctx, listRecordRunsRoute, url.Values{"entity": {req.Entity}, "id": {id.String()}})
	if err != nil {
		return nil, err
	}
	var (
		afterAt time.Time
		afterID uuid.UUID
	)
	if req.Params.Cursor != nil {
		pos, err := h.cursors.Decode(claims, *req.Params.Cursor)
		if err == nil {
			afterAt, afterID, err = decodeHistoryPos(pos)
		}
		if err != nil {
			return nil, &problemError{problem.InvalidCursor, nil, err}
		}
	}
	var (
		runs       []*workflowruns.Visible
		privileged bool
	)
	err = tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		rec, _, err := h.recordForRead(ctx, tx, p, req.Entity, id)
		if err != nil {
			return err
		}
		if privileged, err = readsRuns(ctx, tx, p); err != nil {
			return err
		}
		if !privileged && rec.RequesterID != nil && *rec.RequesterID == p.PrincipalID {
			return authz.ErrForbidden
		}
		// One more than the page: a cursor is given only if another run follows
		// that the caller may see.
		runs, err = h.runReader(tx, p).List(ctx, id, afterAt, afterID, limit+1)
		return err
	}, tenancy.ReadOnlySnapshot())
	if isNotFound(err) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, workflowError(err)
	}
	page := runs[:min(len(runs), limit)]
	out := api.ListRecordRuns200JSONResponse{Items: make([]api.RecordRun, len(page))}
	for i, r := range page {
		item := api.RecordRun{Id: r.ID, State: api.WorkflowRunState(r.State(privileged)), Result: runResult(r), CanOpen: privileged, RetryOf: r.RetryOf()}
		if privileged {
			item.StartedAt = utc(&r.StartedAt)
		}
		item.Workflow.Key, item.Workflow.Name = r.Version.Key, r.Version.Name
		out.Items[i] = item
	}
	if len(runs) > limit {
		last := page[len(page)-1]
		next, err := h.cursors.Encode(claims, encodeHistoryPos(last.StartedAt, last.ID))
		if err != nil {
			return nil, err
		}
		out.NextCursor = &next
	}
	return out, nil
}

// GetWorkflowRun serves GET /api/v1/workflow-runs/{id}. Staff who are neither
// tenant admin nor auditor get the 404 of an unknown run, before any run is
// read.
func (h *handlers) GetWorkflowRun(ctx context.Context, req api.GetWorkflowRunRequestObject) (api.GetWorkflowRunResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if h.pool == nil || h.acl == nil {
		return nil, notImplemented()
	}
	id, err := uuid.Parse(req.Id)
	if err != nil {
		return h.notFound(ctx), nil
	}
	var out *api.WorkflowRun
	err = tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		privileged, err := readsRuns(ctx, tx, p)
		if err != nil {
			return err
		}
		if !privileged {
			return workflowruns.ErrNotFound
		}
		out, err = h.workflowRun(ctx, tx, p, id)
		return err
	}, tenancy.ReadOnlySnapshot())
	if runNotFound(err) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, err
	}
	return api.GetWorkflowRun200JSONResponse(*out), nil
}

// StopWorkflowRun serves POST /api/v1/workflow-runs/{id}:stop. Check order: the
// caller (403, before the run is looked up), a run they may see (404), an open
// one (409). The stop, its audit entry and the Idempotency-Key's completion are
// one transaction.
func (h *handlers) StopWorkflowRun(ctx context.Context, req api.StopWorkflowRunRequestObject) (api.StopWorkflowRunResponseObject, error) {
	var resp api.StopWorkflowRun200JSONResponse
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
		if err := workflowruns.Stop(ctx, tx, p.TenantID, run.ID); err != nil {
			return err
		}
		if err := auditStop(ctx, tx, p, run.ID, rec); err != nil {
			return err
		}
		out, err := h.workflowRun(ctx, tx, p, id)
		if err != nil {
			return err
		}
		resp = api.StopWorkflowRun200JSONResponse(*out)
		return idempotency.CompleteInTx(ctx, tx, resp.VisitStopWorkflowRunResponse)
	})
	switch {
	case runNotFound(err):
		return h.notFound(ctx), nil
	case errors.Is(err, workflowruns.ErrClosed):
		return nil, &problemError{problem.RunClosed, nil, err}
	case err != nil:
		return nil, workflowError(err)
	}
	return resp, nil
}

func runNotFound(err error) bool { return errors.Is(err, workflowruns.ErrNotFound) || isNotFound(err) }

// auditStop writes the entry of a stop: the person, the run and the record, and
// neither the workflow nor the step, because the audit list isn't filtered by
// what a reader may see of runs (ADR-024 D11).
func auditStop(ctx context.Context, tx pgx.Tx, p identity.Principal, run uuid.UUID, rec *pipeline.Record) error {
	after, err := json.Marshal(map[string]string{"record_id": rec.ID.String()})
	if err != nil {
		return err
	}
	return auditRun(ctx, tx, p, audit.ActionStop, run, rec, after)
}

// auditRun writes the entry of what a person did to a run; after is the JSON
// object the diff shows as added.
func auditRun(ctx context.Context, tx pgx.Tx, p identity.Principal, action audit.Action, run uuid.UUID, rec *pipeline.Record, after []byte) error {
	diff, err := jsondiff.Diff(nil, after)
	if err != nil {
		return err
	}
	e := audit.Entry{
		Domain: audit.DomainRecord, Action: action, SubjectType: subjects.WorkflowRun, SubjectID: run,
		EntityDefinitionID: &rec.EntityDefinitionID,
		Actor:              audit.Actor{PrincipalID: &p.PrincipalID}, Source: audit.SourceUser, Diff: diff,
	}
	if id := requestid.FromContext(ctx); id != "" {
		e.RequestID = &id
	}
	if _, err := audit.Append(ctx, tx, e); err != nil {
		return fmt.Errorf("audit the %s of a workflow run: %w", action, err)
	}
	return nil
}

// readsRuns reports whether the caller is a tenant admin or an auditor.
func readsRuns(ctx context.Context, tx pgx.Tx, p identity.Principal) (bool, error) {
	_, err := readWorkflows(ctx, tx, p)
	if errors.Is(err, authz.ErrForbidden) {
		return false, nil
	}
	return err == nil, err
}

// stepType looks up a step type, published or not, that a run can have.
func (h *handlers) stepType(name def.StepType) (steptype.Type, bool) {
	types := registry.All
	if h.workflows.StepTypes != nil {
		types = h.workflows.StepTypes
	}
	for _, t := range types() {
		if t.Name == name {
			return t, true
		}
	}
	return steptype.Type{}, false
}

func (h *handlers) runReader(tx pgx.Tx, p identity.Principal) *workflowruns.Reader {
	return &workflowruns.Reader{
		Tx: tx, Tenant: p.TenantID, Types: h.stepType,
		Mask: func(ctx context.Context, entity string) (visibility.Mask, error) {
			cur, _, err := h.currentType(ctx, tx, p, entity)
			if err == nil {
				var pol *authz.Policy
				if pol, err = h.policy(ctx, tx, p, entity); err == nil {
					return visibility.MaskOf(pol, p, cur.FixedColumns()), nil
				}
			}
			if isNotFound(err) {
				return visibility.Mask{}, nil // hides everything
			}
			return visibility.Mask{}, err
		},
		Read: func(ctx context.Context, entity string, argBase int) (authz.ListRead, error) {
			_, _, err := h.currentType(ctx, tx, p, entity)
			if err == nil {
				var pol *authz.Policy
				if pol, err = h.policy(ctx, tx, p, entity); err == nil {
					pol, err = authz.ResolveUnder(ctx, tx, pol, p)
				}
				if err == nil {
					return authz.ReadList(pol, p, "r", argBase), nil
				}
			}
			if isNotFound(err) {
				return authz.ListRead{CountWhere: "false"}, nil
			}
			return authz.ListRead{}, err
		},
		NothingMasked: func(ctx context.Context) (bool, error) {
			masks, err := h.acl.ReadMasks(ctx, tx, p)
			return err == nil && len(masks) == 0, err
		},
	}
}

// visibleRun returns the run and its record if the caller may see both.
func (h *handlers) visibleRun(ctx context.Context, tx pgx.Tx, r *workflowruns.Reader, p identity.Principal, id uuid.UUID) (*workflowruns.Visible, *pipeline.Record, error) {
	run, err := r.Get(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	seen, err := r.See(ctx, run)
	if err != nil {
		return nil, nil, err
	}
	if seen == nil {
		return nil, nil, workflowruns.ErrNotFound
	}
	rec, _, err := h.recordForRead(ctx, tx, p, seen.Version.Entity, run.RecordID)
	return seen, rec, err
}

// workflowRun is the run's page for a tenant admin or an auditor.
func (h *handlers) workflowRun(ctx context.Context, tx pgx.Tx, p identity.Principal, id uuid.UUID) (*api.WorkflowRun, error) {
	r := h.runReader(tx, p)
	run, rec, err := h.visibleRun(ctx, tx, r, p, id)
	if err != nil {
		return nil, err
	}
	walks, err := r.Walks(ctx, id)
	if err != nil {
		return nil, err
	}
	title, err := h.titles(ctx, tx, p, rec.EntityKey)
	if err != nil {
		return nil, err
	}
	var tenantState string
	if err := tx.QueryRow(ctx, `SELECT state FROM tenants WHERE id = $1`, p.TenantID).Scan(&tenantState); err != nil {
		return nil, fmt.Errorf("read the tenant's state: %w", err)
	}
	mayAct := false // whether the caller may stop and retry runs
	if (run.Open() || run.Failed()) && p.Kind == identity.PrincipalKindUser {
		err := authz.RequireTenantAdminTx(ctx, tx, p)
		if err != nil && !errors.Is(err, authz.ErrForbidden) {
			return nil, err
		}
		mayAct = err == nil
	}
	page := r.Page(run, walks)
	retryOf, retriedBy, err := r.Links(ctx, run.Run)
	if err != nil {
		return nil, err
	}
	out := &api.WorkflowRun{
		Id: run.ID, State: api.WorkflowRunState(run.State(true)), Result: runResult(run), StartedAt: run.StartedAt.UTC(), EndedAt: utc(run.EndedAt()),
		StartedBy: api.WorkflowRunStartedBy(run.StartedBy()), OnHold: tenantState == stateSuspended, CanStop: run.Open() && mayAct,
		EarlierStepsMissing: page.EarlierMissing, FurtherStepsHidden: page.FurtherHidden,
		Steps:   make([]api.WorkflowRunStep, len(page.Steps)),
		RetryOf: runLink(retryOf), RetriedBy: runLink(retriedBy),
	}
	if run.Failed() {
		refusal, err := cascade.RetryRefusal(ctx, tx, run.ID)
		if err != nil {
			return nil, err
		}
		out.Retry = &struct {
			Allowed bool                        `json:"allowed"`
			Reason  *api.WorkflowRunRetryReason `json:"reason"`
		}{refusal == "" && mayAct, retryReason(refusal, page.Failure != nil)}
	}
	out.Workflow.Key, out.Workflow.Name = run.Version.Key, run.Version.Name
	out.Workflow.Version, out.Workflow.CurrentVersion = run.Version.Number, run.Version.Current
	out.Record.Entity, out.Record.Id, out.Record.Number, out.Record.Title = rec.EntityKey, rec.ID, rec.Number, title(rec)
	aiRuns, err := h.aiRunIDs(ctx, tx, p, run.ID)
	if err != nil {
		return nil, err
	}
	for i, s := range page.Steps {
		out.Steps[i] = api.WorkflowRunStep{
			Key: s.Key, Label: s.Label, Type: string(s.Type), Status: api.WorkflowRunStepStatus(s.Status), At: s.At.UTC(),
			Exit: s.Exit, ExitLabel: s.ExitLabel, WaitingUntil: utc(s.WaitingUntil),
		}
		if id, ok := aiRuns[s.Key]; ok {
			out.Steps[i].AiRunId = &id
		}
	}
	if f := page.Failure; f != nil {
		out.Failure = &struct {
			Code  string `json:"code"`
			Exact bool   `json:"exact"`
			Step  string `json:"step"`
		}{f.Code, f.Exact, f.Step}
	}
	return out, nil
}

func runLink(l *workflowruns.Link) *api.WorkflowRunLink {
	if l == nil {
		return nil
	}
	return &api.WorkflowRunLink{Id: l.ID, StartedAt: utc(l.StartedAt)}
}

func runResult(r *workflowruns.Visible) *api.WorkflowRunResult {
	res := r.Result()
	if res == nil {
		return nil
	}
	return &api.WorkflowRunResult{Key: res.Key, Label: res.Label}
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// titles returns what gives a record of the type its one-line title, found as
// the ticket page finds it (summaryOf in console/src/shared/raise/data.ts): the
// first text property, in the order of the schema, that has a value. It is nil
// if there is none, or if a property before it is hidden from the caller.
func (h *handlers) titles(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string) (func(*pipeline.Record) *string, error) {
	pol, err := h.policy(ctx, tx, p, entity)
	if err != nil {
		return nil, err
	}
	cur, err := h.store.GetCurrent(ctx, tx, entity)
	if err != nil {
		return nil, err
	}
	names, err := textProperties(cur.Schema)
	if err != nil {
		return nil, fmt.Errorf("read the schema of %s: %w", entity, err)
	}
	return func(rec *pipeline.Record) *string {
		for _, name := range names {
			if !authz.Readable(pol, p, name) {
				return nil
			}
			if s, ok := rec.Data[name].(string); ok && s != "" {
				return &s
			}
		}
		return nil
	}, nil
}

// textProperties lists the schema's plain text properties in written order:
// strings without a fixed list of values and without a format.
func textProperties(schema []byte) ([]string, error) {
	var doc struct {
		Properties jsontext.Value `json:"properties"`
	}
	if err := json.Unmarshal(schema, &doc); err != nil {
		return nil, err
	}
	if len(doc.Properties) == 0 {
		return nil, nil
	}
	dec := jsontext.NewDecoder(bytes.NewReader(doc.Properties))
	if _, err := dec.ReadToken(); err != nil {
		return nil, err
	}
	var out []string
	for dec.PeekKind() != '}' {
		t, err := dec.ReadToken()
		if err != nil {
			return nil, err
		}
		name := t.String() // before ReadValue, which reuses the token's bytes
		v, err := dec.ReadValue()
		if err != nil {
			return nil, err
		}
		var prop struct {
			Type   any    `json:"type"`
			Format string `json:"format"`
			Enum   []any  `json:"enum"`
			OneOf  []any  `json:"oneOf"`
		}
		if err := json.Unmarshal(v, &prop); err != nil {
			return nil, err
		}
		if isText(prop.Type) && prop.Format == "" && prop.Enum == nil && prop.OneOf == nil {
			out = append(out, name)
		}
	}
	return out, nil
}

// isText reports whether a JSON Schema "type" is string, or string or null.
func isText(t any) bool {
	list, ok := t.([]any)
	if !ok {
		return t == "string"
	}
	rest := slices.DeleteFunc(slices.Clone(list), func(v any) bool { return v == "null" })
	return len(rest) == 1 && rest[0] == "string"
}
