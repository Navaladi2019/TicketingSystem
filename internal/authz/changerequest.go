package authz

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// Two-person change requests (ADR-012-A1 A1-8, A1-12; PLAN-013-A1 C3,
// TICK-1420): filing one, and approving, rejecting or withdrawing it. The gate
// that makes them necessary is in twoperson.go.
// docs/data/access-change-request.md has the table and the database's guard.
//
// Every function here writes in the caller's tenant transaction. On an error
// the caller must roll it back, as tenancy.InTenantTx does: a request is
// marked approved before its version is published.

// The refusals of the two-person rule, with the HTTP answer each stands for.
var (
	// ErrSecondApprovalRequired: the change widens access and needs an
	// approved request (409 second_approval_required). The gate returns it as
	// a *SecondApprovalError, which carries the reasons.
	ErrSecondApprovalRequired = errors.New("authz: the change widens access and needs a second approval")
	// ErrApproverIsRequester: 403 approver_is_requester.
	ErrApproverIsRequester = errors.New("authz: the approver filed the change request")
	// ErrApproverNotSeparate: the approver and the requester are not shown to be
	// two people: a shared or unknown email address or login, a requester that
	// is not a user, or an approver who became an admin after the request was
	// filed (403 approver_not_separate).
	ErrApproverNotSeparate = errors.New("authz: the approver is not separate from the requester")
	// ErrApproverNotUser: an integration, an AI or a system actor (403).
	ErrApproverNotUser = errors.New("authz: the approver is not a person")
	// ErrApproverClient: the approval came through a host application or the
	// external-user portal, not a first-party client (403).
	ErrApproverClient = errors.New("authz: the approval did not come through a first-party client")
	// ErrRequestExpired: 409 request_expired.
	ErrRequestExpired = errors.New("authz: the change request has expired")
	// ErrRequestStale: what the request was filed against has changed (409
	// request_stale).
	ErrRequestStale = errors.New("authz: the change request is stale")
	// ErrRequestDecided: 409 request_decided.
	ErrRequestDecided = errors.New("authz: the change request is already decided")
	// ErrNotWidening: the change needs no request (409 not_widening).
	ErrNotWidening = errors.New("authz: the change does not widen access")
	// ErrNoChangeRequest: the transaction's tenant has no such request.
	// Another tenant's request is the same error (404).
	ErrNoChangeRequest = errors.New("authz: no such change request")
	// ErrNotRequester: only the requester withdraws a request. It is an
	// ErrForbidden (403).
	ErrNotRequester = fmt.Errorf("%w: only the requester withdraws a change request", ErrForbidden)
	// ErrRequesterNotUser: an integration files a request. The person who holds
	// its secret could approve it, so it is no first person (ADR-012-E1) (403
	// requester_not_user).
	ErrRequesterNotUser = errors.New("authz: the requester is not a person")
	// ErrAIRunNotAccepted: the change names an AI run, and nothing can check
	// one until S56 (TICK-1432) (422).
	ErrAIRunNotAccepted = errors.New("authz: ai_run_id is not accepted yet")
)

// ChangeRequestKind is what a change request changes.
type ChangeRequestKind string

// The kinds.
const (
	// ChangeRequestACL publishes a widening access version.
	ChangeRequestACL ChangeRequestKind = "acl"
	// ChangeRequestSetting turns the two-person rule off.
	ChangeRequestSetting ChangeRequestKind = "setting"
)

// ChangeRequestState is the stored state. Expired and stale are not states:
// they are computed.
type ChangeRequestState string

// The states.
const (
	ChangeRequestPending   ChangeRequestState = "pending"
	ChangeRequestApproved  ChangeRequestState = "approved"
	ChangeRequestRejected  ChangeRequestState = "rejected"
	ChangeRequestWithdrawn ChangeRequestState = "withdrawn"
)

// How long a request may wait for its decision (A1-8).
const (
	DefaultChangeRequestTTL = 7 * 24 * time.Hour
	MinChangeRequestTTL     = time.Hour
	MaxChangeRequestTTL     = 30 * 24 * time.Hour
)

// maxStoredDocumentBytes is the highest limit an operator can set on rules
// and on masks (config.MaxACLMaxDocumentBytes, the database's own limit). A
// request was held to the operator's limit when it was filed.
const maxStoredDocumentBytes = 131072

// ChangeRequestInput is a request to file.
type ChangeRequestInput struct {
	Kind ChangeRequestKind
	// EntityKey, BaseVersion and Policy are an acl request's: the entity type,
	// the version the change was made from, and the checked policy (Prepare).
	EntityKey   string
	BaseVersion int
	Policy      *Prepared
	// SettingValue is a setting request's. Only false needs a request.
	SettingValue bool
	// By is the requester, an admin of the tenant and a user.
	By Publisher
	// TTL is how long the request may wait; 0 is DefaultChangeRequestTTL.
	TTL time.Duration
}

// ChangeRequest is a stored change request.
type ChangeRequest struct {
	ID   uuid.UUID
	Kind ChangeRequestKind
	// DefinitionID, BaseVersion, RulesJSON and MasksJSON are an acl request's.
	DefinitionID         *uuid.UUID
	BaseVersion          *int
	RulesJSON, MasksJSON json.RawMessage
	// SettingValue is a setting request's.
	SettingValue *bool
	Reasons      []ChangeReason
	RequestedBy  uuid.UUID
	State        ChangeRequestState
	CreatedAt    time.Time
	ExpiresAt    time.Time
	// DecidedBy and DecidedAt are nil while the request is pending.
	DecidedBy *uuid.UUID
	DecidedAt *time.Time
	// AppliedVersion is the version an approved acl request published.
	AppliedVersion *int

	aiRunID *uuid.UUID
	expired bool
}

const insertRequestSQL = `
INSERT INTO access_change_request (tenant_id, id, kind, definition_id, base_acl_version, rules, masks, setting_value, reasons, requested_by, expires_at)
VALUES ($1, $2, $3, $4, $5, $6::text::jsonb, $7::text::jsonb, $8, $9::text::jsonb, $10, now() + $11::bigint * interval '1 microsecond')
RETURNING created_at, expires_at`

// CreateChangeRequest files a request for a widening change, with its audit
// entry, in tx. The requester must be an admin and a user (ErrRequesterNotUser).
// An acl request is classified against the newest version. It is
// refused with *ConflictError when that version is not in.BaseVersion, with
// *InvalidPolicyError when the policy names a group, user or unit the tenant
// does not have, and with ErrNotWidening when it needs no second approval: it
// narrows, or it is the type's first version. The checks that need the
// definition (mask fields, transition targets) are the route's, as for a
// publish.
func CreateChangeRequest(ctx context.Context, tx pgx.Tx, in ChangeRequestInput) (*ChangeRequest, error) {
	if in.By.AIRunID != nil {
		return nil, ErrAIRunNotAccepted
	}
	ttl := in.TTL
	if ttl == 0 {
		ttl = DefaultChangeRequestTTL
	}
	if ttl < MinChangeRequestTTL || ttl > MaxChangeRequestTTL {
		return nil, fmt.Errorf("authz: change request ttl %s is outside %s to %s", ttl, MinChangeRequestTTL, MaxChangeRequestTTL)
	}
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("authz: %w", err)
	}
	if err := requireAdmin(ctx, tx, in.By); err != nil {
		return nil, err
	}
	if err := requireUser(ctx, tx, tenant, *in.By.Principal); err != nil {
		return nil, err
	}
	r := &ChangeRequest{Kind: in.Kind, RequestedBy: *in.By.Principal, State: ChangeRequestPending, Reasons: []ChangeReason{}}
	switch in.Kind {
	case ChangeRequestACL:
		err = r.fillACL(ctx, tx, in)
	case ChangeRequestSetting:
		err = r.fillSetting(ctx, tx, tenant, in)
	default:
		err = fmt.Errorf("authz: unknown change request kind %q", in.Kind)
	}
	if err != nil {
		return nil, err
	}
	if r.ID, err = uuid.NewV7(); err != nil {
		return nil, fmt.Errorf("authz: mint request id: %w", err)
	}
	reasons, err := json.Marshal(r.Reasons)
	if err != nil {
		return nil, fmt.Errorf("authz: encode reasons: %w", err)
	}
	if err := tx.QueryRow(ctx, insertRequestSQL, tenant, r.ID, string(r.Kind), r.DefinitionID, r.BaseVersion, textOrNil(r.RulesJSON), textOrNil(r.MasksJSON),
		r.SettingValue, string(reasons), r.RequestedBy, ttl.Microseconds()).Scan(&r.CreatedAt, &r.ExpiresAt); err != nil {
		return nil, fmt.Errorf("authz: insert change request: %w", err)
	}
	if err := auditRequest(ctx, tx, nil, r, in.By); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *ChangeRequest) fillACL(ctx context.Context, tx pgx.Tx, in ChangeRequestInput) error {
	if in.Policy == nil {
		return errors.New("authz: an acl change request needs a policy")
	}
	cur, err := PolicyStore{}.Newest(ctx, tx, in.EntityKey)
	if err != nil {
		return err
	}
	have := 0
	if cur != nil {
		have = cur.Version
	}
	if have != in.BaseVersion {
		return &ConflictError{Current: have}
	}
	problems, err := tenantProblems(ctx, tx, in.Policy)
	if err != nil {
		return err
	}
	if len(problems) > 0 {
		return &InvalidPolicyError{Problems: problems}
	}
	if cur == nil {
		return ErrNotWidening // the first version publishes directly
	}
	// The request is stored and returned as format 2, whatever was submitted,
	// so the reasons point into that form.
	stored := *in.Policy
	stored.Format = 2
	change := ClassifyChange(cur.prepared(0), &stored)
	if change.Kind != ChangeWidening {
		return ErrNotWidening
	}
	r.DefinitionID, r.BaseVersion, r.Reasons = &cur.DefinitionID, &have, change.Reasons
	r.RulesJSON, r.MasksJSON = in.Policy.Rules, in.Policy.Masks
	return nil
}

func (r *ChangeRequest) fillSetting(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, in ChangeRequestInput) error {
	on, err := twoPersonOn(ctx, tx, tenant)
	if err != nil {
		return err
	}
	if in.SettingValue || !on {
		return ErrNotWidening
	}
	r.SettingValue = &in.SettingValue
	return nil
}

// tenantProblems are the problems of p's group, user and unit ids in the
// transaction's tenant, as the publish route names them.
func tenantProblems(ctx context.Context, tx pgx.Tx, p *Prepared) ([]Problem, error) {
	scope, err := NotInTenant(ctx, tx, p.Refs)
	if err != nil {
		return nil, err
	}
	if p.Format == 2 {
		for i := range scope {
			scope[i].Rule = RuleForeignID
		}
	}
	nested, err := NestedUnderUnits(ctx, tx, p.Refs)
	if err != nil {
		return nil, err
	}
	return sortProblems(append(scope, nested...)), nil
}

// lockRequestSQL takes the lock every decision takes first, so of two
// concurrent decisions the second reads the first's outcome.
const lockRequestSQL = `
SELECT id, kind, definition_id, base_acl_version, rules::text, masks::text, setting_value, reasons::text, requested_by, ai_run_id,
       state, created_at, expires_at, expires_at <= now(), decided_by, applied_version
FROM access_change_request
WHERE tenant_id = $1 AND id = $2
FOR UPDATE`

func lockRequest(ctx context.Context, tx pgx.Tx, tenant, id uuid.UUID) (*ChangeRequest, error) {
	var (
		r            ChangeRequest
		kind, state  string
		rules, masks *string
		reasons      string
	)
	err := tx.QueryRow(ctx, lockRequestSQL, tenant, id).Scan(&r.ID, &kind, &r.DefinitionID, &r.BaseVersion, &rules, &masks, &r.SettingValue, &reasons,
		&r.RequestedBy, &r.aiRunID, &state, &r.CreatedAt, &r.ExpiresAt, &r.expired, &r.DecidedBy, &r.AppliedVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoChangeRequest
	}
	if err != nil {
		return nil, fmt.Errorf("authz: lock change request: %w", err)
	}
	r.Kind, r.State = ChangeRequestKind(kind), ChangeRequestState(state)
	if rules != nil {
		r.RulesJSON = json.RawMessage(*rules)
	}
	if masks != nil {
		r.MasksJSON = json.RawMessage(*masks)
	}
	if err := json.Unmarshal([]byte(reasons), &r.Reasons); err != nil {
		return nil, fmt.Errorf("authz: decode change request reasons: %w", err)
	}
	return &r, nil
}

// ApproveChangeRequest approves a pending request as by and applies it, in tx
// (A1-8). An acl request publishes exactly the stored policy as the version
// after its base, published by the approver, and the version is returned. A
// setting request sets tenants.access_two_person, and the result is nil. The
// approver must be an admin of the tenant, a user, on a first-party client, and
// separate from the requester. A stored policy that names something the tenant
// no longer has is an *InvalidPolicyError.
func ApproveChangeRequest(ctx context.Context, tx pgx.Tx, id uuid.UUID, by Publisher) (*Published, error) {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("authz: %w", err)
	}
	// The locks, always in this order: the request, then what it changes.
	r, err := lockRequest(ctx, tx, tenant, id)
	if err != nil {
		return nil, err
	}
	if by.AIRunID != nil || r.aiRunID != nil {
		return nil, ErrAIRunNotAccepted
	}
	var entityKey string
	if r.Kind == ChangeRequestACL {
		if entityKey, err = lockDefinition(ctx, tx, tenant, *r.DefinitionID); err != nil {
			return nil, err
		}
	}
	if err := checkApprover(ctx, tx, tenant, r, by); err != nil {
		return nil, err
	}
	switch {
	case r.State != ChangeRequestPending:
		return nil, ErrRequestDecided
	case r.expired:
		return nil, ErrRequestExpired
	case r.Kind == ChangeRequestSetting:
		return nil, approveSetting(ctx, tx, tenant, r, by)
	}
	return approveACL(ctx, tx, tenant, r, entityKey, by)
}

const definitionKeySQL = `SELECT key FROM entity_definitions WHERE tenant_id = $1 AND id = $2`

// lockDefinition takes the publish path's lock on the definition and returns
// its key.
func lockDefinition(ctx context.Context, tx pgx.Tx, tenant, def uuid.UUID) (string, error) {
	var key string
	if err := tx.QueryRow(ctx, definitionKeySQL, tenant, def).Scan(&key); err != nil {
		return "", fmt.Errorf("authz: read the change request's entity type: %w", err)
	}
	var locked uuid.UUID
	if err := tx.QueryRow(ctx, lockDefinitionSQL, tenant, key).Scan(&locked); err != nil {
		return "", fmt.Errorf("authz: lock entity type: %w", err)
	}
	if locked != def {
		return "", errors.New("authz: the entity type's key names another definition now")
	}
	return key, nil
}

func approveACL(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, r *ChangeRequest, entityKey string, by Publisher) (*Published, error) {
	base := *r.BaseVersion
	cur, err := newest(ctx, tx, tenant, *r.DefinitionID)
	if err != nil {
		return nil, err
	}
	if cur == nil || cur.Version != base {
		return nil, ErrRequestStale
	}
	prep, err := recheck(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	if ClassifyChange(cur.prepared(0), prep).Kind != ChangeWidening {
		return nil, ErrNotWidening
	}
	created, err := createdEntry(ctx, tx, tenant, r)
	if err != nil {
		return nil, err
	}
	applied := base + 1
	if err := decideRequest(ctx, tx, tenant, r, ChangeRequestApproved, &applied, by); err != nil {
		return nil, err
	}
	tenancy.Forget(tx, policyKey{entityKey})
	pub, err := publishRaw(ctx, tx, publication{
		tenant: tenant, def: *r.DefinitionID, expected: base, by: by,
		rules: prep.Rules, masks: prep.Masks, format: prep.Format,
		approval: &approval{request: r.ID, createdEntry: created},
	})
	if _, conflict := errors.AsType[*ConflictError](err); conflict {
		return nil, ErrRequestStale
	}
	return pub, err
}

// recheck runs the publish checks on the stored policy again: a group, user or
// unit may be gone since it was filed. The result must be the stored bytes, so
// what is published is what was filed and reviewed. A policy this release
// would store in another form has to be filed again.
func recheck(ctx context.Context, tx pgx.Tx, r *ChangeRequest) (*Prepared, error) {
	body, err := policyDoc(r.RulesJSON, r.MasksJSON)
	if err != nil {
		return nil, fmt.Errorf("authz: encode policy: %w", err)
	}
	prep, problems := Prepare(body, maxStoredDocumentBytes)
	if len(problems) > 0 {
		return nil, &InvalidPolicyError{Problems: problems}
	}
	if problems, err = tenantProblems(ctx, tx, prep); err != nil {
		return nil, err
	}
	if len(problems) > 0 {
		return nil, &InvalidPolicyError{Problems: problems}
	}
	if !bytes.Equal(prep.Rules, r.RulesJSON) || !bytes.Equal(prep.Masks, r.MasksJSON) {
		return nil, fmt.Errorf("%w: the stored policy is not in this release's stored form", ErrRequestStale)
	}
	return prep, nil
}

const setTwoPersonSQL = `UPDATE tenants SET access_two_person = $2 WHERE id = $1 AND access_two_person <> $2`

// settingDoc is the setting as its audit entry holds it.
type settingDoc struct {
	AccessTwoPerson bool `json:"access_two_person"`
}

func approveSetting(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, r *ChangeRequest, by Publisher) error {
	on, err := twoPersonOn(ctx, tx, tenant)
	if err != nil {
		return err
	}
	if on == *r.SettingValue {
		return ErrRequestStale
	}
	created, err := createdEntry(ctx, tx, tenant, r)
	if err != nil {
		return err
	}
	// The request first: tenants_access_two_person_guard looks for it.
	if err := decideRequest(ctx, tx, tenant, r, ChangeRequestApproved, nil, by); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, setTwoPersonSQL, tenant, *r.SettingValue)
	if err != nil {
		return fmt.Errorf("authz: set access_two_person: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return ErrRequestStale // changed since it was read above
	}
	return appendConfigEntry(ctx, tx, configEntry{
		action: audit.ActionUpdate, subject: audit.SubjectTenantSetting, id: tenant,
		before: settingDoc{on}, after: settingDoc{*r.SettingValue}, cause: &created,
	}, by)
}

// RejectChangeRequest rejects a pending request as by, an admin of the
// tenant, in tx. An expired request can be rejected.
func RejectChangeRequest(ctx context.Context, tx pgx.Tx, id uuid.UUID, by Publisher) error {
	return closeRequest(ctx, tx, id, by, ChangeRequestRejected, func(*ChangeRequest) error { return requireAdmin(ctx, tx, by) })
}

// WithdrawChangeRequest withdraws a pending request as by, its requester, in
// tx; ErrNotRequester for anyone else. An expired request can be withdrawn.
func WithdrawChangeRequest(ctx context.Context, tx pgx.Tx, id uuid.UUID, by Publisher) error {
	return closeRequest(ctx, tx, id, by, ChangeRequestWithdrawn, func(r *ChangeRequest) error {
		if by.Principal == nil || *by.Principal != r.RequestedBy {
			return ErrNotRequester
		}
		return nil
	})
}

func closeRequest(ctx context.Context, tx pgx.Tx, id uuid.UUID, by Publisher, to ChangeRequestState, allowed func(*ChangeRequest) error) error {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return fmt.Errorf("authz: %w", err)
	}
	r, err := lockRequest(ctx, tx, tenant, id)
	if err != nil {
		return err
	}
	if err := allowed(r); err != nil {
		return err
	}
	if r.State != ChangeRequestPending {
		return ErrRequestDecided
	}
	return decideRequest(ctx, tx, tenant, r, to, nil, by)
}

// decideSQL is the one update a request ever gets. decided_at is the
// database's now(): access_change_request_decide_once refuses any other.
const decideSQL = `
UPDATE access_change_request SET state = $3, decided_by = $4, decided_at = now(), applied_version = $5
WHERE tenant_id = $1 AND id = $2 AND state = 'pending'`

// decideRequest decides r, which the caller has locked and checked, and writes its
// audit entry.
func decideRequest(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, r *ChangeRequest, to ChangeRequestState, applied *int, by Publisher) error {
	tag, err := tx.Exec(ctx, decideSQL, tenant, r.ID, string(to), by.Principal, applied)
	if err != nil {
		return fmt.Errorf("authz: decide change request: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return ErrRequestDecided
	}
	after := *r
	after.State, after.DecidedBy, after.AppliedVersion = to, by.Principal, applied
	return auditRequest(ctx, tx, r, &after, by)
}

func textOrNil(b json.RawMessage) *string {
	if b == nil {
		return nil
	}
	s := string(b)
	return &s
}
