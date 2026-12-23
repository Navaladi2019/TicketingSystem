package server_test

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// abandonSpy counts the cancels that reach the handler's Abandoner.
type abandonSpy struct{ calls atomic.Int32 }

func (s *abandonSpy) Abandon(context.Context, onboard.AbandonRequest) (int64, error) {
	s.calls.Add(1)
	return 2, nil
}

// anyKind resolves "kind-<k>" to a principal of tenant A of kind k, as if the
// resolver's own kind check (ADR-017 D1) had failed.
type anyKind struct{}

func (anyKind) Resolve(_ context.Context, raw string) (identity.Principal, error) {
	k, ok := strings.CutPrefix(raw, "kind-")
	if !ok {
		return identity.Principal{}, fmt.Errorf("%w: signature", identity.ErrInvalidToken)
	}
	return identity.Principal{TenantID: tenantA, PrincipalID: principalA, Kind: k}, nil
}

// S69 with S75 (ADR-017 D9, ADR-018 D11): no tenant principal of any kind, an
// outside user included, reaches the cancel, on nava-onboard or on a process
// that serves the tenant routes too, for its own tenant or another, however
// the path is spelled. The operator's own call shows the spy would see one.
func TestNoTenantPrincipalReachesTheCancel(t *testing.T) {
	t.Parallel()
	const body = `{"confirm_domain":"acme.test","reason_code":"other"}`
	for _, process := range []struct {
		name string
		opts []server.Option
	}{
		{"nava-onboard", []server.Option{server.OperatorOnly()}},
		{"all routes", nil},
	} {
		spy := &abandonSpy{}
		opts := append([]server.Option{server.WithOperator(stubOperators{}, &stubOnboarder{}), server.WithOperatorAbandon(spy)}, process.opts...)
		h, err := newTestHandler(slog.New(slog.DiscardHandler), newTripwireTelemetry(t), anyKind{}, stubPaths{}, opts...)
		if err != nil {
			t.Fatal(err)
		}
		send := func(token, path string) *httptest.ResponseRecorder {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", uuid.NewString())
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			return rec
		}
		plain := func(id uuid.UUID) string { return "/api/v1/operator/tenants/" + id.String() + "/abandon" }
		if rec := send("op-token", plain(tenantA)); rec.Code != http.StatusOK || spy.calls.Load() != 1 {
			t.Fatalf("%s: control: the operator's cancel = %d %s, %d calls", process.name, rec.Code, rec.Body, spy.calls.Load())
		}
		for _, id := range []uuid.UUID{tenantA, uuid.New()} {
			for _, kind := range []string{identity.PrincipalKindExternal, identity.PrincipalKindUser, identity.PrincipalKindIntegration, identity.PrincipalKindSystem, ""} {
				if rec := send("kind-"+kind, plain(id)); rec.Code != http.StatusForbidden {
					t.Errorf("%s: kind %q = %d %s, want 403", process.name, kind, rec.Code, rec.Body)
				}
				for _, path := range []string{
					"/api/v1/%6fperator/tenants/" + id.String() + "/abandon",
					"/api/v1/operator%2Ftenants/" + id.String() + "/abandon",
					"/api/v1//operator/tenants/" + id.String() + "/abandon",
					"/api/v1/me/../operator/tenants/" + id.String() + "/abandon",
					"/api/v1/OPERATOR/tenants/" + id.String() + "/abandon",
					plain(id) + "/",
					plain(id) + "?tenant=" + tenantA.String(),
				} {
					if rec := send("kind-"+kind, path); rec.Code < 300 {
						t.Errorf("%s: kind %q %s = %d, want a refusal", process.name, kind, path, rec.Code)
					}
				}
			}
		}
		if n := spy.calls.Load(); n != 1 {
			t.Errorf("%s: %d cancels ran, want only the operator's", process.name, n)
		}
	}
}
