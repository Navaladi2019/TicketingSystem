package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/cursor"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The access change requests of the two-person rule (ADR-012-A1 A1-8, A1-12;
// TICK-1422). The rules of who may file and decide one are authz's; these
// routes check the tenant admin first, then the policy against the entity
// type's definition, which authz does not read, in the same transaction. A
// route that fails rolls that transaction back, so nothing is written.

const (
	listChangeRequestsRoute = "listAccessChangeRequests"
	changeRequestPageSize   = 50
)

// changeRequestBody is the JSON of an AccessChangeRequest. Document and masks
// are the stored bytes.
type changeRequestBody struct {
	ID             uuid.UUID                `json:"id"`
	Kind           authz.ChangeRequestKind  `json:"kind"`
	EntityType     *string                  `json:"entity_type"`
	BaseACLVersion *int                     `json:"base_acl_version"`
	Document       json.RawMessage          `json:"document"`
	Masks          json.RawMessage          `json:"masks"`
	SettingValue   *bool                    `json:"setting_value"`
	Reasons        []authz.ChangeReason     `json:"reasons"`
	RequestedBy    uuid.UUID                `json:"requested_by"`
	AIRunID        *uuid.UUID               `json:"ai_run_id"`
	State          authz.ChangeRequestState `json:"state"`
	CreatedAt      time.Time                `json:"created_at"`
	ExpiresAt      time.Time                `json:"expires_at"`
	Expired        bool                     `json:"expired"`
	Stale          bool                     `json:"stale"`
	DecidedBy      *uuid.UUID               `json:"decided_by"`
	DecidedAt      *time.Time               `json:"decided_at"`
	AppliedVersion *int                     `json:"applied_version"`
}

func requestBodyOf(v *authz.ChangeRequestView) changeRequestBody {
	b := changeRequestBody{
		ID: v.ID, Kind: v.Kind, BaseACLVersion: v.BaseVersion, Document: v.RulesJSON, Masks: v.MasksJSON,
		SettingValue: v.SettingValue, Reasons: v.Reasons, RequestedBy: v.RequestedBy, State: v.State,
		CreatedAt: v.CreatedAt.UTC(), ExpiresAt: v.ExpiresAt.UTC(), Expired: v.Expired, Stale: v.Stale,
		DecidedBy: v.DecidedBy, AppliedVersion: v.AppliedVersion,
	}
	if v.EntityKey != "" {
		b.EntityType = &v.EntityKey
	}
	if b.Reasons == nil {
		b.Reasons = []authz.ChangeReason{}
	}
	if v.DecidedAt != nil {
		at := v.DecidedAt.UTC()
		b.DecidedAt = &at
	}
	return b
}

// changeRequestResponse is one request, with the status of the operation that
// answers it.
type changeRequestResponse struct {
	status int
	body   changeRequestBody
}

func (r changeRequestResponse) write(w http.ResponseWriter) error {
	return writeJSON(w, r.status, r.body)
}

func writeJSON(w http.ResponseWriter, status int, body any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, err = w.Write(b)
	return err
}

func (r changeRequestResponse) VisitCreateAccessChangeRequestResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r changeRequestResponse) VisitCreateAccessSettingChangeRequestResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r changeRequestResponse) VisitGetAccessChangeRequestResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r changeRequestResponse) VisitRejectAccessChangeRequestResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r changeRequestResponse) VisitWithdrawAccessChangeRequestResponse(w http.ResponseWriter) error {
	return r.write(w)
}

type changeRequestListResponse struct {
	Items      []changeRequestBody `json:"items"`
	NextCursor *string             `json:"next_cursor,omitempty"`
}

func (r changeRequestListResponse) VisitListAccessChangeRequestsResponse(w http.ResponseWriter) error {
	return writeJSON(w, http.StatusOK, r)
}

func (r accessResponse) VisitApproveAccessChangeRequestResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r settingResponse) VisitApproveAccessChangeRequestResponse(w http.ResponseWriter) error {
	return r.write(w)
}

func (r *notFoundResponse) VisitCreateAccessChangeRequestResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitGetAccessChangeRequestResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitApproveAccessChangeRequestResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitRejectAccessChangeRequestResponse(w http.ResponseWriter) error {
	return r.write(w)
}
func (r *notFoundResponse) VisitWithdrawAccessChangeRequestResponse(w http.ResponseWriter) error {
	return r.write(w)
}

func (r *versionConflictResponse) VisitCreateAccessChangeRequestResponse(w http.ResponseWriter) error {
	return r.VisitPatchRecordResponse(w)
}

var (
	_ api.CreateAccessChangeRequestResponseObject        = changeRequestResponse{}
	_ api.CreateAccessChangeRequestResponseObject        = (*notFoundResponse)(nil)
	_ api.CreateAccessChangeRequestResponseObject        = (*versionConflictResponse)(nil)
	_ api.CreateAccessSettingChangeRequestResponseObject = changeRequestResponse{}
	_ api.ListAccessChangeRequestsResponseObject         = changeRequestListResponse{}
	_ api.GetAccessChangeRequestResponseObject           = changeRequestResponse{}
	_ api.ApproveAccessChangeRequestResponseObject       = accessResponse{}
	_ api.ApproveAccessChangeRequestResponseObject       = settingResponse{}
	_ api.RejectAccessChangeRequestResponseObject        = changeRequestResponse{}
	_ api.WithdrawAccessChangeRequestResponseObject      = changeRequestResponse{}
)

// writer is the caller of a route that writes: a principal of the database.
func (h *handlers) writer(ctx context.Context) (identity.Principal, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return p, errNoPrincipal
	}
	if h.pool == nil {
		return p, notImplemented()
	}
	return p, nil
}

func userPublisher(p identity.Principal) authz.Publisher {
	return authz.Publisher{Principal: &p.PrincipalID, Source: audit.SourceUser}
}

// asAdmin runs fn in one transaction of p's tenant, after the tenant admin
// check.
func (h *handlers) asAdmin(ctx context.Context, p identity.Principal, fn func(tx pgx.Tx) error) error {
	return tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		if err := authz.RequireTenantAdminTx(ctx, tx, p); err != nil {
			return err
		}
		return fn(tx)
	})
}

// changeRequestProblem maps a refusal of a change request route to its
// problem; an error it does not know is returned as is (500).
func (h *handlers) changeRequestProblem(ctx context.Context, err error) error {
	var (
		bad     *accessPolicyError
		invalid *authz.InvalidPolicyError
		masked  *entitytypes.MaskConflictError
		token   *entitytypes.FieldTokenError
		secret  *audit.ErrSecretInDiff
	)
	var code problem.Code
	switch {
	case errors.As(err, &bad):
		return h.invalidPolicy(ctx, inDocument(bad.problems))
	case errors.As(err, &invalid):
		return h.invalidPolicy(ctx, inDocument(invalid.Problems))
	case errors.As(err, &masked):
		return maskConflictProblem(masked, err)
	case errors.As(err, &token) && token.Rule == entitytypes.RuleMasked:
		return maskConflictProblem(&entitytypes.MaskConflictError{Format: token.Format, Field: token.Field}, err)
	case errors.As(err, &secret):
		return h.secretRefused(ctx, secret, documentPointer(string(secret.Path)))
	case errors.Is(err, authz.ErrAIRunNotAccepted):
		return h.invalidPolicy(ctx, []authz.Problem{{Pointer: "/ai_run_id", Rule: authz.RuleValue}})
	case errors.Is(err, authz.ErrForbidden), errors.Is(err, authz.ErrApproverNotUser), errors.Is(err, authz.ErrApproverClient):
		code = problem.Forbidden
	case errors.Is(err, authz.ErrApproverIsRequester):
		code = problem.ApproverIsRequester
	case errors.Is(err, authz.ErrApproverNotSeparate):
		code = problem.ApproverNotSeparate
	case errors.Is(err, authz.ErrRequesterNotUser):
		code = problem.RequesterNotUser
	case errors.Is(err, authz.ErrRequestExpired):
		code = problem.RequestExpired
	case errors.Is(err, authz.ErrRequestStale):
		code = problem.RequestStale
	case errors.Is(err, authz.ErrRequestDecided):
		code = problem.RequestDecided
	case errors.Is(err, authz.ErrNotWidening):
		code = problem.NotWidening
	default:
		return err
	}
	// The reason, for the on-call: authz's text holds no value of a request.
	h.log.WarnContext(ctx, "access change request refused", slog.String("code", string(code)), slog.String("reason", err.Error()))
	return &problemError{code, nil, err}
}

// inDocument points the problems of a publish body {rules, masks} into the
// request body, which names the rules `document`.
func inDocument(ps []authz.Problem) []authz.Problem {
	out := slices.Clone(ps)
	for i := range out {
		out[i].Pointer = documentPointer(out[i].Pointer)
	}
	return out
}

// documentPointer is inDocument for one pointer.
func documentPointer(p string) string {
	if rest, ok := strings.CutPrefix(p, "/rules"); ok {
		return "/document" + rest
	}
	return p
}

// bodyMembers reads a request body with only the named members. A non-null
// ai_run_id is refused until S56.
func bodyMembers(raw json.RawMessage, names ...string) (map[string]json.RawMessage, error) {
	fields, fe := decodeBody(raw)
	if fe != nil {
		return nil, &accessPolicyError{[]authz.Problem{{Pointer: strings.TrimPrefix(fe.Pointer, "/body"), Rule: fe.Rule}}}
	}
	if v, ok := fields["ai_run_id"]; ok && string(v) != "null" {
		return nil, &accessPolicyError{[]authz.Problem{{Pointer: "/ai_run_id", Rule: authz.RuleValue}}}
	}
	for name := range fields {
		if name != "ai_run_id" && !slices.Contains(names, name) {
			// The name is the caller's, so it is not echoed.
			return nil, &accessPolicyError{[]authz.Problem{{Pointer: "", Rule: authz.RuleUnknownKey}}}
		}
	}
	return fields, nil
}

func badMember(pointer, rule string) error {
	return &accessPolicyError{[]authz.Problem{{Pointer: pointer, Rule: rule}}}
}

// aclRequest is the body of createAccessChangeRequest: the publish body it
// stands for and the version it was made from.
func aclRequest(raw json.RawMessage) (draft json.RawMessage, base int, err error) {
	fields, err := bodyMembers(raw, "document", "masks", "base_acl_version")
	if err != nil {
		return nil, 0, err
	}
	v, ok := fields["base_acl_version"]
	if !ok {
		return nil, 0, badMember("/base_acl_version", authz.RuleRequired)
	}
	if json.Unmarshal(v, &base) != nil || string(v) == "null" || base < 0 {
		return nil, 0, badMember("/base_acl_version", authz.RuleType)
	}
	body := make(map[string]json.RawMessage, 2)
	if d, ok := fields["document"]; ok {
		body["rules"] = d
	}
	if m, ok := fields["masks"]; ok {
		body["masks"] = m
	}
	draft, err = json.Marshal(body)
	return draft, base, err
}

// checkStored is what authz leaves to the route (TICK-1420 item 3): the mask
// fields, policy fields and transition targets against the entity type's
// current definition, and the number format's mask coupling.
func (h *handlers) checkStored(ctx context.Context, tx pgx.Tx, key string, prep *authz.Prepared) error {
	problems, err := h.policyProblems(ctx, tx, key, prep, nil)
	if err != nil {
		return err
	}
	if len(problems) > 0 {
		return &accessPolicyError{problems}
	}
	return h.store.CheckMaskCoupling(ctx, tx, key, prep.Document, prep.MaskList)
}

// CreateAccessChangeRequest serves
// POST /api/v1/entity-types/{key}/access-change-requests.
func (h *handlers) CreateAccessChangeRequest(ctx context.Context, req api.CreateAccessChangeRequestRequestObject) (api.CreateAccessChangeRequestResponseObject, error) {
	p, err := h.writer(ctx)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if req.Body != nil {
		raw = *req.Body
	}
	draft, base, bodyErr := aclRequest(raw)
	var resp changeRequestResponse
	err = h.asAdmin(ctx, p, func(tx pgx.Tx) error {
		if impossibleKey(req.Key) {
			return authz.ErrNoEntityType
		}
		// An unknown key is a 404 before anything about the body.
		if _, err := h.store.GetCurrent(ctx, tx, req.Key); err != nil {
			return err
		}
		if bodyErr != nil {
			return bodyErr
		}
		cur, err := authz.PolicyStore{}.Newest(ctx, tx, req.Key)
		if err != nil {
			return err
		}
		have := 0
		if cur != nil {
			have = cur.Version
		}
		if have != base {
			return &authz.ConflictError{Current: have}
		}
		if problems := authz.CheckSize(draft, h.aclLimit()); len(problems) > 0 {
			return &accessPolicyError{problems}
		}
		prep, problems := authz.Prepare(draft, h.aclLimit())
		if len(problems) > 0 {
			return &accessPolicyError{problems}
		}
		if err := h.checkStored(ctx, tx, req.Key, prep); err != nil {
			return err
		}
		filed, err := authz.CreateChangeRequest(ctx, tx, authz.ChangeRequestInput{
			Kind: authz.ChangeRequestACL, EntityKey: req.Key, BaseVersion: base, Policy: prep,
			By: userPublisher(p), TTL: h.changeRequestTTL,
		})
		if err != nil {
			return err
		}
		resp, err = h.filedResponse(ctx, tx, filed.ID)
		return err
	})
	var conflict *authz.ConflictError
	switch {
	case errors.Is(err, authz.ErrNoEntityType), errors.Is(err, entitytypes.ErrNotFound):
		return h.notFound(ctx), nil
	case errors.As(err, &conflict):
		return h.versionConflict(ctx, int64(conflict.Current)), nil
	case err != nil:
		return nil, h.changeRequestProblem(ctx, err)
	}
	h.logFiled(ctx, p, resp.body)
	return resp, nil
}

// filedResponse reads a new request back and completes the Idempotency-Key
// with its 201, in the transaction that filed it.
func (h *handlers) filedResponse(ctx context.Context, tx pgx.Tx, id uuid.UUID) (changeRequestResponse, error) {
	view, err := authz.GetChangeRequest(ctx, tx, id)
	if err != nil {
		return changeRequestResponse{}, err
	}
	resp := changeRequestResponse{status: http.StatusCreated, body: requestBodyOf(view)}
	return resp, idempotency.CompleteInTx(ctx, tx, resp.write)
}

func (h *handlers) logFiled(ctx context.Context, p identity.Principal, b changeRequestBody) {
	h.log.InfoContext(ctx, "access change request filed", slog.String("tenant_id", p.TenantID.String()),
		slog.String("change_request_id", b.ID.String()), slog.String("kind", string(b.Kind)))
}

// CreateAccessSettingChangeRequest serves POST /api/v1/access-change-requests:
// a request to turn the two-person rule off.
func (h *handlers) CreateAccessSettingChangeRequest(ctx context.Context, req api.CreateAccessSettingChangeRequestRequestObject) (api.CreateAccessSettingChangeRequestResponseObject, error) {
	p, err := h.writer(ctx)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if req.Body != nil {
		raw = *req.Body
	}
	var resp changeRequestResponse
	err = h.asAdmin(ctx, p, func(tx pgx.Tx) error {
		fields, err := bodyMembers(raw, "kind", "setting_value")
		if err != nil {
			return err
		}
		if string(fields["kind"]) != `"setting"` {
			return badMember("/kind", authz.RuleValue)
		}
		var value *bool
		if json.Unmarshal(fields["setting_value"], &value) != nil || value == nil {
			return badMember("/setting_value", authz.RuleType)
		}
		filed, err := authz.CreateChangeRequest(ctx, tx, authz.ChangeRequestInput{
			Kind: authz.ChangeRequestSetting, SettingValue: *value, By: userPublisher(p), TTL: h.changeRequestTTL,
		})
		if err != nil {
			return err
		}
		resp, err = h.filedResponse(ctx, tx, filed.ID)
		return err
	})
	if err != nil {
		return nil, h.changeRequestProblem(ctx, err)
	}
	h.logFiled(ctx, p, resp.body)
	return resp, nil
}

// ApproveAccessChangeRequest serves
// POST /api/v1/access-change-requests/{id}:approve. The definition checks run
// after authz has published, under the definition lock it took, so no
// definition publish can slip between them; a failure rolls everything back.
func (h *handlers) ApproveAccessChangeRequest(ctx context.Context, req api.ApproveAccessChangeRequestRequestObject) (api.ApproveAccessChangeRequestResponseObject, error) {
	p, err := h.writer(ctx)
	if err != nil {
		return nil, err
	}
	var resp api.ApproveAccessChangeRequestResponseObject
	err = h.asAdmin(ctx, p, func(tx pgx.Tx) error {
		pub, err := authz.ApproveChangeRequest(ctx, tx, req.Id, userPublisher(p))
		if err != nil {
			return err
		}
		if pub == nil {
			setting, err := twoPersonResponse(false)
			if err != nil {
				return err
			}
			resp = setting
			return idempotency.CompleteInTx(ctx, tx, setting.VisitApproveAccessChangeRequestResponse)
		}
		view, err := authz.GetChangeRequest(ctx, tx, req.Id)
		if err != nil {
			return err
		}
		prep, problems, err := view.Prepared()
		if err != nil {
			return err
		}
		if len(problems) > 0 {
			return &accessPolicyError{problems}
		}
		if err := h.checkStored(ctx, tx, view.EntityKey, prep); err != nil {
			return err
		}
		published := accessResponse{pub: pub}
		resp = published
		return idempotency.CompleteInTx(ctx, tx, published.VisitApproveAccessChangeRequestResponse)
	})
	switch {
	case errors.Is(err, authz.ErrNoChangeRequest):
		return h.notFound(ctx), nil
	case err != nil:
		if ps, ok := pgCheckProblem(err); ok {
			// A check no request can cause, such as a missing audit entry, is
			// a 422 too: the constraint name tells the on-call which it was.
			var pg *pgconn.PgError
			errors.As(err, &pg)
			h.log.WarnContext(ctx, "access change request approval refused by the database backstop",
				slog.String("code", ps[0].Rule), slog.String("constraint", pg.ConstraintName))
			return nil, h.invalidPolicy(ctx, inDocument(ps))
		}
		return nil, h.changeRequestProblem(ctx, err)
	}
	h.log.InfoContext(ctx, "access change request approved", slog.String("tenant_id", p.TenantID.String()),
		slog.String("change_request_id", req.Id.String()))
	return resp, nil
}

// decide runs a rejection or a withdrawal and answers the decided request.
func (h *handlers) decide(ctx context.Context, id uuid.UUID, decide func(context.Context, pgx.Tx, uuid.UUID, authz.Publisher) error) (changeRequestResponse, error) {
	var resp changeRequestResponse
	p, err := h.writer(ctx)
	if err != nil {
		return resp, err
	}
	err = h.asAdmin(ctx, p, func(tx pgx.Tx) error {
		if err := decide(ctx, tx, id, userPublisher(p)); err != nil {
			return err
		}
		view, err := authz.GetChangeRequest(ctx, tx, id)
		if err != nil {
			return err
		}
		resp = changeRequestResponse{status: http.StatusOK, body: requestBodyOf(view)}
		return idempotency.CompleteInTx(ctx, tx, resp.write)
	})
	if err == nil {
		h.log.InfoContext(ctx, "access change request closed", slog.String("tenant_id", p.TenantID.String()),
			slog.String("change_request_id", id.String()), slog.String("state", string(resp.body.State)))
	}
	return resp, err
}

// RejectAccessChangeRequest serves
// POST /api/v1/access-change-requests/{id}:reject.
func (h *handlers) RejectAccessChangeRequest(ctx context.Context, req api.RejectAccessChangeRequestRequestObject) (api.RejectAccessChangeRequestResponseObject, error) {
	resp, err := h.decide(ctx, req.Id, authz.RejectChangeRequest)
	switch {
	case errors.Is(err, authz.ErrNoChangeRequest):
		return h.notFound(ctx), nil
	case err != nil:
		return nil, h.changeRequestProblem(ctx, err)
	}
	return resp, nil
}

// WithdrawAccessChangeRequest serves
// POST /api/v1/access-change-requests/{id}:withdraw.
func (h *handlers) WithdrawAccessChangeRequest(ctx context.Context, req api.WithdrawAccessChangeRequestRequestObject) (api.WithdrawAccessChangeRequestResponseObject, error) {
	resp, err := h.decide(ctx, req.Id, authz.WithdrawChangeRequest)
	switch {
	case errors.Is(err, authz.ErrNoChangeRequest):
		return h.notFound(ctx), nil
	case err != nil:
		return nil, h.changeRequestProblem(ctx, err)
	}
	return resp, nil
}

// GetAccessChangeRequest serves GET /api/v1/access-change-requests/{id}.
func (h *handlers) GetAccessChangeRequest(ctx context.Context, req api.GetAccessChangeRequestRequestObject) (api.GetAccessChangeRequestResponseObject, error) {
	p, err := h.writer(ctx)
	if err != nil {
		return nil, err
	}
	var resp changeRequestResponse
	err = h.asAdmin(ctx, p, func(tx pgx.Tx) error {
		view, err := authz.GetChangeRequest(ctx, tx, req.Id)
		if err != nil {
			return err
		}
		resp = changeRequestResponse{status: http.StatusOK, body: requestBodyOf(view)}
		return nil
	})
	switch {
	case errors.Is(err, authz.ErrNoChangeRequest):
		return h.notFound(ctx), nil
	case err != nil:
		return nil, h.changeRequestProblem(ctx, err)
	}
	return resp, nil
}

// ListAccessChangeRequests serves GET /api/v1/access-change-requests.
func (h *handlers) ListAccessChangeRequests(ctx context.Context, req api.ListAccessChangeRequestsRequestObject) (api.ListAccessChangeRequestsResponseObject, error) {
	p, err := h.writer(ctx)
	if err != nil {
		return nil, err
	}
	if h.cursors == nil {
		return nil, notImplemented()
	}
	f := authz.ChangeRequestFilter{Limit: changeRequestPageSize + 1}
	query := url.Values{}
	if s := req.Params.State; s != nil {
		// The validator does not refuse a value outside an enum on every
		// binding, and an unknown state would read as an empty list.
		if !s.Valid() {
			return nil, listInvalid("/query/state", "enum")
		}
		f.State = authz.ChangeRequestState(*s)
		query.Set("state", string(*s))
	}
	if k := req.Params.EntityType; k != nil {
		if impossibleKey(*k) || *k == "" {
			return nil, listInvalid("/query/entity_type", "value")
		}
		f.EntityKey = *k
		query.Set("entity_type", *k)
	}
	claims, err := cursor.ClaimsFor(ctx, listChangeRequestsRoute, query)
	if err != nil {
		return nil, err
	}
	if req.Params.Cursor != nil {
		pos, err := h.cursors.Decode(claims, *req.Params.Cursor)
		if err != nil {
			return nil, &problemError{problem.InvalidCursor, nil, err}
		}
		at, id, _ := strings.Cut(string(pos), " ")
		var errAt, errID error
		f.Before, errAt = time.Parse(time.RFC3339Nano, at)
		f.BeforeID, errID = uuid.Parse(id)
		if err := errors.Join(errAt, errID); err != nil {
			return nil, &problemError{problem.InvalidCursor, nil, err}
		}
	}
	var rows []*authz.ChangeRequestView
	if err := h.asAdmin(ctx, p, func(tx pgx.Tx) (err error) {
		rows, err = authz.ListChangeRequests(ctx, tx, f)
		return err
	}); err != nil {
		return nil, h.changeRequestProblem(ctx, err)
	}
	out := changeRequestListResponse{Items: []changeRequestBody{}}
	for _, v := range rows[:min(len(rows), changeRequestPageSize)] {
		out.Items = append(out.Items, requestBodyOf(v))
	}
	if len(rows) > changeRequestPageSize {
		last := rows[changeRequestPageSize-1]
		next, err := h.cursors.Encode(claims, []byte(last.CreatedAt.UTC().Format(time.RFC3339Nano)+" "+last.ID.String()))
		if err != nil {
			return nil, err
		}
		out.NextCursor = &next
	}
	return out, nil
}
