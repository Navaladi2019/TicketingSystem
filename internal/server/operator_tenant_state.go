package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/secrets"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/requestid"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// Tenant states an operator may set (ADR-016 D3, D4).
const (
	stateActive    = "active"
	stateSuspended = "suspended"
)

// stateAbandoned is the final state of a cancelled setup (ADR-018 D1).
const stateAbandoned = "abandoned"

// StateChangesMetric counts the tenant state changes an operator made, by
// `to` (ADR-016 D8, plan D-16-4). Prometheus:
// operator_tenant_state_changes_total{to}. No tenant label.
const StateChangesMetric = "operator.tenant.state_changes"

// stateReasons are the reason codes of each target state (ADR-016 D4); nil
// for a state an operator may not set.
func stateReasons(state string) []string {
	switch state {
	case stateSuspended:
		return []string{"nonpayment", "security", "customer_request", "other"}
	case stateActive:
		return []string{"payment_received", "incident_resolved", "customer_request", "other"}
	}
	return nil
}

// referencePattern is a ticket id: 1 to 64 of [A-Za-z0-9._/-].
var referencePattern = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,64}$`)

// WithOperatorTenantState turns PUT /api/v1/operator/tenants/{tenant}/state
// and GET .../audit on (ADR-016 D4, D10): p is the nava_onboard pool, used in
// the target tenant's own transaction. Without it the routes answer 501.
func WithOperatorTenantState(p *pgxpool.Pool) Option {
	return func(o *options) { o.stateChangePool = p }
}

// newStateChangeCounter makes the counter of StateChangesMetric and sets both
// series to 0, so the first suspension is a rise from 0 for the alert rule.
func newStateChangeCounter(ctx context.Context, mp metric.MeterProvider) (metric.Int64Counter, error) {
	c, err := mp.Meter("github.com/Navaladi2019/TicketingSystem/internal/server").Int64Counter(
		StateChangesMetric,
		metric.WithDescription("Tenant state changes an operator made, by target state (ADR-016 D8). Counted after the commit, only when a row changed. No tenant label."),
		metric.WithUnit("{change}"))
	if err != nil {
		return nil, err
	}
	for _, to := range []string{stateSuspended, stateActive} {
		c.Add(ctx, 0, metric.WithAttributes(attribute.String("to", to)))
	}
	return c, nil
}

// stateChange is a parsed PUT body.
type stateChange struct {
	state         string
	confirmDomain *string
	reason        string
	reference     string
}

// stateInvalid is a 422 invalid_tenant_state_change at pointer. No request
// value is echoed.
func stateInvalid(pointer, rule string) *problemError {
	return &problemError{problem.InvalidTenantStateChange, []problem.FieldError{invalid(pointer, rule)}, errors.New("invalid tenant state change")}
}

// rawString reads a JSON string member; null and any other type are not one.
func rawString(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 || raw[0] != '"' {
		return "", false
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return "", false
	}
	return s, true
}

// parseStateChange reads {state, confirm_domain?, reason_code, reference?}. A
// member outside those, a value of the wrong type or outside its list, a
// confirm_domain on a reactivate: 422 with a pointer and a rule, never the
// value. A missing confirm_domain on a suspend is checked after the version
// (ADR-016 D8, D9), not here.
func parseStateChange(raw json.RawMessage) (stateChange, *problemError) {
	var sc stateChange
	if len(raw) == 0 {
		return sc, stateInvalid("", "required")
	}
	fields, fe := decodeBody(raw)
	if fe != nil {
		return sc, stateInvalid(fe.Pointer, fe.Rule)
	}
	for name := range fields {
		switch name {
		case "state", "confirm_domain", "reason_code", "reference":
		default:
			return sc, stateInvalid("", "unknown_member")
		}
	}
	rawState, ok := fields["state"]
	if !ok {
		return sc, stateInvalid("/state", "required")
	}
	if sc.state, ok = rawString(rawState); !ok {
		return sc, stateInvalid("/state", "type")
	}
	reasons := stateReasons(sc.state)
	if reasons == nil {
		return sc, stateInvalid("/state", "enum")
	}
	rawReason, ok := fields["reason_code"]
	if !ok {
		return sc, stateInvalid("/reason_code", "required")
	}
	if sc.reason, ok = rawString(rawReason); !ok {
		return sc, stateInvalid("/reason_code", "type")
	}
	if !slices.Contains(reasons, sc.reason) {
		return sc, stateInvalid("/reason_code", "enum")
	}
	if rawRef, ok := fields["reference"]; ok {
		if sc.reference, ok = rawString(rawRef); !ok {
			return sc, stateInvalid("/reference", "type")
		}
		if !referencePattern.MatchString(sc.reference) {
			return sc, stateInvalid("/reference", "pattern")
		}
	}
	if rawDomain, ok := fields["confirm_domain"]; ok {
		if sc.state == stateActive {
			return sc, stateInvalid("/confirm_domain", "not_allowed")
		}
		d, ok := rawString(rawDomain)
		if !ok {
			return sc, stateInvalid("/confirm_domain", "type")
		}
		sc.confirmDomain = &d
	}
	return sc, nil
}

// stateConflict is a 412: the tenant is not at the version the caller read.
type stateConflict struct{ current int64 }

func (*stateConflict) Error() string { return "tenant state version conflict" }

// SetTenantState serves PUT /api/v1/operator/tenants/{tenant}/state (ADR-016
// D4, D8, D9). Only an operator reaches it: operatorAuth refuses a tenant
// token before this runs. The tenant is the path's, the app.tenant_id of the
// one transaction that locks its row, checks, updates `state` alone and
// writes the audit entry. Every refusal returns from that transaction, so
// nothing is written. Order of the refusals: 404, 428, 422, 409, 412 or the
// retry, then the typed domain.
func (h *handlers) SetTenantState(ctx context.Context, req api.SetTenantStateRequestObject) (api.SetTenantStateResponseObject, error) {
	call, ok := ctx.Value(operatorCtxKey{}).(operatorCall)
	if !ok || call.operator.PrincipalID == "" {
		return nil, errNoPrincipal
	}
	if h.stateChangePool == nil {
		return nil, notImplemented()
	}
	var raw json.RawMessage
	if req.Body != nil {
		raw = *req.Body
	}
	versions, haveMatch := ifMatchVersions(req.Params.IfMatch)
	var out api.TenantState
	var sc stateChange
	changed := false
	err := tenancy.InTenantTx(ctx, h.stateChangePool, req.Tenant, func(tx pgx.Tx) error {
		var state string
		var version int64
		err := tx.QueryRow(ctx, `SELECT state, state_version FROM tenants WHERE id = $1 FOR UPDATE`, req.Tenant).Scan(&state, &version)
		if errors.Is(err, pgx.ErrNoRows) {
			// A locking read shows only rows an update policy covers, and none
			// covers an abandoned tenant. That state is final (ADR-018 D1), so
			// it needs no lock.
			err = tx.QueryRow(ctx, `SELECT state, state_version FROM tenants WHERE id = $1 AND state = 'abandoned'`, req.Tenant).Scan(&state, &version)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return &problemError{problem.NotFound, nil, errors.New("unknown tenant")}
		}
		if err != nil {
			return err
		}
		if !haveMatch {
			return &problemError{problem.IfMatchRequired, nil, errors.New("no If-Match")}
		}
		var perr *problemError
		if sc, perr = parseStateChange(raw); perr != nil {
			return perr
		}
		if state == stateAbandoned {
			return &problemError{problem.TenantAbandoned, nil, errors.New("the tenant's setup was cancelled")}
		}
		if state != stateActive && state != stateSuspended {
			return &problemError{problem.TenantProvisioning, nil, errors.New("tenant is not active or suspended")}
		}
		atTarget := state == sc.state
		switch {
		case !atTarget && slices.Contains(versions, version):
			// A change: checked below, then written.
		case atTarget && slices.Contains(versions, version-1):
			// A retry of a change that already happened: nothing is written.
			out = api.TenantState{Id: req.Tenant, State: api.TenantStateState(state), StateVersion: version}
			return nil
		default:
			return &stateConflict{current: version}
		}
		if sc.state == stateSuspended {
			if err := confirmDomain(ctx, tx, req.Tenant, sc.confirmDomain); err != nil {
				return err
			}
		}
		var newVersion int64
		if err := tx.QueryRow(ctx, `UPDATE tenants SET state = $2 WHERE id = $1 RETURNING state_version`, req.Tenant, sc.state).Scan(&newVersion); err != nil {
			return err
		}
		if err := appendStateChange(ctx, tx, call, req.Tenant, state, sc); err != nil {
			return err
		}
		out = api.TenantState{Id: req.Tenant, State: api.TenantStateState(sc.state), StateVersion: newVersion}
		changed = true
		return nil
	})
	var conflict *stateConflict
	var secret *secrets.ErrSecretInDiff
	switch {
	case errors.As(err, &conflict):
		return h.stateVersionConflict(ctx, conflict.current), nil
	case errors.As(err, &secret):
		return nil, stateInvalid("/reference", "secret")
	case err != nil:
		return nil, err
	}
	if changed {
		h.stateChanges.Add(ctx, 1, metric.WithAttributes(attribute.String("to", sc.state)))
		h.log.WarnContext(ctx, "tenant state changed", slog.String("tenant_id", req.Tenant.String()), slog.String("to", sc.state),
			slog.String("operator", call.operator.PrincipalID), slog.String("reason_code", sc.reason))
	}
	etag := `"` + strconv.FormatInt(out.StateVersion, 10) + `"`
	return api.SetTenantState200JSONResponse{Body: out, Headers: api.SetTenantState200ResponseHeaders{ETag: &etag}}, nil
}

// confirmDomain checks the typed domain of a suspend against the tenant's own
// (row-level security limits the read to it), in lower case; a tenant with no
// domain is confirmed by its id (ADR-016 D8).
func confirmDomain(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, typed *string) error {
	wrong := func(rule string) error { return stateInvalid("/confirm_domain", rule) }
	if typed == nil || *typed == "" {
		return wrong("required")
	}
	rows, err := tx.Query(ctx, `SELECT lower(domain) FROM tenant_email_domain WHERE tenant_id = $1`, tenant)
	if err != nil {
		return err
	}
	domains, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	want := lowerASCII(*typed)
	if len(domains) == 0 {
		domains = []string{tenant.String()}
	}
	if !slices.Contains(domains, want) {
		return wrong("mismatch")
	}
	return nil
}

// lowerASCII lower-cases an email domain or a UUID, as the database's lower()
// does for them.
func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b)
}

// appendStateChange writes the one state_change entry of the change, in the
// change's transaction. The actor is the validated operator of the request's
// context; no body member reaches it.
func appendStateChange(ctx context.Context, tx pgx.Tx, call operatorCall, tenant uuid.UUID, before string, sc stateChange) error {
	actor, err := platform.OperatorActor(call.operator)
	if err != nil {
		return err
	}
	_, err = platform.AppendPlatform(ctx, tx, platform.PlatformEntry{
		Actor: actor, Action: platform.ActionStateChange, SubjectType: subjects.PlatformTenant,
		SubjectKey: tenant.String(), Source: platform.SourceSystem, RequestID: requestid.FromContext(ctx),
		Detail: platform.Change{
			Before: platform.TenantDetail{State: before},
			After:  platform.TenantDetail{State: sc.state, ReasonCode: sc.reason, Reference: sc.reference},
		},
	})
	return err
}

// stateConflictResponse is the 412 of a stale If-Match, with the tenant's
// current ETag in the form getTenant gives it.
type stateConflictResponse struct {
	body problem.Body
	etag string
}

func (h *handlers) stateVersionConflict(ctx context.Context, current int64) *stateConflictResponse {
	tag := `"` + strconv.FormatInt(current, 10) + `"`
	b := h.reg.Body(ctx, problem.VersionConflict)
	b.Detail += " Current ETag: " + tag + "."
	return &stateConflictResponse{body: b, etag: tag}
}

// VisitSetTenantStateResponse writes the 412 with the current ETag.
func (r *stateConflictResponse) VisitSetTenantStateResponse(w http.ResponseWriter) error {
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

var _ api.SetTenantStateResponseObject = (*stateConflictResponse)(nil)

// ListTenantAudit serves GET /api/v1/operator/tenants/{tenant}/audit (ADR-016
// D10): the tenant's platform audit entries, newest first. nava_onboard sees
// every entry, so the read filters on the subject type and key itself.
func (h *handlers) ListTenantAudit(ctx context.Context, req api.ListTenantAuditRequestObject) (api.ListTenantAuditResponseObject, error) {
	call, ok := ctx.Value(operatorCtxKey{}).(operatorCall)
	if !ok || call.operator.PrincipalID == "" {
		return nil, errNoPrincipal
	}
	if h.stateChangePool == nil {
		return nil, notImplemented()
	}
	limit := defaultTenantListLimit
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
		if limit < 1 || limit > maxTenantListLimit {
			return nil, listInvalid("/query/limit", "range")
		}
	}
	var entries []platform.TenantEntry
	var more bool
	err := tenancy.InTenantTx(ctx, h.stateChangePool, req.Tenant, func(tx pgx.Tx) error {
		var one int
		if err := tx.QueryRow(ctx, `SELECT 1 FROM tenants WHERE id = $1`, req.Tenant).Scan(&one); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return &problemError{problem.NotFound, nil, errors.New("unknown tenant")}
			}
			return err
		}
		var err error
		entries, more, err = platform.ListTenantEntries(ctx, tx, req.Tenant, limit, req.Params.After)
		if errors.Is(err, platform.ErrNoSuchEntry) {
			return &problemError{problem.InvalidCursor, nil, err}
		}
		return err
	})
	h.logTenantRead(ctx, "operator read a tenant's history", call.operator.PrincipalID, len(entries), err, slog.String("tenant_id", req.Tenant.String()))
	if err != nil {
		return nil, err
	}
	out := api.TenantAuditList{Entries: make([]api.TenantAuditEntry, 0, len(entries))}
	for _, e := range entries {
		out.Entries = append(out.Entries, api.TenantAuditEntry{
			Id: e.ID, OccurredAt: e.OccurredAt, Action: string(e.Action), Actor: e.Actor,
			BeforeState: optional(e.BeforeState), AfterState: optional(e.AfterState),
			ReasonCode: optional(e.ReasonCode), Reference: optional(e.Reference),
		})
	}
	if more && len(entries) > 0 {
		next := entries[len(entries)-1].ID
		out.NextAfter = &next
	}
	return api.ListTenantAudit200JSONResponse(out), nil
}

// optional is nil for "": a member with no value is absent from the answer.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
