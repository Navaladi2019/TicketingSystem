package auth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak/keycloaktest"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/auth"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/logging"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// oneTenantStore binds org-a to tenantA and has principalA for sub kc-a.
type oneTenantStore struct{}

func (oneTenantStore) Binding(_ context.Context, _, orgID string) (identity.Binding, error) {
	if orgID != "org-a" {
		return identity.Binding{}, identity.ErrNoBinding
	}
	return identity.Binding{TenantID: tenantA, TenantState: identity.TenantStateActive}, nil
}

func (oneTenantStore) Principal(_ context.Context, tenant uuid.UUID, subject string) (identity.PrincipalRecord, error) {
	if tenant != tenantA || subject != "kc-a" {
		return identity.PrincipalRecord{}, identity.ErrNoPrincipal
	}
	return identity.PrincipalRecord{ID: principalA, Kind: identity.PrincipalKindUser, Enabled: true, LinksKnown: true}, nil
}

// TestClientIDComesFromVerifiedAzp is TICK-811's acceptance criterion
// (ADR-007 D2): through the real adapter and middleware, Principal.ClientID
// is the signed token's azp, and headers that name a client do not change it.
func TestClientIDComesFromVerifiedAzp(t *testing.T) {
	t.Parallel()
	realm := keycloaktest.New(t)
	data, err := api.Files.ReadFile("errors.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := problem.LoadRegistry(data)
	if err != nil {
		t.Fatal(err)
	}
	log := logging.New(&syncBuffer{}, config.Log{Format: config.FormatJSON})
	a, err := auth.New(realm.Resolver(t, oneTenantStore{}), reg, log, sdkmetric.NewMeterProvider())
	if err != nil {
		t.Fatal(err)
	}
	h := a.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, _ := identity.FromContext(r.Context())
		w.Header().Set("X-Seen-Client", p.ClientID)
		w.WriteHeader(http.StatusNoContent)
	}))

	cases := []struct {
		name, azp string
		forged    http.Header
	}{
		{name: "embedding client", azp: "host-x"},
		{name: "forged X-Client-Id", azp: "host-x", forged: http.Header{"X-Client-Id": {"nava-web"}}},
		{name: "forged Nava-SDK", azp: "host-x", forged: http.Header{"Nava-Sdk": {"client=nava-web"}}},
		{name: "first party, forged host", azp: "nava-web", forged: http.Header{"X-Client-Id": {"host-x"}, "Nava-Sdk": {"host-x"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			tok := realm.Mint(t, keycloaktest.Token{Subject: "kc-a", Orgs: map[string]string{"tenant-a": "org-a"}, AuthorizedParty: c.azp})
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/me", nil)
			for k, v := range c.forged {
				req.Header[k] = v
			}
			req.Header.Set("Authorization", "Bearer "+tok)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusNoContent {
				t.Fatalf("status = %d, want 204: %s", rec.Code, rec.Body)
			}
			if got := rec.Header().Get("X-Seen-Client"); got != c.azp {
				t.Fatalf("Principal.ClientID = %q, want the token's azp %q", got, c.azp)
			}
		})
	}
}
