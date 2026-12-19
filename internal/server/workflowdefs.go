package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workflowdefs"
)

// Workflow definition endpoints (P3-41, TICK-710). Both are tenant-admin
// only, and the admin check is the first statement of the one transaction
// that reads or writes.

// publishWorkflowPattern is the mux pattern of publishWorkflowDefinitionVersion.
const publishWorkflowPattern = "POST " + baseURL + "/api/v1/workflow-definitions/{key}/versions"

// isWorkflowTrial reports whether the publish is a trial run: it stores no
// idempotency key. It reads dry_run as the generated binder does
// (strconv.ParseBool: true, 1, t, T, TRUE, True), so no spelling the handler
// treats as a trial run can claim a key. A value that is not a boolean is for
// the binder to refuse, under the key.
func isWorkflowTrial(r *http.Request) bool {
	b, err := strconv.ParseBool(r.URL.Query().Get("dry_run"))
	return err == nil && b
}

// PublishWorkflowDefinitionVersion serves POST /api/v1/workflow-definitions/{key}/versions.
// With dry_run=true it runs every check and the count, writes nothing and
// answers 200 {date_trigger}; the middleware stores no key for it (ADR-019 D11).
func (h *handlers) PublishWorkflowDefinitionVersion(ctx context.Context, req api.PublishWorkflowDefinitionVersionRequestObject) (api.PublishWorkflowDefinitionVersionResponseObject, error) {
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
	dry := req.Params.DryRun != nil && *req.Params.DryRun
	include := req.Params.IncludeAlreadyDue != nil && *req.Params.IncludeAlreadyDue
	var v *workflowdefs.Version
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) (err error) {
		if err = authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		v, err = h.workflows.Publish(ctx, tx, p.TenantID, workflowdefs.PublishInput{
			Key: req.Key, PublishedBy: p.PrincipalID, Body: raw, DryRun: dry, IncludeAlreadyDue: include, FieldMasked: h.fieldMasked(p)})
		if err != nil || dry {
			return err // a trial run has no key to complete
		}
		// The key completes in this transaction, with the write (TICK-482).
		return idempotency.CompleteInTx(ctx, tx, (&workflowDefResponse{status: http.StatusCreated, v: v, published: true}).VisitPublishWorkflowDefinitionVersionResponse)
	})
	var inv *workflowdefs.InvalidError
	switch {
	case errors.Is(err, authz.ErrForbidden):
		return nil, &problemError{problem.Forbidden, nil, err}
	case errors.As(err, &inv):
		fields := make([]problem.FieldError, len(inv.Fields))
		for i, f := range inv.Fields {
			fields[i] = problem.FieldError{Pointer: f.Pointer, Rule: f.Rule}
		}
		return nil, &problemError{problem.WorkflowDefinitionInvalid, fields, err}
	case err != nil:
		return nil, err
	}
	if dry {
		h.log.InfoContext(ctx, "workflow definition trial run",
			slog.String("tenant_id", p.TenantID.String()), slog.String("definition_key", req.Key))
		return &workflowDefResponse{status: http.StatusOK, v: v, published: true, trial: true}, nil
	}
	h.log.InfoContext(ctx, "workflow definition version published",
		slog.String("tenant_id", p.TenantID.String()), slog.String("definition_key", v.Key), slog.Int("version", v.Version))
	return &workflowDefResponse{status: http.StatusCreated, v: v, published: true}, nil
}

// GetWorkflowDefinition serves GET /api/v1/workflow-definitions/{key}. An
// unknown key and another tenant's key give the one 404.
func (h *handlers) GetWorkflowDefinition(ctx context.Context, req api.GetWorkflowDefinitionRequestObject) (api.GetWorkflowDefinitionResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok {
		return nil, errNoPrincipal
	}
	if h.pool == nil {
		return nil, notImplemented()
	}
	var v *workflowdefs.Version
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) (err error) {
		if err = authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		v, err = h.workflows.GetCurrent(ctx, tx, p.TenantID, req.Key)
		return err
	})
	switch {
	case errors.Is(err, authz.ErrForbidden):
		return nil, &problemError{problem.Forbidden, nil, err}
	case errors.Is(err, workflowdefs.ErrNotFound):
		return h.notFound(ctx), nil
	case err != nil:
		return nil, err
	}
	return &workflowDefResponse{status: http.StatusOK, v: v}, nil
}

// workflowDefResponse writes a WorkflowDefinitionVersion with the body as the
// stored bytes: the generated types encode through encoding/json, which would
// compact a json.RawMessage.
type workflowDefResponse struct {
	status int
	v      *workflowdefs.Version
	// published: the answer of a publish, which carries date_trigger (null
	// for another trigger). A read does not.
	published bool
	// trial: the answer of a dry run, which is date_trigger alone.
	trial bool
}

// dateTriggerJSON is the date_trigger member: null for another trigger.
func dateTriggerJSON(d *workflowdefs.DateTrigger) any {
	if d == nil {
		return nil
	}
	var already any
	if d.AlreadyDue != nil {
		already = map[string]any{"count": d.AlreadyDue.Count, "capped": d.AlreadyDue.Capped}
	}
	return map[string]any{"already_due": already, "included": d.Included}
}

func (r *workflowDefResponse) write(w http.ResponseWriter) error {
	if r.trial {
		out, err := json.Marshal(map[string]any{"date_trigger": dateTriggerJSON(r.v.DateTrigger)})
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(r.status)
		_, err = w.Write(out)
		return err
	}
	ids, err := json.Marshal(r.v.StepIDs)
	if err != nil {
		return err
	}
	var b bytes.Buffer
	for _, f := range []struct {
		name string
		val  any
	}{
		{"key", r.v.Key}, {"entity", r.v.Entity}, {"version", r.v.Version}, {"current", r.v.Current},
		{"version_id", r.v.ID}, {"body", r.v.Body}, {"body_sha256", r.v.SHA256Hex()},
		{"step_ids", json.RawMessage(ids)}, {"published_at", r.v.PublishedAt.UTC()},
		{"date_trigger", dateTriggerJSON(r.v.DateTrigger)},
	} {
		if f.name == "date_trigger" && !r.published {
			continue
		}
		if b.Len() == 0 {
			b.WriteByte('{')
		} else {
			b.WriteByte(',')
		}
		name, _ := json.Marshal(f.name) // a string cannot fail to marshal
		b.Write(name)
		b.WriteByte(':')
		if raw, ok := f.val.(json.RawMessage); ok {
			b.Write(raw) // verbatim
			continue
		}
		val, err := json.Marshal(f.val)
		if err != nil {
			return err
		}
		b.Write(val)
	}
	b.WriteByte('}')
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(r.status)
	_, err = b.WriteTo(w)
	return err
}

func (r *workflowDefResponse) VisitGetWorkflowDefinitionResponse(w http.ResponseWriter) error {
	return r.write(w)
}

func (r *workflowDefResponse) VisitPublishWorkflowDefinitionVersionResponse(w http.ResponseWriter) error {
	return r.write(w)
}

func (r *notFoundResponse) VisitGetWorkflowDefinitionResponse(w http.ResponseWriter) error {
	return r.write(w)
}

var (
	_ api.GetWorkflowDefinitionResponseObject            = (*workflowDefResponse)(nil)
	_ api.PublishWorkflowDefinitionVersionResponseObject = (*workflowDefResponse)(nil)
	_ api.GetWorkflowDefinitionResponseObject            = (*notFoundResponse)(nil)
)

// fieldMasked is the publish's mask gate for the already-due count: the count
// is a count on the trigger field, so it goes through the same
// authz.CheckQueryFields as a record list's filter. A type the caller cannot
// see at all counts as masked. The publish itself is not refused.
func (h *handlers) fieldMasked(p identity.Principal) workflowdefs.FieldMasked {
	return func(ctx context.Context, tx pgx.Tx, entity, field string) (bool, error) {
		pol, err := h.policy(ctx, tx, p, entity)
		if errors.Is(err, pipeline.ErrNotFound) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		if _, ok := errors.AsType[*authz.ErrMaskedField](authz.CheckQueryFields(pol, p, []string{field})); ok {
			return true, nil
		}
		return false, nil
	}
}
