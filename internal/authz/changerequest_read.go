package authz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The reads of change requests (ADR-012-A1 A1-8, TICK-1422). They check no
// right: the route checks the tenant admin first, in the same transaction.

// ChangeRequestView is a change request with what is computed when it is read.
type ChangeRequestView struct {
	ChangeRequest
	// EntityKey is an acl request's entity type, "" for a setting request.
	EntityKey string
	// Expired and Stale are about a pending request only: a decided one can
	// no longer expire or be overtaken.
	Expired, Stale bool
}

// Prepared checks an acl request's stored policy again, as approving it does.
func (r *ChangeRequest) Prepared() (*Prepared, []Problem, error) {
	body, err := policyDoc(r.RulesJSON, r.MasksJSON)
	if err != nil {
		return nil, nil, fmt.Errorf("authz: encode policy: %w", err)
	}
	prep, problems := Prepare(body, maxStoredDocumentBytes)
	return prep, problems, nil
}

// viewSQL reads requests of tenant $1. A request is stale when what it was
// filed against has changed: the newest version for an acl request, the
// setting itself for a setting request.
const viewSQL = `
SELECT r.id, r.kind, coalesce(d.key, ''), r.base_acl_version, r.rules::text, r.masks::text, r.setting_value, r.reasons::text,
       r.requested_by, r.state, r.created_at, r.expires_at, r.decided_by, r.decided_at, r.applied_version,
       r.state = 'pending' AND r.expires_at <= now(),
       r.state = 'pending' AND CASE r.kind
           WHEN 'acl' THEN r.base_acl_version IS DISTINCT FROM (
               SELECT coalesce(max(v.version), 0) FROM acl_versions v
               WHERE v.tenant_id = r.tenant_id AND v.entity_definition_id = r.definition_id)
           ELSE r.setting_value IS NOT DISTINCT FROM (SELECT t.access_two_person FROM tenants t WHERE t.id = r.tenant_id)
       END
FROM access_change_request r
LEFT JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.definition_id
WHERE r.tenant_id = $1`

func scanView(row pgx.CollectableRow) (*ChangeRequestView, error) {
	var (
		v            ChangeRequestView
		kind, state  string
		rules, masks *string
		reasons      string
	)
	if err := row.Scan(&v.ID, &kind, &v.EntityKey, &v.BaseVersion, &rules, &masks, &v.SettingValue, &reasons,
		&v.RequestedBy, &state, &v.CreatedAt, &v.ExpiresAt, &v.DecidedBy, &v.DecidedAt, &v.AppliedVersion, &v.Expired, &v.Stale); err != nil {
		return nil, err
	}
	v.Kind, v.State = ChangeRequestKind(kind), ChangeRequestState(state)
	if rules != nil {
		v.RulesJSON = json.RawMessage(*rules)
	}
	if masks != nil {
		v.MasksJSON = json.RawMessage(*masks)
	}
	if err := json.Unmarshal([]byte(reasons), &v.Reasons); err != nil {
		return nil, fmt.Errorf("authz: decode change request reasons: %w", err)
	}
	return &v, nil
}

// GetChangeRequest reads one request of the transaction's tenant;
// ErrNoChangeRequest for an unknown id and for another tenant's.
func GetChangeRequest(ctx context.Context, tx pgx.Tx, id uuid.UUID) (*ChangeRequestView, error) {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("authz: %w", err)
	}
	rows, err := tx.Query(ctx, viewSQL+" AND r.id = $2", tenant, id)
	if err != nil {
		return nil, fmt.Errorf("authz: read change request: %w", err)
	}
	v, err := pgx.CollectExactlyOneRow(rows, scanView)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoChangeRequest
	}
	if err != nil {
		return nil, fmt.Errorf("authz: read change request: %w", err)
	}
	return v, nil
}

// ChangeRequestFilter selects a page of requests, newest first.
type ChangeRequestFilter struct {
	// State and EntityKey keep only matching requests; "" keeps all.
	State     ChangeRequestState
	EntityKey string
	// Before, when not zero, continues after the request BeforeID made then.
	Before   time.Time
	BeforeID uuid.UUID
	Limit    int
}

// ListChangeRequests reads a page of the transaction's tenant's requests,
// newest first.
func ListChangeRequests(ctx context.Context, tx pgx.Tx, f ChangeRequestFilter) ([]*ChangeRequestView, error) {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("authz: %w", err)
	}
	q, args := viewSQL, []any{tenant}
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	if f.State != "" {
		q += " AND r.state = " + arg(string(f.State))
	}
	if f.EntityKey != "" {
		q += " AND d.key = " + arg(f.EntityKey)
	}
	if !f.Before.IsZero() {
		q += " AND (r.created_at, r.id) < (" + arg(f.Before) + "::timestamptz, " + arg(f.BeforeID) + "::uuid)"
	}
	q += " ORDER BY r.created_at DESC, r.id DESC LIMIT " + arg(f.Limit)
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("authz: list change requests: %w", err)
	}
	out, err := pgx.CollectRows(rows, scanView)
	if err != nil {
		return nil, fmt.Errorf("authz: list change requests: %w", err)
	}
	return out, nil
}
