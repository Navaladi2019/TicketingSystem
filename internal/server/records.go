package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// Record endpoints (TICK-357, P3-14). Check order on every records route:
// authn, entity type (unknown is the one 404), record, read authorization
// (an unreadable record is the same 404), body, then the write authorizer
// inside the pipeline, after the schema check (P3-31), with the field-mask
// write check beside it (P3-33). Every record body is shaped by the caller's
// field masks (shapedBody).

// recordACL is what the record and audit handlers need of the record ACL:
// the read and write checks, and the policy of the shaping layer (P3-33).
type recordACL interface {
	authz.Authorizer
	authz.MaskSource
}

// policyQueuer is a recordACL that can prefetch the entity type's policy in
// a batch (authz.ACL); the checks in the rest of the transaction then read
// it from the transaction's memo.
type policyQueuer interface {
	QueuePolicy(ctx context.Context, tx pgx.Tx, b *pgx.Batch, p identity.Principal, entity string) error
}

// maskRule is the rule of the field error of a 422 field_not_writable.
const maskRule = "mask"

// immutableRule is the rule of the field error of a 422 field_immutable
// (P6-13).
const immutableRule = "immutable"

// pgForeignKeyViolation is SQLSTATE 23503.
const pgForeignKeyViolation = "23503"

// refRule is the rule of a field error for a reference that does not resolve
// in the tenant. It is the same for an unknown id and another tenant's id.
const refRule = "reference"

// groupRemovedRule is the rule of the field error of a 422
// assignment_group_removed (ADR-004-E5 D6).
const groupRemovedRule = "removed"

// fkColumn maps the records foreign keys a payload can name to the fixed
// column they guard. records_created_by_fkey is the caller, not payload.
func fkColumn(constraint string) (string, bool) {
	switch constraint {
	case "records_requester_fkey":
		return metadata.ColumnRequesterID, true
	case "records_assignee_fkey":
		return metadata.ColumnAssigneeID, true
	case "records_assignment_group_fkey":
		return metadata.ColumnAssignmentGroupID, true
	}
	return "", false
}

func etag(version int64) string { return `W/"` + strconv.FormatInt(version, 10) + `"` }

// impossibleKey reports an entity key that cannot exist; it must not reach
// the database.
func impossibleKey(key string) bool {
	return len(key) > maxKeyBytes || !utf8.ValidString(key) || strings.IndexByte(key, 0) >= 0
}

// CreateRecord serves POST /api/v1/records/{entity}.
func (h *handlers) CreateRecord(ctx context.Context, req api.CreateRecordRequestObject) (api.CreateRecordResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if h.pool == nil || h.pipe == nil || h.acl == nil {
		return nil, notImplemented()
	}
	if impossibleKey(req.Entity) {
		return h.notFound(ctx), nil
	}
	var raw json.RawMessage
	if req.Body != nil {
		raw = *req.Body
	}
	var (
		rec   *pipeline.Record
		fixed map[string]string // the mapping the row was written under
		resp  api.CreateRecord201JSONResponse
		undo  func() // takes the ticket out of an outside user's hourly limit
	)
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		// Causation stays empty on purpose: origin and depth never come from
		// the request (TICK-88 security review).
		//
		// The write (record, audit entry) rides in the COMMIT's round trip
		// with the key's completion (InsertAtCommit, TICK-692): nothing
		// below Write sends a statement of its own but the reads of
		// fixedColumnsOf and shapedBody, which never read the new record.
		cmd := pipeline.Command{Op: pipeline.OpCreate, EntityKey: req.Entity, Actor: p, Source: pipeline.SourceUser, InsertAtCommit: true}
		// One round trip for the BEGIN and the tenant (BeginInFirstBatch,
		// TICK-692), the claim of the request's idempotency key, the
		// transaction's first write (TICK-688), and every read the create
		// starts with: the pipeline's prefetch (the definition and the
		// policy, which Current below and the write and shaping checks then
		// take from the transaction's memo) (TICK-648). The claim waits at
		// most idempotency.ClaimWait on a concurrent request with the key.
		b := &pgx.Batch{}
		if err := idempotency.QueueHold(ctx, tx, b); err != nil {
			return err
		}
		if err := h.pipe.QueuePrefetch(ctx, tx, b, cmd); err != nil {
			return err
		}
		// The replay check comes first: a request whose key is taken
		// (replayed, reused, in flight) rolls back here, before validation,
		// the write check and the number (I4, ADR-005).
		if err := idempotency.ResolveClaim(ctx, tx, tx.SendBatch(ctx, b).Close()); err != nil {
			return err
		}
		// An outside user's hourly limit (ADR-017 D18) comes after the replay
		// check, so a replay is not a new ticket, and before any write.
		var err error
		if undo, err = h.takeTicket(p); err != nil {
			return err
		}
		def, curVersion, err := h.currentType(ctx, tx, p, req.Entity)
		if err != nil {
			return err
		}
		// Before the body: a guest who has a ticket gets 409 whatever they send.
		if err := useGuest(ctx, tx, p); err != nil {
			return err
		}
		// The write authorizer runs inside the pipeline, on the record as the
		// write leaves it, after the schema check (P3-31).
		data, perr := parseRecordBody(raw)
		if perr != nil {
			return perr
		}
		cmd.Data = data
		res, err := h.pipe.Write(ctx, tx, cmd)
		if err != nil {
			return err
		}
		// Get answers from the row the write stored, with no round trip.
		if rec, err = pipeline.Get(ctx, tx, p.TenantID, res.RecordID); err != nil {
			return err
		}
		// The response is built from the version the row was written under,
		// which the pipeline read itself.
		fixed, err = h.fixedColumnsOf(ctx, tx, req.Entity, rec.SchemaVersion, curVersion, def)
		if err != nil {
			return err
		}
		body, err := h.shapedBody(ctx, tx, p, rec, rec.Payload(fixed), fixed)
		if err != nil {
			return err
		}
		resp = api.CreateRecord201JSONResponse{
			Body:    body,
			Headers: api.CreateRecord201ResponseHeaders{ETag: etag(rec.Version), Location: "/api/v1/records/" + rec.EntityKey + "/" + rec.ID.String()},
		}
		// The key completes in this transaction, with the write (TICK-482),
		// in the COMMIT's round trip since the key's row is held.
		return idempotency.CompleteInTx(ctx, tx, resp.VisitCreateRecordResponse)
	}, tenancy.BeginInFirstBatch())
	// The create's transaction has ended and its connection is back in the
	// pool, so the refusal's audit entry can take one of its own (ADR-004-E9).
	if ex := (*pipeline.ErrNumberSpaceExhausted)(nil); errors.As(err, &ex) {
		err = h.auditExhausted(ctx, p.TenantID, ex, err)
	}
	if err != nil {
		if undo != nil {
			undo()
		}
		if errors.Is(err, idempotency.ErrSettled) {
			// The middleware answers from the key; this response is dropped.
			return settledCreate{}, nil
		}
		if errors.Is(err, entitytypes.ErrNotFound) || errors.Is(err, pipeline.ErrNotFound) {
			return h.notFound(ctx), nil
		}
		// A refused write carries the version the pipeline validated against
		// (*pipeline.ErrAtVersion); recordError maps under that one.
		return nil, h.outsideRefusal(ctx, p, req.Entity, h.recordError(ctx, err, nil, ""))
	}
	return resp, nil
}

// exhaustedAuditTimeout bounds the append of a refusal's audit entry when the
// request has no deadline of its own (ADR-004-E9 N1: a stalled append never
// holds an API connection past the request).
const exhaustedAuditTimeout = 5 * time.Second

// exhaustedAuditContext is the context of a refusal's append (ADR-004-E9
// N1): ctx's values without its cancellation, so a client that disconnects
// after the refusal does not drop the entry, bounded by ctx's deadline, or
// by exhaustedAuditTimeout when ctx has none.
func exhaustedAuditContext(ctx context.Context) (context.Context, context.CancelFunc) {
	actx := context.WithoutCancel(ctx)
	if deadline, ok := ctx.Deadline(); ok {
		return context.WithDeadline(actx, deadline)
	}
	return context.WithTimeout(actx, exhaustedAuditTimeout)
}

// auditExhausted appends the R2b entry of a create refused with
// number_space_exhausted (ADR-004-E9), and returns refused, joined with the
// audit error if the append failed: a refusal is never a success, and the
// create never commits.
//
// The caller has ended the create's transaction and released its
// connection, so this never holds two API-pool connections at once (no
// hold-and-wait, TICK-657). The entry goes in a transaction of its own that
// holds only it, on the API pool (h.pool), never on the allocator pool
// (spike S1), under the token's tenant: the tenant Write checked against the
// create's transaction, so RLS and audit.Append see the same one (I1). It
// runs on context.WithoutCancel(ctx) bounded by the request's deadline (N1),
// so a client that disconnects after the refusal does not drop the entry.
//
// The log line names the tenant and the type, never the scope key.
func (h *handlers) auditExhausted(ctx context.Context, tenant uuid.UUID, ex *pipeline.ErrNumberSpaceExhausted, refused error) error {
	actx := context.WithoutCancel(ctx)
	if h.numberSpaceExhausted != nil {
		h.numberSpaceExhausted.Add(actx, 1)
	}
	attrs := []any{slog.String("tenant_id", tenant.String()), slog.String("entity_key", ex.EntityKey)}
	h.log.WarnContext(actx, "record create refused: number space exhausted", attrs...)
	actx, cancel := exhaustedAuditContext(ctx)
	defer cancel()
	err := tenancy.InTenantTx(actx, h.pool, tenant, func(tx pgx.Tx) error {
		_, err := audit.Append(actx, tx, ex.Entry)
		return err
	})
	if err != nil {
		h.log.ErrorContext(actx, "audit of a refused record create failed", append(attrs, slog.Any("error", err))...)
		return errors.Join(refused, fmt.Errorf("server: audit the refused create: %w", err))
	}
	return refused
}

// settledCreate is CreateRecord's response when the request's key was
// already taken (idempotency.ErrSettled). The idempotency middleware
// replaces it with the stored response or the key's 409, so it writes
// nothing.
type settledCreate struct{}

func (settledCreate) VisitCreateRecordResponse(http.ResponseWriter) error { return nil }

// GetRecord serves GET /api/v1/records/{entity}/{id}.
func (h *handlers) GetRecord(ctx context.Context, req api.GetRecordRequestObject) (api.GetRecordResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if h.pool == nil || h.acl == nil {
		return nil, notImplemented()
	}
	id, perr := uuid.Parse(req.Id)
	if impossibleKey(req.Entity) || perr != nil {
		return h.notFound(ctx), nil
	}
	var (
		rec  *pipeline.Record
		body api.Record
	)
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		// Every read in one round trip (TICK-648): the definition and the
		// policy go to the transaction's memo, where Current, CanRead and the
		// shaping layer find them; the record and the caller's shares of it
		// come back here. The shares are read before the record is known to
		// exist, under the tenant's RLS, and used only once CanRead runs.
		b := &pgx.Batch{}
		h.store.QueueCurrent(tx, b, req.Entity)
		if pq, ok := h.acl.(policyQueuer); ok {
			if err := pq.QueuePolicy(ctx, tx, b, p, req.Entity); err != nil {
				return err
			}
		}
		pipeline.QueueGet(b, p.TenantID, id, &rec)
		var shares []uuid.UUID
		if err := authz.QueueSharesFor(ctx, tx, b, p, id, &shares); err != nil {
			return err
		}
		if err := tx.SendBatch(ctx, b).Close(); err != nil {
			return err
		}
		cur, curVersion, err := h.currentType(ctx, tx, p, req.Entity)
		if err != nil {
			return err
		}
		if rec == nil || rec.EntityKey != req.Entity {
			return pipeline.ErrNotFound
		}
		if err := h.canReadRow(ctx, tx, p, rec, pipeline.RowWith(rec, shares)); err != nil {
			return err
		}
		// The row was split under its own version's mapping; defaults come
		// from the current version for what an older version never wrote
		// (ADR-009 D11: the effective value, masked after).
		eff, fixed, err := pipeline.EffectiveUnder(ctx, tx, h.store, req.Entity, rec, curVersion, cur)
		if err != nil {
			return err
		}
		body, err = h.shapedBody(ctx, tx, p, rec, eff, fixed)
		return err
	})
	if errors.Is(err, pipeline.ErrNotFound) || errors.Is(err, entitytypes.ErrNotFound) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, err
	}
	return api.GetRecord200JSONResponse{Body: body, Headers: api.GetRecord200ResponseHeaders{ETag: etag(rec.Version)}}, nil
}

// canRead returns pipeline.ErrNotFound when p may not read rec, so the
// caller answers the byte-identical missing-record 404 (P3-31).
func (h *handlers) canRead(ctx context.Context, tx pgx.Tx, p identity.Principal, rec *pipeline.Record) error {
	row, err := pipeline.RowOf(ctx, tx, p, rec)
	if err != nil {
		return err
	}
	return h.canReadRow(ctx, tx, p, rec, row)
}

// canReadRow is canRead with the ACL's row already read.
func (h *handlers) canReadRow(ctx context.Context, tx pgx.Tx, p identity.Principal, rec *pipeline.Record, row authz.Row) error {
	err := h.acl.CanRead(ctx, tx, p, rec.EntityKey, row)
	if errors.Is(err, authz.ErrNotVisible) {
		return pipeline.ErrNotFound
	}
	return err
}

// policy is the entity type's current policy for p, for the shaping layer.
// The caller has already checked that p may read the record, so a principal
// of another tenant does not reach here; if one did, it is the missing record.
func (h *handlers) policy(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string) (*authz.Policy, error) {
	pol, err := h.acl.Policy(ctx, tx, p, entity)
	if errors.Is(err, authz.ErrNotVisible) {
		return nil, pipeline.ErrNotFound
	}
	return pol, err
}

// shapedBody is the record body for p (P3-33): the one shaping layer every
// record read goes through (GET, the 201 of a create, the 200 of a PATCH).
// data is the record's payload under fixed, the mapping its row was written
// under.
func (h *handlers) shapedBody(ctx context.Context, tx pgx.Tx, p identity.Principal, rec *pipeline.Record, data map[string]any, fixed map[string]string) (api.Record, error) {
	pol, err := h.policy(ctx, tx, p, rec.EntityKey)
	if err != nil {
		return api.Record{}, err
	}
	return shapeRecord(pol, p, rec, data, fixed), nil
}

// shapeRecord drops from data every property pol masks from p, and the
// top-level fields that repeat a masked fixed-column property: state becomes
// "" and assignment_group is left out. requester_id and assignee_id appear in
// data only.
func shapeRecord(pol *authz.Policy, p identity.Principal, rec *pipeline.Record, data map[string]any, fixed map[string]string) api.Record {
	body := recordBody(rec, authz.Shape(pol, p, data))
	if p.Kind == identity.PrincipalKindExternal {
		dropPeopleFields(&body, p, fixed, func(prop string) bool { return authz.Readable(pol, p, prop) })
	}
	for prop, col := range fixed {
		if authz.Readable(pol, p, prop) {
			continue
		}
		switch col {
		case metadata.ColumnState:
			body.State = ""
		case metadata.ColumnAssignmentGroupID:
			body.AssignmentGroup = nil
		}
	}
	return body
}

// dropPeopleFields applies E1-6's person rules to an outside user's record
// by the mapping of the version the record was written under (fixed), not
// only the current type's names, which a later version may have reused: the
// properties mapped to assignee_id and assignment_group_id are removed, the
// one mapped to requester_id stays only when readable and holding the
// caller's own id, and the record's assignment group is never shown.
func dropPeopleFields(body *api.Record, p identity.Principal, fixed map[string]string, readable func(string) bool) {
	body.AssignmentGroup = nil
	for prop, col := range fixed {
		switch col {
		case metadata.ColumnAssigneeID, metadata.ColumnAssignmentGroupID:
			delete(body.Data, prop)
		case metadata.ColumnRequesterID:
			if v, ok := body.Data[prop]; ok && (!readable(prop) || v != p.PrincipalID.String()) {
				delete(body.Data, prop)
			}
		}
	}
}

// fixedColumnsOf is the fixed-column mapping of the version a row was written
// under. It reads that version only when it is not the current one.
func (h *handlers) fixedColumnsOf(ctx context.Context, tx pgx.Tx, entity string, version, curVersion int, cur *metadata.Compiled) (map[string]string, error) {
	return fixedColumnsUnder(ctx, tx, h.store, entity, version, curVersion, cur)
}

func fixedColumnsUnder(ctx context.Context, tx pgx.Tx, defs entitytypes.DefinitionReader, entity string, version, curVersion int, cur *metadata.Compiled) (map[string]string, error) {
	if version == curVersion {
		return cur.FixedColumns(), nil
	}
	stored, err := defs.Version(ctx, tx, entity, version)
	if err != nil {
		return nil, fmt.Errorf("read stored definition: %w", err)
	}
	return stored.FixedColumns(), nil
}

func recordBody(r *pipeline.Record, data map[string]any) api.Record {
	body := api.Record{
		Id: r.ID, Number: r.Number, Version: r.Version, SchemaVersion: r.SchemaVersion, State: r.State,
		Data: data, CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(),
	}
	// D7: a record keeps its group after the group is tombstoned, and the
	// read says so.
	if r.AssignmentGroupID != nil {
		body.AssignmentGroup = &api.RecordAssignmentGroup{Id: *r.AssignmentGroupID, Removed: r.AssignmentGroupRemoved}
	}
	return body
}

// parseRecordBody reads `{data: {...}}`. Numbers stay exact.
func parseRecordBody(raw json.RawMessage) (map[string]any, *problemError) {
	env, fe := decodeBody(raw)
	if fe != nil {
		return nil, recordInvalid(*fe)
	}
	d, present := env["data"]
	if !present {
		return nil, recordInvalid(invalid("/data", "required"))
	}
	data, err := pipeline.DecodeObject(d)
	if string(bytes.TrimSpace(d)) == "null" {
		err = errors.New("data is null")
	}
	if err != nil || data == nil {
		return nil, recordInvalid(invalid("/data", "type"))
	}
	return data, nil
}

func recordInvalid(fields ...problem.FieldError) *problemError {
	return &problemError{problem.RecordInvalid, fields, errors.New("invalid record")}
}

// recordError maps a failed create or update transaction. A foreign key
// violation never shows its constraint, table or detail text: it is a field
// error naming the payload property whose fixed column the constraint guards.
// The constraint name is logged here, server side only.
//
// Pointers are built from the definition version the pipeline wrote under
// (*pipeline.ErrAtVersion), so a version published between the handler's own
// read and the pipeline's cannot move them (TICK-413). fixed and stateProp,
// from the handler's read, are used only for an error without that version.
func (h *handlers) recordError(ctx context.Context, err error, fixed map[string]string, stateProp string) error {
	if av := (*pipeline.ErrAtVersion)(nil); errors.As(err, &av) {
		fixed, stateProp = av.FixedColumns, av.StateProperty
	}
	var (
		nw *authz.ErrFieldNotWritable
		ve *pipeline.ErrValidation
		fi *pipeline.ErrFieldImmutable
		it *pipeline.ErrIllegalTransition
		uv *pipeline.ErrUniqueViolation
		ex *pipeline.ErrNumberSpaceExhausted
		nt *pipeline.ErrNumberTaken
		pe *problemError
		pg *pgconn.PgError
	)
	switch {
	case errors.As(err, &pe):
		return pe
	case errors.Is(err, pipeline.ErrRetryable):
		// A number allocation past its timeout (ADR-005 A5) or a deadlock:
		// the transaction committed nothing, so a retry is safe (TICK-657).
		return &problemError{problem.RetryLater, nil, err}
	case errors.As(err, &nw):
		// The pointers name the fields the caller sent, never a value.
		fields := make([]problem.FieldError, len(nw.Fields))
		for i, f := range nw.Fields {
			fields[i] = invalid("/data/"+escapePointer(f), maskRule)
		}
		return &problemError{problem.FieldNotWritable, fields, err}
	case errors.Is(err, authz.ErrForbidden):
		return &problemError{problem.Forbidden, nil, err}
	case errors.Is(err, pipeline.ErrAssignmentGroupRemoved):
		// One body for a tombstoned group, another tenant's group and an
		// unknown id, on create and on update (ADR-004-E5 D6, N4).
		return &problemError{problem.AssignmentGroupRemoved, columnFields(fixed, metadata.ColumnAssignmentGroupID, groupRemovedRule), err}
	case errors.As(err, &it):
		return &problemError{problem.IllegalTransition, []problem.FieldError{invalid("/data/"+escapePointer(stateProp), "transition")}, err}
	case errors.As(err, &ex):
		// The type is the request's own; the scope is server-computed
		// (ADR-005 §3.5).
		return &problemError{problem.NumberSpaceExhausted, []problem.FieldError{invalid("/entity", "scope:"+ex.ScopeKey)}, err}
	case errors.As(err, &nt):
		// A defect (ADR-005 §3.3): a 500, never retried, logged with what
		// finds the epoch and counter.
		h.log.ErrorContext(ctx, "record number already on a record", slog.String("entity_type", nt.EntityKey),
			slog.Int("epoch", nt.Epoch), slog.String("scope_key", nt.ScopeKey))
		return err
	case errors.As(err, &uv):
		return &problemError{problem.UniqueViolation, []problem.FieldError{invalid("/data/"+escapePointer(uv.Field), "unique")}, err}
	case errors.As(err, &fi):
		// One entry per field, rule immutable, never a value (P6-13).
		fields := make([]problem.FieldError, len(fi.Fields))
		for i, f := range fi.Fields {
			fields[i] = invalid("/data"+f, immutableRule)
		}
		return &problemError{problem.FieldImmutable, fields, err}
	case errors.As(err, &ve):
		fields := make([]problem.FieldError, len(ve.Fields))
		for i, f := range ve.Fields {
			fields[i] = invalid("/data"+f.Path, f.Code)
		}
		return recordInvalid(fields...)
	case errors.As(err, &pg) && pg.Code == pgForeignKeyViolation:
		h.log.WarnContext(ctx, "record write refused by a foreign key", slog.String("constraint", pg.ConstraintName))
		col, ok := fkColumn(pg.ConstraintName)
		if !ok {
			return err
		}
		fields := columnFields(fixed, col, refRule)
		if len(fields) == 0 {
			return err
		}
		pr := recordInvalid(fields...)
		pr.err = errors.New("record references an unknown principal or group")
		return pr
	}
	return err
}

// columnFields is one field error, with rule, for each payload property
// mapped to the fixed column col, sorted by property.
func columnFields(fixed map[string]string, col, rule string) []problem.FieldError {
	var props []string
	for prop, c := range fixed {
		if c == col {
			props = append(props, prop)
		}
	}
	slices.Sort(props)
	fields := make([]problem.FieldError, len(props))
	for i, prop := range props {
		fields[i] = invalid("/data/"+escapePointer(prop), rule)
	}
	return fields
}

// escapePointer escapes one JSON pointer token (RFC 6901).
func escapePointer(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "~", "~0"), "/", "~1")
}

func (r *notFoundResponse) VisitPatchRecordResponse(w http.ResponseWriter) error { return r.write(w) }
func (r *notFoundResponse) VisitGetRecordHistoryResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitCreateRecordResponse(w http.ResponseWriter) error { return r.write(w) }
func (r *notFoundResponse) VisitAddRecordCommentResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitListRecordCommentsResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitAddRecordLinkResponse(w http.ResponseWriter) error { return r.write(w) }
func (r *notFoundResponse) VisitListRecordLinksResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitGetRecordResponse(w http.ResponseWriter) error { return r.write(w) }

var (
	_ api.CreateRecordResponseObject       = (*notFoundResponse)(nil)
	_ api.GetRecordResponseObject          = (*notFoundResponse)(nil)
	_ api.PatchRecordResponseObject        = (*notFoundResponse)(nil)
	_ api.GetRecordHistoryResponseObject   = (*notFoundResponse)(nil)
	_ api.AddRecordCommentResponseObject   = (*notFoundResponse)(nil)
	_ api.ListRecordCommentsResponseObject = (*notFoundResponse)(nil)
	_ api.AddRecordLinkResponseObject      = (*notFoundResponse)(nil)
	_ api.ListRecordLinksResponseObject    = (*notFoundResponse)(nil)
)
