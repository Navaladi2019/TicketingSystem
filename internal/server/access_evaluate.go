package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The access dry run (ADR-012-A1 A1-9, TICK-1421): what publishing a draft
// would be refused for, how the two-person gate classifies it, and how many
// users it gives or takes each op and field. It writes nothing and reads no
// record, so it needs no Idempotency-Key (evaluateAccessPattern).

// evaluationBody is the JSON of an AccessEvaluation. Classification and
// Impact are nil when there are problems: such a draft cannot be published.
type evaluationBody struct {
	Problems       []draftProblem      `json:"problems"`
	Classification *classificationBody `json:"classification"`
	Impact         *authz.Impact       `json:"impact"`
}

type draftProblem struct {
	Pointer string `json:"pointer"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type classificationBody struct {
	Kind    authz.ChangeKind     `json:"kind"`
	Reasons []authz.ChangeReason `json:"reasons"`
}

type evaluationResponse struct{ body evaluationBody }

func (r evaluationResponse) VisitEvaluateEntityTypeAccessResponse(w http.ResponseWriter) error {
	b, err := json.Marshal(r.body)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, err = w.Write(b)
	return err
}

func (r *notFoundResponse) VisitEvaluateEntityTypeAccessResponse(w http.ResponseWriter) error {
	return r.write(w)
}

func (r *versionConflictResponse) VisitEvaluateEntityTypeAccessResponse(w http.ResponseWriter) error {
	return r.VisitPatchRecordResponse(w)
}

var (
	_ api.EvaluateEntityTypeAccessResponseObject = evaluationResponse{}
	_ api.EvaluateEntityTypeAccessResponseObject = (*notFoundResponse)(nil)
	_ api.EvaluateEntityTypeAccessResponseObject = (*versionConflictResponse)(nil)
)

// EvaluateEntityTypeAccess serves POST /api/v1/entity-types/{key}/access:evaluate.
// The check order is the publish route's: admin (403), entity type (404),
// If-Match when sent (412), then the body. After the admin check it takes the
// tenant's one dry-run slot (429 when taken), and keeps it until it returns.
// The fold runs after the transaction, so it holds no pool connection.
func (h *handlers) EvaluateEntityTypeAccess(ctx context.Context, req api.EvaluateEntityTypeAccessRequestObject) (api.EvaluateEntityTypeAccessResponseObject, error) {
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
	draft, bodyErr := publishBodyOf(raw)
	held := false
	// Deferred, so an error, a panic and a cancelled request release it too.
	defer func() {
		if held {
			h.dryRuns.finish(p.TenantID)
		}
	}()
	var ev *draftEvaluation
	err := tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		if err := authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		if held = h.dryRuns.start(p.TenantID); !held {
			return &problemError{problem.RateLimited, nil, errDryRunRunning}
		}
		if impossibleKey(req.Key) {
			return authz.ErrNoEntityType
		}
		cur, err := authz.PolicyStore{}.Newest(ctx, tx, req.Key)
		if err != nil {
			return err
		}
		have := 0
		if cur != nil {
			have = cur.Version
		}
		if versions, sent := aclIfMatch(req.Params.IfMatch); sent && !contains(versions, have) {
			return &authz.ConflictError{Current: have}
		}
		if bodyErr != nil {
			return bodyErr
		}
		ev, err = h.evaluateDraft(ctx, tx, req.Key, cur, draft)
		return err
	})
	var conflict *authz.ConflictError
	switch {
	case errors.Is(err, authz.ErrForbidden):
		return nil, &problemError{problem.Forbidden, nil, err}
	case errors.Is(err, authz.ErrNoEntityType):
		return h.notFound(ctx), nil
	case errors.As(err, &conflict):
		return h.versionConflict(ctx, int64(conflict.Current)), nil
	case err != nil:
		return nil, err
	}
	out, err := h.foldDraft(ctx, p.TenantID, ev)
	if err != nil {
		return nil, err
	}
	attrs := []any{slog.String("tenant_id", p.TenantID.String()), slog.String("entity_key", req.Key), slog.Int("problems", len(out.Problems))}
	if out.Impact != nil {
		attrs = append(attrs, slog.String("classification", string(out.Classification.Kind)), slog.Bool("approximate", out.Impact.Approximate))
	}
	h.log.InfoContext(ctx, "access draft evaluated", attrs...)
	return evaluationResponse{out}, nil
}

// publishBodyOf turns a dry-run request {document, masks} into the body
// {rules, masks} the publish route checks. Any other member, explain
// included, is a 400 that does not echo it. A missing member is left to
// authz.Prepare, as a problem of the draft.
func publishBodyOf(raw json.RawMessage) (json.RawMessage, error) {
	fields, fe := decodeBody(raw)
	if fe != nil {
		return nil, &problemError{problem.ValidationFailed, []problem.FieldError{*fe}, errors.New("invalid access draft body")}
	}
	body := make(map[string]json.RawMessage, 2)
	for name, v := range fields {
		switch name {
		case "document":
			body["rules"] = v
		case "masks":
			body["masks"] = v
		default:
			return nil, &problemError{problem.UnknownField, nil, errors.New("unknown field in access draft body")}
		}
	}
	return json.Marshal(body)
}

// draftEvaluation is what the transaction read of a draft: its problems, or
// what classifying and counting it need.
type draftEvaluation struct {
	problems []authz.Problem
	cur      *authz.Published
	prep     *authz.Prepared
	sets     *authz.ImpactSets
}

// evaluateDraft checks draft as a publish over cur (nil for none) would be,
// and when it has no problem reads what foldDraft counts.
func (h *handlers) evaluateDraft(ctx context.Context, tx pgx.Tx, key string, cur *authz.Published, draft json.RawMessage) (*draftEvaluation, error) {
	prep, problems, err := h.checkDraft(ctx, tx, key, draft)
	if err != nil || len(problems) > 0 {
		return &draftEvaluation{problems: problems}, err
	}
	// The category masks of the current definition (ADR-015 D7), as every
	// read applies them.
	before, err := authz.CategoryMasks(ctx, tx, h.store, cur.Policy(key), key)
	if err != nil {
		return nil, err
	}
	after, err := authz.CategoryMasks(ctx, tx, h.store, &authz.Policy{EntityType: key, Document: prep.Document, Masks: prep.MaskList}, key)
	if err != nil {
		return nil, err
	}
	sets, err := authz.ReadImpactSets(ctx, tx, before, after, h.impactSets)
	if err != nil {
		return nil, err
	}
	return &draftEvaluation{cur: cur, prep: prep, sets: sets}, nil
}

// foldDraft classifies a draft with no problem and counts its impact. It is
// the costly part and needs no transaction.
func (h *handlers) foldDraft(ctx context.Context, tenant uuid.UUID, ev *draftEvaluation) (evaluationBody, error) {
	out := evaluationBody{Problems: draftProblems(ev.problems)}
	if ev.sets == nil {
		return out, nil
	}
	if h.onImpactFold != nil {
		h.onImpactFold(ctx, tenant)
	}
	impact, err := ev.sets.Fold(ctx)
	if err != nil {
		return evaluationBody{}, err
	}
	change := authz.ClassifyDraft(ev.cur, ev.prep)
	out.Impact, out.Classification = impact, &classificationBody{Kind: change.Kind, Reasons: change.Reasons}
	if change.Reasons == nil {
		out.Classification.Reasons = []authz.ChangeReason{}
	}
	return out, nil
}

// dryRunRetryAfter is the Retry-After, in seconds, of a dry run refused
// because another is running: one takes well under a second (SP-T2).
const dryRunRetryAfter = "1"

var errDryRunRunning = errors.New("server: an access dry run of this tenant is running")

// dryRunSlots lets each tenant run one access dry run at a time on this
// replica: 256 sets cost about 0.4 s of CPU, which the request rate limit
// alone does not contain (AR-TICK-1421-01). It holds only the tenants with
// one running. The zero value is ready.
type dryRunSlots struct {
	mu      sync.Mutex
	running map[uuid.UUID]struct{}
}

// start takes tenant's slot and reports whether it was free. It never waits.
func (s *dryRunSlots) start(tenant uuid.UUID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, busy := s.running[tenant]; busy {
		return false
	}
	if s.running == nil {
		s.running = map[uuid.UUID]struct{}{}
	}
	s.running[tenant] = struct{}{}
	return true
}

// finish gives the slot back; only the call that started it may.
func (s *dryRunSlots) finish(tenant uuid.UUID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.running, tenant)
}

// checkDraft is every check the publish route makes of a body, with the
// problems as that route's pointers.
func (h *handlers) checkDraft(ctx context.Context, tx pgx.Tx, key string, draft json.RawMessage) (*authz.Prepared, []authz.Problem, error) {
	if problems := authz.CheckSize(draft, h.aclLimit()); len(problems) > 0 {
		return nil, problems, nil
	}
	prep, problems := authz.Prepare(draft, h.aclLimit())
	if len(problems) > 0 {
		return nil, problems, nil
	}
	if prep.Format != 2 {
		return nil, []authz.Problem{{Pointer: "/rules", Rule: authz.RuleType}}, nil
	}
	problems, err := h.policyProblems(ctx, tx, key, prep, nil)
	if err != nil || len(problems) > 0 {
		return nil, problems, err
	}
	var masked *entitytypes.MaskConflictError
	err = h.store.CheckMaskCoupling(ctx, tx, key, prep.Document, prep.MaskList)
	if errors.As(err, &masked) {
		return nil, []authz.Problem{{Pointer: "/masks", Rule: string(problem.MaskConflictsNumberFormat)}}, nil
	}
	return prep, nil, err
}

// draftProblems renders problems of a publish body for the draft it came
// from: a pointer under /rules is into the document.
func draftProblems(problems []authz.Problem) []draftProblem {
	out := make([]draftProblem, len(problems))
	for i, p := range problems {
		out[i] = draftProblem{Pointer: strings.TrimPrefix(p.Pointer, "/rules"), Code: p.Rule, Message: problemMessage(p.Rule)}
	}
	return out
}

// problemMessage is a problem's code in English. It never holds a value of
// the draft.
func problemMessage(code string) string {
	switch code {
	case authz.RuleRequired:
		return "This member is required."
	case authz.RuleType:
		return "This value has the wrong type."
	case authz.RuleUnknownKey:
		return "This member is not known here."
	case authz.RuleField:
		return "The entity type has no such field."
	case authz.RuleUnknownState:
		return "The entity type has no such state."
	case authz.RuleForeignID:
		return "The tenant has no such group, user or org unit."
	case authz.RuleUnresolvedRef:
		return "No condition has this name."
	case authz.RuleRefCycle:
		return "The conditions refer to each other in a circle."
	case authz.RuleMaskSubj:
		return "A mask can name groups and users only."
	case authz.RuleMaskWrite:
		return "A mask cannot let someone write a field they cannot read."
	case authz.RuleDocumentTooLarge:
		return "This part is larger than the platform allows."
	case string(problem.MaskConflictsNumberFormat):
		return "A masked field is part of the record number, so the number would show it."
	}
	return fmt.Sprintf("This part breaks the rule %q of access documents.", code)
}
