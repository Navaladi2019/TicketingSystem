package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/patchwalk"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/read"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/cursor"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/visibility"
)

const listRecordDecisionsRoute = "listRecordDecisions"

// ListRecordDecisions serves GET /api/v1/records/{entity}/{id}/decisions
// (ADR-019 D12): the actions that ran on a record. It is the only route that
// shows an action's inputs, each reader the ones they may see.
func (h *handlers) ListRecordDecisions(ctx context.Context, req api.ListRecordDecisionsRequestObject) (api.ListRecordDecisionsResponseObject, error) {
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
	claims, err := cursor.ClaimsFor(ctx, listRecordDecisionsRoute, url.Values{"entity": {req.Entity}, "id": {id.String()}})
	if err != nil {
		return nil, err
	}
	var after *read.Position
	if req.Params.Cursor != nil {
		pos, err := h.cursors.Decode(claims, *req.Params.Cursor)
		if err != nil {
			return nil, &problemError{problem.InvalidCursor, nil, err}
		}
		at, last, err := decodeHistoryPos(pos)
		if err != nil {
			return nil, &problemError{problem.InvalidCursor, nil, err}
		}
		after = &read.Position{At: at, ID: last}
	}
	// Two transactions, as in GetRecordHistory: nava_app decides whether the
	// caller may read the record, and which fields, before the audit reader
	// reads any entry.
	var (
		visible func(field string) bool
		filter  read.ActionRunFilter
	)
	err = tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		if _, _, err := h.recordForRead(ctx, tx, p, req.Entity, id); err != nil {
			return err
		}
		def, _, err := h.currentType(ctx, tx, p, req.Entity)
		if err != nil {
			return err
		}
		pol, err := h.policy(ctx, tx, p, req.Entity)
		if err != nil {
			return err
		}
		visible = visibleFields(def, pol, p)
		filter, err = h.decisionFilter(ctx, tx, p, visibility.MaskOf(pol, p, def.FixedColumns()), id)
		return err
	})
	if isNotFound(err) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, err
	}
	entries, err := h.audit.RawActionRuns(ctx, p.TenantID, id, filter, after, limit+1)
	if err != nil {
		return nil, err
	}
	page := entries[:min(len(entries), limit)]
	out := api.RecordDecisions{Items: make([]api.RecordDecision, len(page))}
	for i, e := range page {
		if out.Items[i], err = decisionBody(e, visible); err != nil {
			return nil, err
		}
	}
	// No input names a record yet. The story that adds one removes here, on
	// nava_app, the ids of records the caller may not read (ADR-019 D12,
	// rule 4): the audit reader can't read records.
	if len(entries) > limit {
		last := page[limit-1]
		next, err := h.cursors.Encode(claims, encodeHistoryPos(last.OccurredAt, last.ID))
		if err != nil {
			return nil, err
		}
		out.NextCursor = &next
	}
	return api.ListRecordDecisions200JSONResponse(out), nil
}

// decisionFilter leaves out what would tell the caller something hidden from them
// (ADR-012-A3, ADR-019-E3 E3-4). If mask, theirs of the record's type, hides
// anything: every entry of a workflow or an AI agent. Otherwise: those of the AI
// runs they can't see in full, which another type's mask can hide through what
// started the run. Erased entries have lost their AI run's id, so they go as soon
// as one entry might.
func (h *handlers) decisionFilter(ctx context.Context, tx pgx.Tx, p identity.Principal, mask visibility.Mask, record uuid.UUID) (read.ActionRunFilter, error) {
	if mask.Anything() {
		return read.ActionRunFilter{}, nil
	}
	full, all, err := h.aiRunReader(tx, p).OfRecord(ctx, record)
	return read.ActionRunFilter{Workflow: true, AIRuns: full, Erased: all}, err
}

// visibleFields reports which fields of a record p may see: those of the
// type's current version that are no secret and that pol, p's policy with the
// computed category masks, doesn't hide.
func visibleFields(def *metadata.Compiled, pol *authz.Policy, p identity.Principal) func(field string) bool {
	fields, secret := def.PropertyTypes(), def.SecretProperties()
	return func(field string) bool {
		_, known := fields[field]
		return known && pol != nil && !slices.Contains(secret, field) && authz.Readable(pol, p, field)
	}
}

// decisionBody is one action_run entry (pipeline.AuditActionRun writes them)
// for a reader who may see the fields visible admits. An input is hidden
// unless it lists a field and the reader may see every field it lists; the
// names in the entry decide, no old document is read. An op this doesn't
// know is left out.
func decisionBody(e read.Entry, visible func(field string) bool) (api.RecordDecision, error) {
	out := api.RecordDecision{
		At: e.OccurredAt.UTC(), ActorId: e.ActorPrincipalID, Source: e.Source,
		Inputs: []api.RecordDecisionInput{}, InputsTruncated: e.DiffTruncated || e.Diff == nil,
	}
	if e.VersionAfter != nil {
		out.RecordVersion = *e.VersionAfter
	}
	if e.Diff == nil { // erased
		return out, nil
	}
	var ops []struct {
		Path  patchwalk.Pointer `json:"path"`
		Value json.RawMessage   `json:"value"`
	}
	if err := json.Unmarshal(e.Diff, &ops); err != nil {
		return api.RecordDecision{}, badActionRun(e)
	}
	for _, op := range ops {
		switch path := op.Path.Segments(); {
		case slices.Equal(path, []string{"action_run"}):
			var run struct {
				Action          *string `json:"action"`
				DocumentVersion *int32  `json:"document_version"`
				Outcome         *string `json:"outcome"`
			}
			if err := json.Unmarshal(op.Value, &run); err != nil {
				return api.RecordDecision{}, badActionRun(e)
			}
			out.Action, out.DocumentVersion, out.Outcome = run.Action, run.DocumentVersion, run.Outcome
		case len(path) == 3 && path[0] == "action_run" && path[1] == "inputs":
			var given struct {
				Value  json.RawMessage `json:"value"`
				Fields []string        `json:"fields"`
			}
			if err := json.Unmarshal(op.Value, &given); err != nil {
				return api.RecordDecision{}, badActionRun(e)
			}
			in := api.RecordDecisionInput{Name: path[2]}
			if len(given.Fields) > 0 && !slices.ContainsFunc(given.Fields, func(f string) bool { return !visible(f) }) {
				in.Value = &given.Value
			} else {
				hidden := true
				in.Hidden = &hidden
			}
			out.Inputs = append(out.Inputs, in)
		}
	}
	slices.SortFunc(out.Inputs, func(a, b api.RecordDecisionInput) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

var errBadActionRun = errors.New("decisions: an action_run entry is not of the form its writer gives it")

// badActionRun names the entry and nothing of its diff: a decoder's error can
// quote an input.
func badActionRun(e read.Entry) error { return fmt.Errorf("%w: %s", errBadActionRun, e.ID) }

func (r *notFoundResponse) VisitListRecordDecisionsResponse(w http.ResponseWriter) error {
	return r.write(w)
}
