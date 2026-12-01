package server

import (
	"context"
	"errors"
	"net/url"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/cursor"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// Comment and link endpoints (S12, TICK-905, D-3-22 to D-3-25). Check order
// as on every records route: authn, entity type, record, read authorization
// (all one 404), then the op and the body. A work note a caller may not see is
// never listed, counted or hinted at.

const listRecordCommentsRoute = "listRecordComments"

// maxHistoryRelated bounds the comment and link ids a history read names; a
// history over the audit cap is refused whatever it holds.
const maxHistoryRelated = 600

// linkView is a link and the record at its far end.
type linkView struct {
	link  pipeline.Link
	other *pipeline.Record
}

// recordForRead is the start of every comment and link route in tx: the entity
// type exists, the record is of it, and the caller may read it. Every failure
// is pipeline.ErrNotFound (entitytypes.ErrNotFound for the type).
func (h *handlers) recordForRead(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string, id uuid.UUID) (*pipeline.Record, authz.Row, error) {
	if _, _, err := h.store.Current(ctx, tx, entity); err != nil {
		return nil, authz.Row{}, err
	}
	rec, err := pipeline.Get(ctx, tx, p.TenantID, id)
	if err != nil {
		return nil, authz.Row{}, err
	}
	if rec.EntityKey != entity {
		return nil, authz.Row{}, pipeline.ErrNotFound
	}
	row, err := pipeline.RowOf(ctx, tx, p, rec)
	if err != nil {
		return nil, authz.Row{}, err
	}
	if err := h.canReadRow(ctx, tx, p, rec, row); err != nil {
		return nil, authz.Row{}, err
	}
	return rec, row, nil
}

func isNotFound(err error) bool {
	return errors.Is(err, pipeline.ErrNotFound) || errors.Is(err, entitytypes.ErrNotFound) || errors.Is(err, authz.ErrNotVisible)
}

// commentError maps a failed comment or link transaction.
func (h *handlers) commentError(err error) error {
	var (
		ve *pipeline.ErrValidation
		le *pipeline.ErrLinkExists
	)
	switch {
	case errors.Is(err, pipeline.ErrRetryable):
		return &problemError{problem.RetryLater, nil, err}
	case errors.Is(err, authz.ErrForbidden):
		return &problemError{problem.Forbidden, nil, err}
	case errors.Is(err, pipeline.ErrLinkTargetNotFound):
		return &problemError{problem.LinkTargetNotFound, nil, err}
	case errors.As(err, &le):
		return &problemError{problem.LinkExists, nil, err}
	case errors.As(err, &ve):
		fields := make([]problem.FieldError, len(ve.Fields))
		for i, f := range ve.Fields {
			fields[i] = invalid(f.Path, f.Code)
		}
		return recordInvalid(fields...)
	}
	return err
}

func commentBody(c pipeline.Comment) api.Comment {
	return api.Comment{
		Id: c.ID, RecordId: c.RecordID, Visibility: c.Visibility, Body: c.Body,
		AuthorId: c.AuthorID, CreatedAt: c.CreatedAt.UTC(),
	}
}

// AddRecordComment serves POST /api/v1/records/{entity}/{id}/comments.
func (h *handlers) AddRecordComment(ctx context.Context, req api.AddRecordCommentRequestObject) (api.AddRecordCommentResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if h.pool == nil || h.pipe == nil || h.acl == nil {
		return nil, notImplemented()
	}
	id, perr := uuid.Parse(req.Id)
	if impossibleKey(req.Entity) || perr != nil || req.Body == nil {
		return h.notFound(ctx), nil
	}
	var resp api.AddRecordComment201JSONResponse
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		if _, _, err := h.store.Current(ctx, tx, req.Entity); err != nil {
			return err
		}
		c, err := h.pipe.AddComment(ctx, tx, pipeline.CommentCommand{
			EntityKey: req.Entity, RecordID: id, Visibility: pipeline.Visibility(req.Body.Visibility), Body: req.Body.Body,
			Actor: p, Source: pipeline.SourceUser,
		})
		if err != nil {
			return err
		}
		// The key completes in this transaction, with the write (TICK-482).
		resp = api.AddRecordComment201JSONResponse(commentBody(c))
		return idempotency.CompleteInTx(ctx, tx, resp.VisitAddRecordCommentResponse)
	})
	if isNotFound(err) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, h.commentError(err)
	}
	return resp, nil
}

// ListRecordComments serves GET /api/v1/records/{entity}/{id}/comments.
func (h *handlers) ListRecordComments(ctx context.Context, req api.ListRecordCommentsRequestObject) (api.ListRecordCommentsResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if h.pool == nil || h.pipe == nil || h.acl == nil || h.cursors == nil {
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
	claims, err := cursor.ClaimsFor(ctx, listRecordCommentsRoute, url.Values{"entity": {req.Entity}, "id": {id.String()}})
	if err != nil {
		return nil, err
	}
	var after *pipeline.CommentPos
	if req.Params.Cursor != nil {
		pos, err := h.cursors.Decode(claims, *req.Params.Cursor)
		if err != nil {
			return nil, &problemError{problem.InvalidCursor, nil, err}
		}
		at, cid, err := decodeHistoryPos(pos)
		if err != nil {
			return nil, &problemError{problem.InvalidCursor, nil, err}
		}
		after = &pipeline.CommentPos{At: at, ID: cid}
	}
	var comments []pipeline.Comment
	err = tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		rec, row, err := h.recordForRead(ctx, tx, p, req.Entity, id)
		if err != nil {
			return err
		}
		internal, err := h.pipe.CanInternal(ctx, tx, p, rec, row)
		if err != nil {
			return err
		}
		comments, err = pipeline.ListComments(ctx, tx, p.TenantID, id, internal, after, limit+1)
		return err
	})
	if isNotFound(err) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, err
	}
	out := api.CommentList{Items: make([]api.Comment, 0, min(len(comments), limit))}
	for _, c := range comments[:min(len(comments), limit)] {
		out.Items = append(out.Items, commentBody(c))
	}
	if len(comments) > limit {
		last := comments[limit-1]
		next, err := h.cursors.Encode(claims, encodeHistoryPos(last.CreatedAt, last.ID))
		if err != nil {
			return nil, err
		}
		out.NextCursor = &next
	}
	return api.ListRecordComments200JSONResponse(out), nil
}

func linkBody(l pipeline.Link, self uuid.UUID, other *pipeline.Record) api.RecordLink {
	return api.RecordLink{
		Id: l.ID, LinkType: api.RecordLinkLinkType(l.LinkType), CreatedBy: l.CreatedBy, CreatedAt: l.CreatedAt.UTC(),
		Other: api.RecordLinkOther{Entity: other.EntityKey, Id: other.ID, Number: other.Number},
	}
}

// AddRecordLink serves POST /api/v1/records/{entity}/{id}/links.
func (h *handlers) AddRecordLink(ctx context.Context, req api.AddRecordLinkRequestObject) (api.AddRecordLinkResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if h.pool == nil || h.pipe == nil || h.acl == nil {
		return nil, notImplemented()
	}
	id, perr := uuid.Parse(req.Id)
	if impossibleKey(req.Entity) || perr != nil || req.Body == nil {
		return h.notFound(ctx), nil
	}
	// A target id that is not a UUID cannot exist: the same 422 as a missing one.
	target, terr := uuid.Parse(req.Body.TargetId)
	var resp api.AddRecordLink201JSONResponse
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		if _, _, err := h.store.Current(ctx, tx, req.Entity); err != nil {
			return err
		}
		if terr != nil || impossibleKey(req.Body.TargetEntity) {
			target = uuid.Nil
		}
		l, err := h.pipe.AddLink(ctx, tx, pipeline.LinkCommand{
			EntityKey: req.Entity, SourceID: id, TargetID: target, TargetEntityKey: req.Body.TargetEntity,
			LinkType: req.Body.LinkType, Actor: p, Source: pipeline.SourceUser,
		})
		if err != nil {
			return err
		}
		other, err := pipeline.Get(ctx, tx, p.TenantID, l.TargetID)
		if err != nil {
			return err
		}
		resp = api.AddRecordLink201JSONResponse(linkBody(l, id, other))
		return idempotency.CompleteInTx(ctx, tx, resp.VisitAddRecordLinkResponse)
	})
	if isNotFound(err) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, h.commentError(err)
	}
	return resp, nil
}

// readableLinks is the record's links whose other end p may read, oldest first
// (D-3-23). A link to a record p cannot read is dropped without a trace.
func (h *handlers) readableLinks(ctx context.Context, tx pgx.Tx, p identity.Principal, rec *pipeline.Record) ([]linkView, error) {
	links, err := pipeline.ListLinks(ctx, tx, p.TenantID, rec.ID)
	if err != nil {
		return nil, err
	}
	var out []linkView
	for _, l := range links {
		otherID := l.TargetID
		if otherID == rec.ID {
			otherID = l.SourceID
		}
		other, err := pipeline.Get(ctx, tx, p.TenantID, otherID)
		if errors.Is(err, pipeline.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if err := h.canRead(ctx, tx, p, other); err != nil {
			if errors.Is(err, pipeline.ErrNotFound) {
				continue
			}
			return nil, err
		}
		out = append(out, linkView{l, other})
	}
	return out, nil
}

// ListRecordLinks serves GET /api/v1/records/{entity}/{id}/links.
func (h *handlers) ListRecordLinks(ctx context.Context, req api.ListRecordLinksRequestObject) (api.ListRecordLinksResponseObject, error) {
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
	var views []linkView
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		rec, _, err := h.recordForRead(ctx, tx, p, req.Entity, id)
		if err != nil {
			return err
		}
		views, err = h.readableLinks(ctx, tx, p, rec)
		return err
	})
	if isNotFound(err) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, err
	}
	out := api.RecordLinkList{Items: make([]api.RecordLink, 0, len(views))}
	for _, v := range views {
		out.Items = append(out.Items, linkBody(v.link, id, v.other))
	}
	return api.ListRecordLinks200JSONResponse(out), nil
}

// historyRelated names the comment and link entries the caller may see in the
// record's history: the comments it may read (a work note only with the
// internal op) and the links whose other end it may read. The audit reader's
// role cannot read those tables, so this runs in the caller's own transaction.
func (h *handlers) historyRelated(ctx context.Context, tx pgx.Tx, p identity.Principal, rec *pipeline.Record, row authz.Row) ([]uuid.UUID, error) {
	internal, err := h.pipe.CanInternal(ctx, tx, p, rec, row)
	if err != nil {
		return nil, err
	}
	ids, err := pipeline.CommentIDs(ctx, tx, p.TenantID, rec.ID, internal, maxHistoryRelated)
	if err != nil {
		return nil, err
	}
	views, err := h.readableLinks(ctx, tx, p, rec)
	if err != nil {
		return nil, err
	}
	for _, v := range views {
		ids = append(ids, v.link.ID)
	}
	return ids, nil
}
