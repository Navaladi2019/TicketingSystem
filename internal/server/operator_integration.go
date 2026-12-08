package server

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/embedding"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// secretNote is the replay body's instruction (ADR-007 D13: the secret is
// returned only on the first 201).
const secretNote = //nolint:gosec // prose, not a credential
"The client secret is returned only once and is not repeated. Rotate it in the identity provider."

// registerIntegrationClient is the integration branch of RegisterEmbeddingClient
// (TICK-822, ADR-007 D4, D13). The order of writes is the invariant (TICK-821):
//
//  1. validate the tenant and groups, and read (never write) the service
//     account's current memberships; a membership in another tenant is 409
//     before anything is committed;
//  2. create or adopt the Keycloak client (no delete compensation);
//  3. insert the registry row, so group sync can tell the service account is an
//     integration principal;
//  4. only then add the service account to the tenant's organization and groups.
//
// A crash replay (adopt path) repeats 3 before 4: no membership is ever added
// before the row exists. This route is the only writer of an integration
// service account's memberships (the registry has no tenant column).
func (h *handlers) registerIntegrationClient(ctx context.Context, call operatorCall, key string, b api.RegisterEmbeddingClientRequest) (api.RegisterEmbeddingClientResponseObject, error) {
	adm, ok := h.hostClients.(identity.IntegrationClientAdmin)
	if !ok {
		return nil, notImplemented()
	}
	tenantID := *b.TenantId
	bad, err := h.activeTenant(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	var paths []string
	if b.Groups != nil {
		paths = *b.Groups
	}
	prefix := identity.TenantGroupPrefix(tenantID)
	for i, p := range paths {
		if !strings.HasPrefix(p, prefix) || len(p) == len(prefix) || badGroupPath(p) {
			bad = append(bad, invalid("/groups/"+strconv.Itoa(i), "not_in_tenant"))
		}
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
	kcGroups, err := adm.TenantGroupIDs(ctx, tenantID, paths)
	if errors.Is(err, identity.ErrNotFound) {
		return nil, &problemError{problem.ValidationFailed, []problem.FieldError{invalid("/groups", "not_in_tenant")}, err}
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
	// Read-only, so it may run before the row: rule 6 forbids adding a
	// membership before the row exists, not looking. A hand-placed membership
	// in another tenant leaves no active row and no audit entry naming this one.
	foreign, err := adm.HasForeignMembership(ctx, tenantID, orgID, ic.ServiceAccountUserID)
	if err != nil {
		return nil, err
	}
	if foreign {
		return nil, &problemError{problem.EmbeddingClientExists, nil, errors.New("service account is bound to another tenant")}
	}
	entry := operatorRegistration{
		Operator: call.operator, ClientID: b.ClientId, DisplayName: b.DisplayName, Kind: string(b.Kind),
		Hash: registrationHash(call.operator.PrincipalID, key, call.hash), TenantID: tenantID.String(),
	}
	if _, err := h.insertRegistration(ctx, entry); err != nil {
		return nil, err
	}
	if err := adm.BindServiceAccount(ctx, ic.ServiceAccountUserID, orgID, kcGroups); err != nil {
		return nil, err
	}
	out := api.EmbeddingClientRegistration{
		ClientId: b.ClientId, DisplayName: b.DisplayName, Kind: api.EmbeddingClientRegistrationKind(b.Kind),
		State: api.EmbeddingClientRegistrationState(embedding.RegistryStateActive), TenantId: b.TenantId,
	}
	// Only the call that created the client holds a secret, so it alone
	// returns it, even when a concurrent identical request inserted the row.
	if ic.Secret != "" {
		out.ClientSecret = &ic.Secret
	} else {
		note := secretNote
		out.SecretNote = &note
	}
	return noStoreRegistration{api.RegisterEmbeddingClient201JSONResponse(out)}, nil
}

// noStoreRegistration is the 201 that may carry client_secret: no cache may keep it.
type noStoreRegistration struct {
	api.RegisterEmbeddingClient201JSONResponse
}

func (r noStoreRegistration) VisitRegisterEmbeddingClientResponse(w http.ResponseWriter) error {
	w.Header().Set("Cache-Control", "no-store")
	return r.RegisterEmbeddingClient201JSONResponse.VisitRegisterEmbeddingClientResponse(w)
}

// activeTenant checks, in a transaction scoped to the tenant (the policy
// tenants_onboard_select shows nava_onboard only that tenant), that the tenant
// exists and is active. Anything else is a 400 field error; nothing is written.
func (h *handlers) activeTenant(ctx context.Context, tenantID uuid.UUID) ([]problem.FieldError, error) {
	var bad []problem.FieldError
	err := tenancy.InTenantTx(ctx, h.embeddingPool, tenantID, func(tx pgx.Tx) error {
		var state string
		if err := tx.QueryRow(ctx, `SELECT state FROM tenants WHERE id = $1`, tenantID).Scan(&state); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				bad = []problem.FieldError{invalid("/tenant_id", "unknown")}
				return nil
			}
			return err
		}
		if state != identity.TenantStateActive {
			bad = []problem.FieldError{invalid("/tenant_id", "unknown")}
		}
		return nil
	})
	return bad, err
}

// badGroupPath refuses an empty, "." or ".." segment, so no traversal request
// is ever sent to Keycloak.
func badGroupPath(p string) bool {
	for _, seg := range strings.Split(strings.TrimPrefix(p, "/"), "/") {
		if seg == "" || seg == "." || seg == ".." {
			return true
		}
	}
	return false
}
