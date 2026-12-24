package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The transitions routes (ADR-007-A2, TICK-1405). Check order as on PATCH:
// authn, entity type, record and read authorization (the one 404), If-Match
// missing (428), stale (412), the body, then the decision. GET and POST call
// pipeline.DecideTransition, so the list and the write cannot disagree.

// transitionFields are the members a POST body may carry.
func transitionField(name string) bool { return name == "to" || name == "comment" }

// parseTransitionBody reads {to, comment?}. A member outside those two is 400
// unknown_field, whatever it holds, and is not echoed: nothing is written.
func parseTransitionBody(raw json.RawMessage) (to string, comment *string, perr *problemError) {
	fields, fe := decodeBody(raw)
	if fe != nil {
		return "", nil, recordInvalid(*fe)
	}
	for name := range fields {
		if !transitionField(name) {
			return "", nil, &problemError{problem.UnknownField, nil, errors.New("unknown field in transition body")}
		}
	}
	rawTo, ok := fields["to"]
	switch {
	case !ok:
		return "", nil, recordInvalid(invalid("/to", "required"))
	case json.Unmarshal(rawTo, &to) != nil || to == "":
		return "", nil, recordInvalid(invalid("/to", "type"))
	}
	if rc, ok := fields["comment"]; ok {
		var c string
		if json.Unmarshal(rc, &c) != nil || strings.TrimSpace(string(rc)) == "null" {
			return "", nil, recordInvalid(invalid("/comment", "type"))
		}
		comment = &c
	}
	return to, comment, nil
}

// ListRecordTransitions serves GET /api/v1/records/{entity}/{id}/transitions.
func (h *handlers) ListRecordTransitions(ctx context.Context, req api.ListRecordTransitionsRequestObject) (api.ListRecordTransitionsResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if h.pool == nil || h.pipe == nil || h.acl == nil {
		return nil, notImplemented()
	}
	id, perr := uuid.Parse(req.Id)
	if impossibleKey(req.Entity) || perr != nil {
		return h.notFound(ctx), nil
	}
	locales := acceptedLocales(req.Params.AcceptLanguage)
	out := api.ListRecordTransitions200JSONResponse{}
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		cur, _, err := h.currentType(ctx, tx, p, req.Entity)
		if err != nil {
			return err
		}
		rec, row, err := h.recordForRead(ctx, tx, p, req.Entity, id)
		if err != nil {
			return err
		}
		for _, t := range cur.TransitionsFrom(rec.State) {
			ok, err := pipeline.DecideTransition(ctx, tx, h.acl, p, req.Entity, cur, row, t.To)
			if err != nil {
				return err
			}
			if ok {
				out = append(out, api.RecordTransition{To: t.To, Label: pickLabel(t, locales)})
			}
		}
		return nil
	})
	if isNotFound(err) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

// acceptedLocales reads an Accept-Language value into locales, best first:
// by q, then by position. A malformed member is skipped, and so is q=0.
func acceptedLocales(v *string) []string {
	if v == nil || len(*v) > 1024 {
		return nil
	}
	type cand struct {
		tag string
		q   float64
	}
	var cs []cand
	for m := range strings.SplitSeq(*v, ",") {
		tag, params, _ := strings.Cut(strings.TrimSpace(m), ";")
		q := 1.0
		if k, val, ok := strings.Cut(strings.TrimSpace(params), "="); ok && strings.EqualFold(strings.TrimSpace(k), "q") {
			f, err := strconv.ParseFloat(strings.TrimSpace(val), 64)
			if err != nil {
				continue
			}
			q = f
		}
		if tag == "" || tag == "*" || q <= 0 {
			continue
		}
		cs = append(cs, cand{tag, q})
	}
	slices.SortStableFunc(cs, func(a, b cand) int {
		switch {
		case a.q > b.q:
			return -1
		case a.q < b.q:
			return 1
		}
		return 0
	})
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.tag
	}
	return out
}

// pickLabel resolves a transition's label (ADR-007-A2): for each requested
// locale, the exact one and then its language only; then en; then the target
// state's name. The text is returned as it is stored.
func pickLabel(t metadata.Transition, locales []string) string {
	find := func(loc string) (string, bool) {
		for k, v := range t.Label {
			if strings.EqualFold(k, loc) {
				return v, true
			}
		}
		return "", false
	}
	for _, loc := range locales {
		if v, ok := find(loc); ok {
			return v
		}
		if lang, _, ok := strings.Cut(loc, "-"); ok {
			if v, ok := find(lang); ok {
				return v
			}
		}
	}
	if v, ok := find("en"); ok {
		return v
	}
	return t.To
}

// TransitionRecord serves POST /api/v1/records/{entity}/{id}/transitions.
func (h *handlers) TransitionRecord(ctx context.Context, req api.TransitionRecordRequestObject) (api.TransitionRecordResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if h.pool == nil || h.pipe == nil || h.acl == nil {
		return nil, notImplemented()
	}
	id, perr := uuid.Parse(req.Id)
	if impossibleKey(req.Entity) || perr != nil {
		return h.notFound(ctx), nil
	}
	var raw json.RawMessage
	if req.Body != nil {
		raw = *req.Body
	}
	var (
		tried     map[string]string
		stateProp string
		resp      api.TransitionRecord200JSONResponse
	)
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		cur, _, err := h.currentType(ctx, tx, p, req.Entity)
		if err != nil {
			return err
		}
		tried = cur.FixedColumns()
		stateProp = cur.StateProperty()
		before, err := pipeline.Get(ctx, tx, p.TenantID, id)
		if err != nil {
			return err
		}
		if before.EntityKey != req.Entity {
			return pipeline.ErrNotFound
		}
		if err := h.canRead(ctx, tx, p, before); err != nil {
			return err
		}
		versions, ok := ifMatchVersions(req.Params.IfMatch)
		if !ok {
			return errIfMatchRequired
		}
		if !slices.Contains(versions, before.Version) {
			return &staleError{before.Version}
		}
		to, comment, perr := parseTransitionBody(raw)
		if perr != nil {
			return perr
		}
		// The comment first: after the move the caller may no longer read the
		// record, and the comment write checks read. Both are in this
		// transaction, so a failure of either leaves neither.
		if comment != nil {
			row, err := pipeline.RowOf(ctx, tx, p, before)
			if err != nil {
				return err
			}
			if ok, err := pipeline.DecideTransition(ctx, tx, h.acl, p, req.Entity, cur, row, to); err != nil {
				return err
			} else if !ok {
				return authz.ErrForbidden
			}
			if _, err := h.pipe.AddComment(ctx, tx, pipeline.CommentCommand{
				EntityKey: req.Entity, RecordID: id, Visibility: pipeline.VisibilityPublic, Body: *comment,
				Actor: p, Source: pipeline.SourceUser,
			}); err != nil {
				return err
			}
		}
		res, err := h.pipe.Write(ctx, tx, pipeline.Command{
			Op: pipeline.OpUpdate, EntityKey: req.Entity, RecordID: id, ExpectedVersion: before.Version,
			Data: map[string]any{stateProp: to}, Actor: p, Source: pipeline.SourceUser, Transition: true,
		})
		if err != nil {
			return err
		}
		resp = api.TransitionRecord200JSONResponse{
			Body:    api.RecordTransitioned{RecordId: id, State: to, Version: res.Version},
			Headers: api.TransitionRecord200ResponseHeaders{ETag: etag(res.Version)},
		}
		return idempotency.CompleteInTx(ctx, tx, resp.VisitTransitionRecordResponse)
	})
	if err != nil {
		var st *staleError
		switch {
		case isNotFound(err):
			return h.notFound(ctx), nil
		case errors.Is(err, errIfMatchRequired):
			return nil, &problemError{problem.IfMatchRequired, nil, err}
		case errors.As(err, &st):
			return h.versionConflict(ctx, st.current), nil
		case errors.Is(err, pipeline.ErrVersionConflict):
			current, rerr := h.currentVersion(ctx, p.TenantID, id)
			if errors.Is(rerr, pipeline.ErrNotFound) {
				return h.notFound(ctx), nil
			}
			if rerr != nil {
				return nil, rerr
			}
			return h.versionConflict(ctx, current), nil
		}
		return nil, h.outsideRefusal(ctx, p, req.Entity, h.transitionError(ctx, err, tried, stateProp))
	}
	return resp, nil
}

// transitionError maps a failed transition: the comment's refusals first, then
// the update's.
func (h *handlers) transitionError(ctx context.Context, err error, fixed map[string]string, stateProp string) error {
	var (
		ve *pipeline.ErrValidation
		av *pipeline.ErrAtVersion
	)
	if errors.As(err, &ve) && !errors.As(err, &av) {
		// The comment's own refusal: the route's member is "comment", not
		// the comment endpoint's "body".
		fields := make([]problem.FieldError, len(ve.Fields))
		for i, f := range ve.Fields {
			path := f.Path
			if path == "/body" {
				path = "/comment"
			}
			fields[i] = invalid(path, f.Code)
		}
		return recordInvalid(fields...)
	}
	return h.recordError(ctx, err, fixed, stateProp)
}

func (r *versionConflictResponse) VisitTransitionRecordResponse(w http.ResponseWriter) error {
	return r.VisitPatchRecordResponse(w)
}

func (r *notFoundResponse) VisitListRecordTransitionsResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitTransitionRecordResponse(w http.ResponseWriter) error {
	return r.write(w)
}

var (
	_ api.ListRecordTransitionsResponseObject = (*notFoundResponse)(nil)
	_ api.TransitionRecordResponseObject      = (*notFoundResponse)(nil)
	_ api.TransitionRecordResponseObject      = (*versionConflictResponse)(nil)
)
