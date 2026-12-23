package server

import (
	"context"
	"errors"
	"net/url"
	"time"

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

// defaultLinkPageSize is how many raw links one readableLinks round reads and
// checks.
const defaultLinkPageSize = 200

// linkView is a link and the record at its far end.
type linkView struct {
	link  pipeline.Link
	other *pipeline.Record
}

// recordForRead is the start of every comment and link route in tx: the entity
// type exists, the record is of it, and the caller may read it. Every failure
// is pipeline.ErrNotFound (entitytypes.ErrNotFound for the type).
func (h *handlers) recordForRead(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string, id uuid.UUID) (*pipeline.Record, authz.Row, error) {
	if _, _, err := h.currentType(ctx, tx, p, entity); err != nil {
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

// commentBody is a comment as the caller sees it: its author's id and label
// follow labels (ADR-017-E1 E1-7).
func commentBody(c pipeline.Comment, labels *personLabels) api.Comment {
	author := c.AuthorID
	id, label := labels.show(&author)
	return api.Comment{
		Id: c.ID, RecordId: c.RecordID, Visibility: c.Visibility, Body: c.Body,
		AuthorId: id, AuthorLabel: label, CreatedAt: c.CreatedAt.UTC(),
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
		if _, _, err := h.currentType(ctx, tx, p, req.Entity); err != nil {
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
		// The caller wrote it, so no label and no lookup (E1-7).
		resp = api.AddRecordComment201JSONResponse(commentBody(c, &personLabels{caller: p}))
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
		var (
			at  time.Time
			cid uuid.UUID
		)
		if err == nil {
			at, cid, err = decodeHistoryPos(pos)
		}
		if err != nil {
			return nil, &problemError{problem.InvalidCursor, nil, err}
		}
		after = &pipeline.CommentPos{At: at, ID: cid}
	}
	var (
		comments []pipeline.Comment
		labels   *personLabels
	)
	err = tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		rec, row, err := h.recordForRead(ctx, tx, p, req.Entity, id)
		if err != nil {
			return err
		}
		internal, err := h.pipe.CanInternal(ctx, tx, p, rec, row)
		if err != nil {
			return err
		}
		if comments, err = pipeline.ListComments(ctx, tx, p.TenantID, id, internal, after, limit+1); err != nil {
			return err
		}
		authors := make([]uuid.UUID, 0, len(comments))
		for _, c := range comments {
			authors = append(authors, c.AuthorID)
		}
		labels, err = personLabelsFor(ctx, tx, p, authors)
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
		out.Items = append(out.Items, commentBody(c, labels))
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

func linkBody(l pipeline.Link, other *pipeline.Record) api.RecordLink {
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
		resp = api.AddRecordLink201JSONResponse(linkBody(l, other))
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
// (D-3-23), at most limit of them. A link to a record p cannot read is dropped
// without a trace, and only the links p may read count toward limit: truncated
// is set when a further readable link exists, never because unreadable ones
// were skipped (TICK-1243). The other ends of a page are read in one round
// trip.
func (h *handlers) readableLinks(ctx context.Context, tx pgx.Tx, p identity.Principal, rec *pipeline.Record, limit int) (out []linkView, truncated bool, err error) {
	var after *pipeline.LinkPos
	pageSize := h.linkPageSize
	if pageSize <= 0 {
		pageSize = defaultLinkPageSize
	}
	for {
		links, err := pipeline.ListLinks(ctx, tx, p.TenantID, rec.ID, after, pageSize)
		if err != nil {
			return nil, false, err
		}
		views, err := h.readablePage(ctx, tx, p, rec, links)
		if err != nil {
			return nil, false, err
		}
		for _, v := range views {
			if len(out) == limit {
				return out, true, nil
			}
			out = append(out, v)
		}
		if len(links) < pageSize {
			return out, false, nil
		}
		last := links[len(links)-1]
		after = &pipeline.LinkPos{At: last.CreatedAt, ID: last.ID}
	}
}

// readablePage keeps the links of one page whose other end p may read, with
// every other end and its shares read in one batch.
func (h *handlers) readablePage(ctx context.Context, tx pgx.Tx, p identity.Principal, rec *pipeline.Record, links []pipeline.Link) ([]linkView, error) {
	if len(links) == 0 {
		return nil, nil
	}
	others := make([]*pipeline.Record, len(links))
	shares := make([][]uuid.UUID, len(links))
	b := &pgx.Batch{}
	for i, l := range links {
		otherID := l.TargetID
		if otherID == rec.ID {
			otherID = l.SourceID
		}
		pipeline.QueueGet(b, p.TenantID, otherID, &others[i])
		if err := authz.QueueSharesFor(ctx, tx, b, p, otherID, &shares[i]); err != nil {
			return nil, err
		}
	}
	if err := tx.SendBatch(ctx, b).Close(); err != nil {
		return nil, err
	}
	var out []linkView
	for i, l := range links {
		if others[i] == nil {
			continue // a link whose end is gone is not readable either
		}
		if err := h.canReadRow(ctx, tx, p, others[i], pipeline.RowWith(others[i], shares[i])); err != nil {
			if errors.Is(err, pipeline.ErrNotFound) {
				continue
			}
			return nil, err
		}
		out = append(out, linkView{l, others[i]})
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
	var (
		views     []linkView
		truncated bool
	)
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		rec, _, err := h.recordForRead(ctx, tx, p, req.Entity, id)
		if err != nil {
			return err
		}
		views, truncated, err = h.readableLinks(ctx, tx, p, rec, h.maxLinks())
		return err
	})
	if isNotFound(err) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, err
	}
	out := api.RecordLinkList{Items: make([]api.RecordLink, 0, len(views)), Truncated: truncated}
	for _, v := range views {
		out.Items = append(out.Items, linkBody(v.link, v.other))
	}
	return api.ListRecordLinks200JSONResponse(out), nil
}

// maxLinks is the most links a links read returns.
func (h *handlers) maxLinks() int {
	if h.linkCap > 0 {
		return h.linkCap
	}
	return pipeline.MaxLinks
}

// historyRelated names the comment and link entries the caller may see in the
// record's history: the comments it may read (a work note only with the
// internal op) and the links whose other end it may read. The audit reader's
// role cannot read those tables, so this runs in the caller's own transaction.
// It names up to one more of each than the reader's entry cap: every one of
// them is an audit entry, so a history with more is refused by the reader
// (history_too_long) and none is dropped without a word (TICK-1243).
func (h *handlers) historyRelated(ctx context.Context, tx pgx.Tx, p identity.Principal, rec *pipeline.Record, row authz.Row) ([]uuid.UUID, error) {
	internal, err := h.pipe.CanInternal(ctx, tx, p, rec, row)
	if err != nil {
		return nil, err
	}
	limit := h.audit.EntryCap() + 1
	ids, err := pipeline.CommentIDs(ctx, tx, p.TenantID, rec.ID, internal, limit)
	if err != nil {
		return nil, err
	}
	views, _, err := h.readableLinks(ctx, tx, p, rec, limit)
	if err != nil {
		return nil, err
	}
	for _, v := range views {
		ids = append(ids, v.link.ID)
	}
	return ids, nil
}
