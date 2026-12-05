package server

import (
	"bytes"
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/embedding"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// secretNote is the replay body's instruction (ADR-007 D13: the secret is
// returned only on the first 201).
const secretNote = //nolint:gosec // prose, not a credential
"The client secret is returned only once and is not repeated. Rotate it in the identity provider."

// registerIntegrationClient is the integration branch of RegisterEmbeddingClient
// (TICK-822, ADR-007 D4, D13). The order of writes is the invariant (TICK-821):
//
//  1. validate the tenant and groups, writing nothing;
//  2. create or adopt the Keycloak client (no delete compensation);
//  3. insert the registry row, so group sync can tell the service account is an
//     integration principal;
//  4. only then check for memberships in another tenant, and add the
//     service account to the tenant's organization and groups.
//
// A crash replay (adopt path) repeats 3 before 4. A membership in another
// tenant is 409 and nothing is added: this route is the only writer of an
// integration service account's memberships (the registry has no tenant column).
func (h *handlers) registerIntegrationClient(ctx context.Context, call operatorCall, key string, b api.RegisterEmbeddingClientRequest) (api.RegisterEmbeddingClientResponseObject, error) {
	adm, ok := h.hostClients.(identity.IntegrationClientAdmin)
	if !ok {
		return nil, notImplemented()
	}
	tenantID := *b.TenantId
	kcGroups, bad, err := h.tenantGroups(ctx, tenantID, b.Groups)
	if err != nil {
		return nil, err
	}
	if len(bad) > 0 {
		return nil, &problemError{problem.ValidationFailed, bad, errors.New("invalid integration client")}
	}
	orgID, err := adm.TenantOrgID(ctx, tenantID)
	if errors.Is(err, identity.ErrNotFound) {
		return nil, &problemError{problem.ValidationFailed, []problem.FieldError{invalid("/tenant_id", "unknown")}, err}
	}
	if err != nil {
		return nil, err
	}
	ic, err := adm.EnsureIntegrationClient(ctx, identity.IntegrationClientSpec{ClientID: b.ClientId, DisplayName: b.DisplayName})
	if err != nil {
		if errors.Is(err, identity.ErrClientConflict) {
			return nil, &problemError{problem.EmbeddingClientExists, nil, err}
		}
		return nil, err
	}
	entry := operatorRegistration{
		Operator: call.operator, ClientID: b.ClientId, DisplayName: b.DisplayName, Kind: string(b.Kind),
		Hash: registrationHash(call.operator.PrincipalID, key, call.hash), TenantID: tenantID.String(),
	}
	inserted, err := h.insertRegistration(ctx, entry)
	if err != nil {
		return nil, err
	}
	foreign, err := adm.HasForeignMembership(ctx, tenantID, orgID, ic.ServiceAccountUserID)
	if err != nil {
		return nil, err
	}
	if foreign {
		return nil, &problemError{problem.EmbeddingClientExists, nil, errors.New("service account is bound to another tenant")}
	}
	if err := adm.BindServiceAccount(ctx, ic.ServiceAccountUserID, orgID, kcGroups); err != nil {
		return nil, err
	}
	tid := b.TenantId
	out := api.EmbeddingClientRegistration{
		ClientId: b.ClientId, DisplayName: b.DisplayName, Kind: api.EmbeddingClientRegistrationKind(b.Kind),
		State: api.EmbeddingClientRegistrationState(embedding.RegistryStateActive), TenantId: tid,
	}
	if inserted && ic.Secret != "" {
		out.ClientSecret = &ic.Secret
	} else {
		note := secretNote
		out.SecretNote = &note
	}
	return api.RegisterEmbeddingClient201JSONResponse(out), nil
}

// tenantGroups checks the tenant exists and is active and that every group is
// a live group of it, and returns the groups' Keycloak ids. Unknown tenant or
// a foreign group are 400 field errors; nothing is written.
func (h *handlers) tenantGroups(ctx context.Context, tenantID uuid.UUID, groups *[]uuid.UUID) ([]string, []problem.FieldError, error) {
	var state string
	err := h.embeddingPool.QueryRow(ctx, `SELECT state FROM tenants WHERE id = $1`, tenantID).Scan(&state)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, []problem.FieldError{invalid("/tenant_id", "unknown")}, nil
		}
		return nil, nil, err
	}
	if state != identity.TenantStateActive {
		return nil, []problem.FieldError{invalid("/tenant_id", "unknown")}, nil
	}
	if groups == nil || len(*groups) == 0 {
		return nil, nil, nil
	}
	want := slices.Clone(*groups)
	slices.SortFunc(want, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	want = slices.Compact(want)
	rows, err := h.embeddingPool.Query(ctx, `SELECT keycloak_group_id FROM groups WHERE tenant_id = $1 AND id = ANY($2) AND deleted_at IS NULL`, tenantID, want)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var kc []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, nil, err
		}
		kc = append(kc, id)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	if len(kc) != len(want) {
		return nil, []problem.FieldError{invalid("/groups", "not_in_tenant")}, nil
	}
	return kc, nil, nil
}
