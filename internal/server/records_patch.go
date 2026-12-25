package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/read"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/cursor"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// PATCH and history of a record (TICK-358, P3-15). Check order of PATCH:
// authn, entity type, record and read authorization (the one 404: an
// unreadable record never yields 428 or 412, P3-31), If-Match missing (428),
// stale (412), body (422), then the write authorizer inside the pipeline.

const getRecordHistoryRoute = "getRecordHistory"

// staleError is a failed If-Match: the record is at version current.
type staleError struct{ current int64 }

func (e *staleError) Error() string {
	return "record is at version " + strconv.FormatInt(e.current, 10)
}

var errIfMatchRequired = errors.New("if-match missing")

// ifMatchVersions reads an If-Match value: ok is false when it is missing or
// `*`, which counts as missing. Weak and strong forms are the same, and a
// list matches any of its members. A member that is not one of our ETags is
// version 0, which no record has.
func ifMatchVersions(v *string) (versions []int64, ok bool) {
	if v == nil || strings.TrimSpace(*v) == "" || strings.TrimSpace(*v) == "*" {
		return nil, false
	}
	for m := range strings.SplitSeq(*v, ",") {
		m = strings.TrimSpace(m)
		m = strings.TrimPrefix(m, "W/")
		m = strings.Trim(m, `"`)
		n, err := strconv.ParseInt(m, 10, 64)
		if err != nil || n < 1 {
			n = 0
		}
		versions = append(versions, n)
	}
	return versions, true
}

// patchBody is the 200 body's data. The row was written under the version the
// pipeline read, which a publish since the handler's own read may have moved
// (TICK-413, TICK-481): map it under that one, as create and GET do. Defaults
// stay the current ones.
func patchBody(ctx context.Context, tx pgx.Tx, defs entitytypes.DefinitionReader, entity string, rec *pipeline.Record, curVersion int, cur *metadata.Compiled) (map[string]any, map[string]string, error) {
	return pipeline.EffectiveUnder(ctx, tx, defs, entity, rec, curVersion, cur)
}

// PatchRecord serves PATCH /api/v1/records/{entity}/{id}.
func (h *handlers) PatchRecord(ctx context.Context, req api.PatchRecordRequestObject) (api.PatchRecordResponseObject, error) {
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
		rec       *pipeline.Record
		tried     map[string]string // the handler's read; recordError prefers the pipeline's version
		stateProp string
		resp      api.PatchRecord200JSONResponse
	)
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		cur, curVersion, err := h.store.Current(ctx, tx, req.Entity)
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
		// Only now may the caller learn that the record needs If-Match.
		versions, ok := ifMatchVersions(req.Params.IfMatch)
		if !ok {
			return errIfMatchRequired
		}
		if !slices.Contains(versions, before.Version) {
			return &staleError{before.Version}
		}
		patch, perr := parsePatchBody(raw, stateProp)
		if perr != nil {
			return perr
		}
		if _, err = h.pipe.Write(ctx, tx, pipeline.Command{
			// Causation stays empty on purpose: origin and depth never come from
			// the request (TICK-88 security review).
			Op: pipeline.OpUpdate, EntityKey: req.Entity, RecordID: id, ExpectedVersion: before.Version,
			Data: patch, Actor: p, Source: pipeline.SourceUser,
		}); err != nil {
			return err
		}
		if rec, err = pipeline.Get(ctx, tx, p.TenantID, id); err != nil {
			return err
		}
		data, fixed, err := patchBody(ctx, tx, h.store, req.Entity, rec, curVersion, cur)
		if err != nil {
			return err
		}
		body, err := h.shapedBody(ctx, tx, p, rec, data, fixed)
		if err != nil {
			return err
		}
		resp = api.PatchRecord200JSONResponse{
			Body:    body,
			Headers: api.PatchRecord200ResponseHeaders{ETag: etag(rec.Version)},
		}
		// The key completes in this transaction, with the write (TICK-482).
		return idempotency.CompleteInTx(ctx, tx, resp.VisitPatchRecordResponse)
	})
	if err != nil {
		var st *staleError
		switch {
		case errors.Is(err, entitytypes.ErrNotFound) || errors.Is(err, pipeline.ErrNotFound):
			return h.notFound(ctx), nil
		case errors.Is(err, errIfMatchRequired):
			return nil, &problemError{problem.IfMatchRequired, nil, err}
		case errors.As(err, &st):
			return h.versionConflict(ctx, st.current), nil
		case errors.Is(err, pipeline.ErrVersionConflict):
			// A writer committed between our read and our write.
			current, rerr := h.currentVersion(ctx, p.TenantID, id)
			if errors.Is(rerr, pipeline.ErrNotFound) {
				return h.notFound(ctx), nil
			}
			if rerr != nil {
				return nil, rerr
			}
			return h.versionConflict(ctx, current), nil
		}
		return nil, h.outsideRefusal(ctx, p, req.Entity, h.recordError(ctx, err, tried, stateProp))
	}
	return resp, nil
}

// currentVersion reads a record's version in a transaction of its own.
func (h *handlers) currentVersion(ctx context.Context, tenant, id uuid.UUID) (int64, error) {
	var v int64
	err := tenancy.InTenantTx(ctx, h.pool, tenant, func(tx pgx.Tx) error {
		r, err := pipeline.Get(ctx, tx, tenant, id)
		if err != nil {
			return err
		}
		v = r.Version
		return nil
	})
	return v, err
}

// parsePatchBody reads `{data, state}` into the merge patch the pipeline
// takes. A top-level state is the state property's value and wins over the
// same property inside data.
func parsePatchBody(raw json.RawMessage, stateProp string) (map[string]any, *problemError) {
	env, fe := decodeBody(raw)
	if fe != nil {
		return nil, recordInvalid(*fe)
	}
	d, hasData := env["data"]
	s, hasState := env["state"]
	if !hasData && !hasState {
		return nil, recordInvalid(invalid("/data", "required"))
	}
	patch := map[string]any{}
	if hasData {
		var err error
		if patch, err = pipeline.DecodeObject(d); err != nil || patch == nil || !isObject(d) {
			return nil, recordInvalid(invalid("/data", "type"))
		}
	}
	if hasState {
		var state string
		if err := json.Unmarshal(s, &state); err != nil || strings.TrimSpace(string(s)) == "null" {
			return nil, recordInvalid(invalid("/state", "type"))
		}
		patch[stateProp] = state
	}
	return patch, nil
}

func isObject(b json.RawMessage) bool {
	t := strings.TrimSpace(string(b))
	return strings.HasPrefix(t, "{")
}

// versionConflictResponse is the 412: the problem with the current ETag in
// the header and in detail, and no record data.
type versionConflictResponse struct {
	body problem.Body
	etag string
}

func (h *handlers) versionConflict(ctx context.Context, current int64) *versionConflictResponse {
	b := h.reg.Body(ctx, problem.VersionConflict)
	b.Detail = fmt.Sprintf("%s Current ETag: %s.", b.Detail, etag(current))
	return &versionConflictResponse{body: b, etag: etag(current)}
}

func (r *versionConflictResponse) VisitPatchRecordResponse(w http.ResponseWriter) error {
	out, err := json.Marshal(r.body)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", problem.ContentType)
	w.Header().Set("ETag", r.etag)
	w.WriteHeader(r.body.Status)
	_, err = w.Write(out)
	return err
}

var _ api.PatchRecordResponseObject = (*versionConflictResponse)(nil)

// GetRecordHistory serves GET /api/v1/records/{entity}/{id}/history.
func (h *handlers) GetRecordHistory(ctx context.Context, req api.GetRecordHistoryRequestObject) (api.GetRecordHistoryResponseObject, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if h.pool == nil || h.cursors == nil || h.audit == nil || h.acl == nil {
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
	// The record is part of the query, so a cursor of one record's history
	// does not decode on another's.
	claims, err := cursor.ClaimsFor(ctx, getRecordHistoryRoute, url.Values{"entity": {req.Entity}, "id": {id.String()}})
	if err != nil {
		return nil, err
	}
	var (
		afterAt time.Time
		afterID uuid.UUID
	)
	if req.Params.Cursor != nil {
		pos, err := h.cursors.Decode(claims, *req.Params.Cursor)
		if err != nil {
			return nil, &problemError{problem.InvalidCursor, nil, err}
		}
		if afterAt, afterID, err = decodeHistoryPos(pos); err != nil {
			return nil, &problemError{problem.InvalidCursor, nil, err}
		}
	}
	// Two transactions (ADR-004-A1 A1-7). First nava_app reads the record in
	// the caller's tenant and checks the caller may read it (P3-31), so
	// another tenant's record, an unreadable one and a missing one are the
	// same 404 before any audit row is read (Security
	// review of PR #432). Only then does the reader's pool read its entries.
	// READ COMMITTED gives each statement its own snapshot, so the split adds
	// no race.
	// The policy is read in the transaction of the read check: every
	// before, after and changed[] below is shaped with it (P3-33).
	var (
		pol     *authz.Policy
		related []uuid.UUID
		people  map[string]string // an outside caller's person fields, every version
	)
	outside := p.Kind == identity.PrincipalKindExternal
	err = tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		rec, row, err := h.recordForRead(ctx, tx, p, req.Entity, id)
		if err != nil {
			return err
		}
		if pol, err = h.policy(ctx, tx, p, req.Entity); err != nil {
			return err
		}
		if outside {
			if people, err = h.store.PersonFields(ctx, tx, req.Entity); err != nil {
				return err
			}
		}
		// The comment and link entries the caller may see (S12, D-3-23):
		// never a work note's without the internal op, never a link to a
		// record the caller cannot read.
		related, err = h.historyRelated(ctx, tx, p, rec, row)
		return err
	})
	var changes []read.Change
	if err == nil {
		var entries []read.Entry
		if entries, err = h.audit.RecordEntriesWith(ctx, p.TenantID, id, related); err == nil {
			replayed := read.Replay(entries)
			if outside {
				// E1-7: invisible entries go before paging, so a page is never
				// short because of what the caller cannot see.
				replayed = outsideHistory(replayed, pol, p, people)
			}
			changes = historyPage(replayed, afterAt, afterID, limit+1)
		}
	}
	if errors.Is(err, pipeline.ErrNotFound) || errors.Is(err, entitytypes.ErrNotFound) {
		return h.notFound(ctx), nil
	}
	if tooLong, ok := errors.AsType[*read.HistoryTooLongError](err); ok {
		// The numbers only: no record data goes to the log or the metric.
		h.log.WarnContext(ctx, "record history longer than the cap",
			slog.String("code", string(problem.HistoryTooLong)), slog.String("entity", req.Entity),
			slog.String("record_id", id.String()), slog.Int64("entries", tooLong.Entries), slog.Int64("cap", tooLong.Max))
		if h.historyTooLong != nil {
			h.historyTooLong.Add(ctx, 1)
		}
		return nil, &problemError{problem.HistoryTooLong, nil, err}
	}
	if errors.Is(err, read.ErrNoDefinitionVersions) {
		return nil, h.maskerFailed(ctx, err)
	}
	if err != nil {
		return nil, err
	}
	page := changes[:min(len(changes), limit)]
	labels := &personLabels{caller: p}
	if outside {
		// E1-7: no staff id; each other person is shown by a label.
		actors := make([]uuid.UUID, 0, len(page))
		for _, c := range page {
			if c.Entry.ActorPrincipalID != nil {
				actors = append(actors, *c.Entry.ActorPrincipalID)
			}
		}
		if err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) (err error) {
			labels, err = personLabelsFor(ctx, tx, p, actors)
			return err
		}); err != nil {
			return nil, err
		}
	}
	out := api.RecordHistory{Items: make([]api.RecordChange, 0, len(page))}
	for _, c := range page {
		actor, actorLabel := labels.show(c.Entry.ActorPrincipalID)
		if st := c.Entry.SubjectType; st == "comment" || st == "record_link" {
			// A comment or link entry: the object it created, as the log has
			// it. It carries no record data, so no field mask applies.
			sub := api.RecordChangeSubject(st)
			after := c.After
			if after == nil {
				after = map[string]any{}
			}
			out.Items = append(out.Items, api.RecordChange{
				At: c.Entry.OccurredAt.UTC(), Source: c.Entry.Source, Action: api.Create, Subject: &sub,
				ActorId: actor, ActorLabel: actorLabel, Changed: []string{}, After: after,
			})
			continue
		}
		// A masked field is absent from before, after and changed[]; an entry
		// that changed only masked fields stays, with an empty changed[].
		before, after := authz.Shape(pol, p, c.Before), authz.Shape(pol, p, c.After)
		// The org unit is never a schema property, so no mask can name it;
		// no reader of a record sees it, and history is no exception. Shape
		// returns copies, so the delete does not touch the replayed diffs.
		delete(before, metadata.ColumnOrgUnitID)
		delete(after, metadata.ColumnOrgUnitID)
		if after == nil {
			after = map[string]any{}
		}
		action := c.Entry.Action
		if action == "state_change" {
			action = string(api.Update) // a state change is an update of the record
		}
		item := api.RecordChange{
			At: c.Entry.OccurredAt.UTC(), Source: c.Entry.Source, Action: api.RecordChangeAction(action),
			ActorId: actor, ActorLabel: actorLabel, Changed: []string{}, After: after,
		}
		if c.Known {
			item.Changed = ChangedPaths(before, after)
		}
		if before != nil {
			item.Before = &before
		}
		out.Items = append(out.Items, item)
	}
	if len(changes) > limit {
		last := changes[limit-1].Entry
		next, err := h.cursors.Encode(claims, encodeHistoryPos(last.OccurredAt, last.ID))
		if err != nil {
			return nil, err
		}
		out.NextCursor = &next
	}
	return api.GetRecordHistory200JSONResponse(out), nil
}

// historyPage returns up to n changes, newest first, older than the position
// (afterAt, afterID) when afterID is not uuid.Nil. changes is oldest first.
func historyPage(changes []read.Change, afterAt time.Time, afterID uuid.UUID, n int) []read.Change {
	var out []read.Change
	for i := len(changes) - 1; i >= 0 && len(out) < n; i-- {
		e := changes[i].Entry
		if afterID != uuid.Nil {
			older := e.OccurredAt.Before(afterAt) || (e.OccurredAt.Equal(afterAt) && e.ID.String() < afterID.String())
			if !older {
				continue
			}
		}
		out = append(out, changes[i])
	}
	return out
}

// ChangedPaths lists, sorted, the JSON pointers under /data of the properties
// that differ between before and after. Objects are compared key by key;
// arrays and scalars count as one value (merge-patch semantics, RFC 7396).
func ChangedPaths(before, after map[string]any) []string {
	out := []string{}
	diff("/data", before, after, &out)
	slices.Sort(out)
	return out
}

func diff(prefix string, before, after map[string]any, out *[]string) {
	keys := map[string]struct{}{}
	for k := range before {
		keys[k] = struct{}{}
	}
	for k := range after {
		keys[k] = struct{}{}
	}
	for k := range maps.Keys(keys) {
		b, inB := before[k]
		a, inA := after[k]
		path := prefix + "/" + escapePointer(k)
		bm, bIsObj := b.(map[string]any)
		am, aIsObj := a.(map[string]any)
		switch {
		case inB && inA && bIsObj && aIsObj:
			diff(path, bm, am, out)
		case inB != inA || !reflect.DeepEqual(b, a):
			*out = append(*out, path)
		}
	}
}

// The cursor position is the last row's (at, id): at in microseconds, which
// is all PostgreSQL keeps.
func encodeHistoryPos(at time.Time, id uuid.UUID) []byte {
	return []byte(strconv.FormatInt(at.UnixMicro(), 10) + ":" + id.String())
}

func decodeHistoryPos(b []byte) (time.Time, uuid.UUID, error) {
	bad := errors.New("history cursor: bad position")
	us, rest, ok := strings.Cut(string(b), ":")
	if !ok {
		return time.Time{}, uuid.Nil, bad
	}
	n, err := strconv.ParseInt(us, 10, 64)
	if err != nil {
		return time.Time{}, uuid.Nil, bad
	}
	id, err := uuid.Parse(rest)
	if err != nil || id == uuid.Nil {
		return time.Time{}, uuid.Nil, bad
	}
	return time.UnixMicro(n).UTC(), id, nil
}
