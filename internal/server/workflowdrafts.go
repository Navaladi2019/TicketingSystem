package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/cursor"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workflowdefs"
	"github.com/Navaladi2019/TicketingSystem/internal/workflowruns"
)

// The builder's workflow endpoints (TICK-1883, ADR-024 D1, D5): the list, old
// versions, the draft and on/off. Drafts and on/off are tenant-admin only;
// the list and published versions are also for auditors. The check is the
// first statement of the one transaction that reads or writes, and a body is
// not looked at before it.

const (
	listWorkflowDefinitionsRoute        = "listWorkflowDefinitions"
	listWorkflowDefinitionVersionsRoute = "listWorkflowDefinitionVersions"
)

// readWorkflows lets a tenant admin or an auditor pass; admin says which.
func readWorkflows(ctx context.Context, tx pgx.Tx, p identity.Principal) (admin bool, err error) {
	if err = authz.RequireTenantAdminTx(ctx, tx, p); !errors.Is(err, authz.ErrForbidden) {
		return err == nil, err
	}
	return false, authz.RequireAuditPermission(ctx, tx, p, authz.PermAuditRead)
}

// workflowError maps what the workflow store and the checks here return. A
// 404 and a 412 are responses of their own, so the handlers take them first.
func workflowError(err error) error {
	switch inv, invalidDef := errors.AsType[*workflowdefs.InvalidError](err); {
	case errors.Is(err, authz.ErrForbidden):
		return &problemError{problem.Forbidden, nil, err}
	case errors.Is(err, errIfMatchRequired):
		return &problemError{problem.IfMatchRequired, nil, err}
	case errors.Is(err, workflowdefs.ErrTooManyDrafts):
		return &problemError{problem.TooManyDrafts, nil, err}
	case invalidDef:
		fields := make([]problem.FieldError, len(inv.Fields))
		for i, f := range inv.Fields {
			fields[i] = problem.FieldError{Pointer: f.Pointer, Rule: f.Rule}
		}
		return &problemError{problem.WorkflowDefinitionInvalid, fields, err}
	}
	return err
}

// checkWorkflowKey refuses a write to a key no workflow can have.
func checkWorkflowKey(key string) error {
	if workflowdefs.KeyPattern.MatchString(key) {
		return nil
	}
	return &workflowdefs.InvalidError{Fields: []workflowdefs.FieldError{{Pointer: "/key", Rule: workflowdefs.RuleKey}}}
}

// jsonResponse is a rendered JSON answer; etag is optional.
type jsonResponse struct {
	status int
	etag   string
	body   []byte
}

func newJSONResponse(status int, v any) (*jsonResponse, error) {
	b, err := json.Marshal(v)
	return &jsonResponse{status: status, body: b}, err
}

func (r *jsonResponse) write(w http.ResponseWriter) error {
	contentType := "application/json"
	if r.status >= http.StatusBadRequest {
		contentType = problem.ContentType
	}
	w.Header().Set("Content-Type", contentType)
	if r.etag != "" {
		w.Header().Set("ETag", r.etag)
	}
	w.WriteHeader(r.status)
	_, err := w.Write(bytes.Clone(r.body))
	return err
}

func (r *jsonResponse) VisitListWorkflowDefinitionsResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *jsonResponse) VisitListWorkflowDefinitionVersionsResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *jsonResponse) VisitGetWorkflowDefinitionVersionResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *jsonResponse) VisitGetWorkflowDefinitionDraftResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *jsonResponse) VisitPutWorkflowDefinitionDraftResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *jsonResponse) VisitDeleteWorkflowDefinitionDraftResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *jsonResponse) VisitPutWorkflowDefinitionStateResponse(w http.ResponseWriter) error {
	return r.write(w)
}

func (r *notFoundResponse) VisitListWorkflowDefinitionVersionsResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitGetWorkflowDefinitionVersionResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitGetWorkflowDefinitionDraftResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitPutWorkflowDefinitionDraftResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitDeleteWorkflowDefinitionDraftResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitPutWorkflowDefinitionStateResponse(w http.ResponseWriter) error {
	return r.write(w)
}

// member is one member of an object whose raw parts must keep their bytes:
// encoding/json would compact a json.RawMessage.
type member struct {
	name string
	val  any
}

// writeObject renders members in order, a json.RawMessage verbatim and a nil
// one as null.
func writeObject(members []member) ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range members {
		if i > 0 {
			b.WriteByte(',')
		}
		name, _ := json.Marshal(m.name) // a string cannot fail to marshal
		b.Write(name)
		b.WriteByte(':')
		raw, ok := m.val.(json.RawMessage)
		if !ok || raw == nil {
			var err error
			if raw, err = json.Marshal(m.val); err != nil {
				return nil, err
			}
		}
		b.Write(raw)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

type workflowPerson struct {
	ID          uuid.UUID `json:"id"`
	DisplayName *string   `json:"display_name"`
}

type workflowTrigger struct {
	On     string  `json:"on"`
	Field  *string `json:"field,omitempty"`
	Offset *string `json:"offset,omitempty"`
}

type workflowDraftSummary struct {
	BaseVersion int       `json:"base_version"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type workflowSummary struct {
	Key            string                `json:"key"`
	Name           *string               `json:"name"`
	Entity         *string               `json:"entity"`
	Enabled        bool                  `json:"enabled"`
	CurrentVersion int                   `json:"current_version"`
	PublishedAt    *time.Time            `json:"published_at"`
	Trigger        *workflowTrigger      `json:"trigger"`
	Draft          *workflowDraftSummary `json:"draft"`
	// FailedRuns is null for a key that has only a draft.
	FailedRuns *api.WorkflowRunCountOrNull `json:"failed_runs"`
}

type workflowVersionSummary struct {
	Version     int             `json:"version"`
	Current     bool            `json:"current"`
	Name        *string         `json:"name"`
	PublishedAt time.Time       `json:"published_at"`
	PublishedBy *workflowPerson `json:"published_by"`
}

type workflowPage[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor,omitempty"`
}

// ListWorkflowDefinitions serves GET /api/v1/workflow-definitions.
func (h *handlers) ListWorkflowDefinitions(ctx context.Context, req api.ListWorkflowDefinitionsRequestObject) (api.ListWorkflowDefinitionsResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok {
		return nil, errNoPrincipal
	}
	if h.pool == nil || h.cursors == nil || h.acl == nil {
		return nil, notImplemented()
	}
	limit := defaultListLimit
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
	}
	claims, err := cursor.ClaimsFor(ctx, listWorkflowDefinitionsRoute, url.Values{})
	if err != nil {
		return nil, err
	}
	after := ""
	if req.Params.Cursor != nil {
		pos, err := h.cursors.Decode(claims, *req.Params.Cursor)
		if err != nil {
			return nil, &problemError{problem.InvalidCursor, nil, err}
		}
		after = string(pos)
	}
	var (
		rows   []workflowdefs.Summary
		failed map[string]workflowruns.Count
	)
	if err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		admin, err := readWorkflows(ctx, tx, p)
		if err != nil {
			return err
		}
		if rows, err = h.workflows.List(ctx, tx, p.TenantID, after, limit+1, admin); err != nil {
			return err
		}
		keys := make([]string, 0, limit)
		for _, r := range rows[:min(len(rows), limit)] {
			keys = append(keys, r.Key)
		}
		failed, err = h.runReader(tx, p).FailedRuns(ctx, keys)
		return err
	}, tenancy.ReadOnlySnapshot()); err != nil {
		return nil, workflowError(err)
	}
	out := workflowPage[workflowSummary]{Items: make([]workflowSummary, 0, min(len(rows), limit))}
	for _, r := range rows[:min(len(rows), limit)] {
		s := workflowSummary{Key: r.Key, Name: r.Name, Entity: r.Entity, Enabled: r.Enabled, CurrentVersion: r.CurrentVersion}
		if r.PublishedAt != nil {
			at := r.PublishedAt.UTC()
			s.PublishedAt = &at
		}
		if r.Trigger != nil {
			s.Trigger = &workflowTrigger{r.Trigger.On, r.Trigger.Field, r.Trigger.Offset}
		}
		if r.Draft != nil {
			s.Draft = &workflowDraftSummary{r.Draft.BaseVersion, r.Draft.UpdatedAt.UTC()}
		}
		if n, ok := failed[r.Key]; ok {
			s.FailedRuns = runCountOrNull(&n)
		}
		out.Items = append(out.Items, s)
	}
	if len(rows) > limit {
		next, err := h.cursors.Encode(claims, []byte(rows[limit-1].Key))
		if err != nil {
			return nil, err
		}
		out.NextCursor = &next
	}
	return newJSONResponse(http.StatusOK, out)
}

// ListWorkflowDefinitionVersions serves GET /api/v1/workflow-definitions/{key}/versions.
func (h *handlers) ListWorkflowDefinitionVersions(ctx context.Context, req api.ListWorkflowDefinitionVersionsRequestObject) (api.ListWorkflowDefinitionVersionsResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok {
		return nil, errNoPrincipal
	}
	if h.pool == nil || h.cursors == nil {
		return nil, notImplemented()
	}
	limit := defaultListLimit
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
	}
	// The key is part of the query, so a cursor of one workflow's versions
	// does not decode on another's.
	claims, err := cursor.ClaimsFor(ctx, listWorkflowDefinitionVersionsRoute, url.Values{"key": {req.Key}})
	if err != nil {
		return nil, err
	}
	before := 0
	if req.Params.Cursor != nil {
		pos, err := h.cursors.Decode(claims, *req.Params.Cursor)
		if err == nil {
			before, err = strconv.Atoi(string(pos))
		}
		if err != nil {
			return nil, &problemError{problem.InvalidCursor, nil, err}
		}
	}
	var rows []workflowdefs.VersionSummary
	err = tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		if _, err := readWorkflows(ctx, tx, p); err != nil {
			return err
		}
		rows, err = h.workflows.ListVersions(ctx, tx, p.TenantID, req.Key, before, limit+1)
		return err
	})
	if errors.Is(err, workflowdefs.ErrNotFound) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, workflowError(err)
	}
	out := workflowPage[workflowVersionSummary]{Items: make([]workflowVersionSummary, 0, min(len(rows), limit))}
	for _, r := range rows[:min(len(rows), limit)] {
		s := workflowVersionSummary{Version: r.Version, Current: r.Current, Name: r.Name, PublishedAt: r.PublishedAt.UTC()}
		if r.PublishedBy != nil {
			s.PublishedBy = &workflowPerson{r.PublishedBy.ID, r.PublishedBy.DisplayName}
		}
		out.Items = append(out.Items, s)
	}
	if len(rows) > limit {
		next, err := h.cursors.Encode(claims, []byte(strconv.Itoa(rows[limit-1].Version)))
		if err != nil {
			return nil, err
		}
		out.NextCursor = &next
	}
	return newJSONResponse(http.StatusOK, out)
}

// GetWorkflowDefinitionVersion serves GET /api/v1/workflow-definitions/{key}/versions/{n}.
func (h *handlers) GetWorkflowDefinitionVersion(ctx context.Context, req api.GetWorkflowDefinitionVersionRequestObject) (api.GetWorkflowDefinitionVersionResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok {
		return nil, errNoPrincipal
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	var (
		v     *workflowdefs.Version
		shown *workflowdefs.Shown
	)
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		_, err := readWorkflows(ctx, tx, p)
		if err != nil {
			return err
		}
		v, shown, err = h.workflows.GetVersion(ctx, tx, p.TenantID, req.Key, int(req.N))
		return err
	})
	if errors.Is(err, workflowdefs.ErrNotFound) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, workflowError(err)
	}
	b, err := writeObject([]member{
		{"key", v.Key}, {"entity", v.Entity}, {"version", v.Version}, {"current", v.Current}, {"version_id", v.ID},
		{"body", v.Body}, {"body_sha256", v.SHA256Hex()}, {"step_ids", v.StepIDs}, {"published_at", v.PublishedAt.UTC()},
		{"name", shown.Name}, {"labels", shown.Labels}, {"result_labels", shown.ResultLabels}, {"layout", shown.Layout},
	})
	if err != nil {
		return nil, err
	}
	return &jsonResponse{status: http.StatusOK, body: b}, nil
}

func draftResponse(d *workflowdefs.Draft) (*jsonResponse, error) {
	b, err := writeObject([]member{
		{"key", d.Key}, {"body", d.Body}, {"layout", d.Layout}, {"name", d.Name}, {"labels", d.Labels}, {"result_labels", d.ResultLabels},
		{"base_version", d.BaseVersion}, {"version", d.Version},
		{"updated_by", workflowPerson{d.UpdatedBy.ID, d.UpdatedBy.DisplayName}}, {"updated_at", d.UpdatedAt.UTC()},
	})
	return &jsonResponse{status: http.StatusOK, etag: d.ETag(), body: b}, err
}

// draftConflict is the 412 of the draft routes: version_conflict with the
// current ETag, who saved the current draft, and when.
func (h *handlers) draftConflict(ctx context.Context, d *workflowdefs.Draft) (*jsonResponse, error) {
	r, err := newJSONResponse(http.StatusPreconditionFailed, struct {
		problem.Body
		UpdatedBy workflowPerson `json:"updated_by"`
		UpdatedAt time.Time      `json:"updated_at"`
	}{h.reg.Body(ctx, problem.VersionConflict), workflowPerson{d.UpdatedBy.ID, d.UpdatedBy.DisplayName}, d.UpdatedAt.UTC()})
	r.etag = d.ETag()
	return r, err
}

// GetWorkflowDefinitionDraft serves GET /api/v1/workflow-definitions/{key}/draft.
func (h *handlers) GetWorkflowDefinitionDraft(ctx context.Context, req api.GetWorkflowDefinitionDraftRequestObject) (api.GetWorkflowDefinitionDraftResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok {
		return nil, errNoPrincipal
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	var d *workflowdefs.Draft
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) (err error) {
		if err = authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		d, err = h.workflows.GetDraft(ctx, tx, p.TenantID, req.Key)
		return err
	})
	if errors.Is(err, workflowdefs.ErrNotFound) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, workflowError(err)
	}
	return draftResponse(d)
}

// parseDraftTags reads an If-Match header as a list of ETags, compared as
// they are. Empty, absent and * name no draft.
func parseDraftTags(v *string) []string {
	if v == nil {
		return nil
	}
	var tags []string
	for t := range strings.SplitSeq(*v, ",") {
		if t = strings.TrimSpace(t); t != "" && t != "*" {
			tags = append(tags, t)
		}
	}
	return tags
}

// PutWorkflowDefinitionDraft serves PUT /api/v1/workflow-definitions/{key}/draft.
func (h *handlers) PutWorkflowDefinitionDraft(ctx context.Context, req api.PutWorkflowDefinitionDraftRequestObject) (api.PutWorkflowDefinitionDraftResponseObject, error) {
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
	var (
		d    *workflowdefs.Draft
		resp *jsonResponse
	)
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) (err error) {
		if err = authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		if err = checkWorkflowKey(req.Key); err != nil {
			return err
		}
		in, perr := parseWorkflowDraft(raw)
		if perr != nil {
			return perr
		}
		in.Key, in.SavedBy, in.IfMatch = req.Key, p.PrincipalID, parseDraftTags(req.Params.IfMatch)
		if len(in.IfMatch) == 0 && (req.Params.IfNoneMatch == nil || strings.TrimSpace(*req.Params.IfNoneMatch) != "*") {
			return errIfMatchRequired
		}
		if d, err = h.workflows.SaveDraft(ctx, tx, p.TenantID, in); err != nil {
			return err
		}
		if resp, err = draftResponse(d); err != nil {
			return err
		}
		// The key completes in this transaction, with the write (TICK-482).
		return idempotency.CompleteInTx(ctx, tx, resp.VisitPutWorkflowDefinitionDraftResponse)
	})
	if c, ok := errors.AsType[*workflowdefs.DraftConflictError](err); ok {
		return h.draftConflict(ctx, c.Current)
	}
	if errors.Is(err, workflowdefs.ErrNotFound) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, workflowError(err)
	}
	h.log.InfoContext(ctx, "workflow draft saved",
		slog.String("tenant_id", p.TenantID.String()), slog.String("definition_key", d.Key), slog.Int64("draft_version", d.Version))
	return resp, nil
}

// noContentResponse is a 204.
type noContentResponse struct{}

func (noContentResponse) VisitDeleteWorkflowDefinitionDraftResponse(w http.ResponseWriter) error {
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// DeleteWorkflowDefinitionDraft serves DELETE /api/v1/workflow-definitions/{key}/draft.
func (h *handlers) DeleteWorkflowDefinitionDraft(ctx context.Context, req api.DeleteWorkflowDefinitionDraftRequestObject) (api.DeleteWorkflowDefinitionDraftResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	resp := noContentResponse{}
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		if err := authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		if err := checkWorkflowKey(req.Key); err != nil {
			return err
		}
		tags := parseDraftTags(req.Params.IfMatch)
		if len(tags) == 0 {
			return errIfMatchRequired
		}
		if err := h.workflows.DeleteDraft(ctx, tx, p.TenantID, req.Key, tags); err != nil {
			return err
		}
		return idempotency.CompleteInTx(ctx, tx, resp.VisitDeleteWorkflowDefinitionDraftResponse)
	})
	if c, ok := errors.AsType[*workflowdefs.DraftConflictError](err); ok {
		return h.draftConflict(ctx, c.Current)
	}
	if errors.Is(err, workflowdefs.ErrNotFound) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, workflowError(err)
	}
	h.log.InfoContext(ctx, "workflow draft discarded",
		slog.String("tenant_id", p.TenantID.String()), slog.String("definition_key", req.Key))
	return resp, nil
}

// PutWorkflowDefinitionState serves PUT /api/v1/workflow-definitions/{key}/state.
func (h *handlers) PutWorkflowDefinitionState(ctx context.Context, req api.PutWorkflowDefinitionStateRequestObject) (api.PutWorkflowDefinitionStateResponseObject, error) {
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
	var (
		resp             *jsonResponse
		enabled, changed bool
	)
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) (err error) {
		if err = authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		if err = checkWorkflowKey(req.Key); err != nil {
			return err
		}
		var perr *problemError
		if enabled, perr = parseWorkflowState(raw); perr != nil {
			return perr
		}
		if changed, err = h.workflows.SetEnabled(ctx, tx, p.TenantID, req.Key, enabled, p.PrincipalID); err != nil {
			return err
		}
		if resp, err = newJSONResponse(http.StatusOK, api.WorkflowDefinitionState{Key: req.Key, Enabled: enabled}); err != nil {
			return err
		}
		// The key completes in this transaction, with the write (TICK-482).
		return idempotency.CompleteInTx(ctx, tx, resp.VisitPutWorkflowDefinitionStateResponse)
	})
	if errors.Is(err, workflowdefs.ErrNotFound) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, workflowError(err)
	}
	h.log.InfoContext(ctx, "workflow switched",
		slog.String("tenant_id", p.TenantID.String()), slog.String("definition_key", req.Key), slog.Bool("enabled", enabled), slog.Bool("changed", changed))
	return resp, nil
}

func workflowBodyProblem(code problem.Code, pointer, rule string) *problemError {
	return &problemError{code, []problem.FieldError{invalid(pointer, rule)}, errors.New("invalid workflow request body")}
}

// workflowBody reads the top-level object and refuses members not in known,
// without echoing them.
func workflowBody(raw json.RawMessage, known ...string) (map[string]json.RawMessage, *problemError) {
	fields, fe := decodeBody(raw)
	if fe != nil {
		return nil, &problemError{problem.ValidationFailed, []problem.FieldError{*fe}, errors.New("invalid workflow request body")}
	}
	n := 0
	for _, k := range known {
		if _, ok := fields[k]; ok {
			n++
		}
	}
	if n != len(fields) {
		return nil, &problemError{problem.UnknownField, nil, errors.New("unknown field in workflow request body")}
	}
	return fields, nil
}

func isNull(raw json.RawMessage) bool { return bytes.Equal(bytes.TrimSpace(raw), []byte("null")) }

// parseWorkflowState reads {enabled}.
func parseWorkflowState(raw json.RawMessage) (enabled bool, _ *problemError) {
	fields, perr := workflowBody(raw, "enabled")
	if perr != nil {
		return false, perr
	}
	v, ok := fields["enabled"]
	switch {
	case !ok:
		return false, workflowBodyProblem(problem.ValidationFailed, "/enabled", "required")
	case isNull(v), json.Unmarshal(v, &enabled) != nil:
		return false, workflowBodyProblem(problem.ValidationFailed, "/enabled", "type")
	}
	return enabled, nil
}

// parseWorkflowDraft reads {body, base_version, layout?, name?, labels?,
// result_labels?}. body and layout keep their bytes, and body is not checked
// as a definition. A wrong type is a 400 naming the member, a part over its
// limit a 422 draft_too_large. A null layout or name is none, as in a read
// draft. Text with a NUL character is refused: jsonb and text cannot hold it.
func parseWorkflowDraft(raw json.RawMessage) (in workflowdefs.DraftInput, _ *problemError) {
	fields, perr := workflowBody(raw, "body", "base_version", "layout", "name", "labels", "result_labels")
	if perr != nil {
		return in, perr
	}
	refuse := func(pointer, rule string) (workflowdefs.DraftInput, *problemError) {
		return in, workflowBodyProblem(problem.ValidationFailed, pointer, rule)
	}
	tooLarge := func(pointer string) (workflowdefs.DraftInput, *problemError) {
		return in, workflowBodyProblem(problem.DraftTooLarge, pointer, "max_size")
	}

	body, ok := fields["body"]
	switch {
	case !ok:
		return refuse("/body", "required")
	case !isObject(body):
		return refuse("/body", "type")
	}
	in.Body = bytes.TrimSpace(body)

	base, ok := fields["base_version"]
	if !ok {
		return refuse("/base_version", "required")
	}
	if in.BaseVersion, ok = parseWhole(base); !ok {
		return refuse("/base_version", "type")
	}

	if v, ok := fields["layout"]; ok && !isNull(v) {
		if !isObject(v) {
			return refuse("/layout", "type")
		}
		in.Layout = bytes.TrimSpace(v)
	}
	if v, ok := fields["name"]; ok && !isNull(v) {
		var name string
		switch {
		case json.Unmarshal(v, &name) != nil:
			return refuse("/name", "type")
		case name == "":
			return refuse("/name", "min_length")
		case strings.ContainsRune(name, 0):
			return refuse("/name", "pattern")
		}
		in.Name = &name
	}
	for _, l := range []struct {
		pointer string
		to      *map[string]string
	}{{"/labels", &in.Labels}, {"/result_labels", &in.ResultLabels}} {
		v, ok := fields[l.pointer[1:]]
		if !ok {
			continue
		}
		var m map[string]*string
		if json.Unmarshal(v, &m) != nil || m == nil {
			return refuse(l.pointer, "type")
		}
		*l.to = make(map[string]string, len(m))
		for k, label := range m {
			if label == nil {
				return refuse(l.pointer, "type")
			}
			if strings.ContainsRune(k, 0) || strings.ContainsRune(*label, 0) {
				return refuse(l.pointer, "pattern")
			}
			(*l.to)[k] = *label
		}
	}

	switch {
	case len(in.Body) > workflowdefs.MaxDraftBodyBytes:
		return tooLarge("/body")
	case len(in.Layout) > workflowdefs.MaxDraftLayoutBytes:
		return tooLarge("/layout")
	case in.Name != nil && utf8.RuneCountInString(*in.Name) > workflowdefs.MaxDraftNameChars:
		return tooLarge("/name")
	case workflowdefs.LabelsSize(in.Labels) > workflowdefs.MaxDraftLabelsBytes:
		return tooLarge("/labels")
	case workflowdefs.LabelsSize(in.ResultLabels) > workflowdefs.MaxDraftLabelsBytes:
		return tooLarge("/result_labels")
	}
	return in, nil
}

// parseWhole reads a JSON integer literal. One that does not fit an int64 is
// a number no version has: -1.
func parseWhole(raw json.RawMessage) (int64, bool) {
	n, err := strconv.ParseInt(string(bytes.TrimSpace(raw)), 10, 64)
	if errors.Is(err, strconv.ErrRange) {
		return -1, true
	}
	return n, err == nil
}
