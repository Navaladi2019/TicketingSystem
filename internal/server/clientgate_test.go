package server_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/clientgate"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/embedding"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// gateClients names the client of each token of the gate tests.
type gateClients map[string]string

func (g gateClients) Resolve(_ context.Context, raw string) (identity.Principal, error) {
	p, err := twoTenants{}.Resolve(context.Background(), strings.TrimSuffix(raw, "+"+g[raw]))
	if c, ok := g[raw]; ok && err == nil {
		p.ClientID = c
	}
	return p, err
}

type mapStore map[string]clientgate.Row

func (m mapStore) Lookup(_ context.Context, _ uuid.UUID, id string) (clientgate.Row, bool, error) {
	r, ok := m[id]
	return r, ok, nil
}

func gateHandler(t *testing.T, store clientgate.Store, lim *spyLimiter) http.Handler {
	t.Helper()
	tel, err := telemetry.New(t.Context(), config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(t.Context()) })
	h, err := server.NewHandler(slog.New(slog.DiscardHandler), tel, gateClients{"token-a": "host-app"}, stubPaths{},
		server.WithFirstPartyClients([]string{"nava-web"}), server.WithClientStore(store), server.WithLimiter(lim))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// A refused request draws no limiter token, carries the CORS headers, and the
// refusal holds on a GET, a POST and a PATCH.
func TestClientGateRefusalsDrawNoLimiterTokenAndCarryCORS(t *testing.T) {
	t.Parallel()
	active := clientgate.Row{State: embedding.StateEnabled, RegistryState: embedding.RegistryStateActive, AllowedOrigins: []string{corsOrigin}}
	disabled, retired := active, active
	disabled.State = embedding.StateDisabled
	retired.RegistryState = embedding.RegistryStateRetired
	ops := []struct{ method, path string }{
		{http.MethodGet, "/api/v1/me"},
		{http.MethodPost, "/api/v1/entity-types"},
		{http.MethodPatch, "/api/v1/records/ticket/" + uuid.NewString()},
	}
	for name, tc := range map[string]struct {
		store  mapStore
		origin string
		code   string
	}{
		"never enabled":       {mapStore{}, "", "client_not_enabled"},
		"disabled":            {mapStore{"host-app": disabled}, "", "client_not_enabled"},
		"retired":             {mapStore{"host-app": retired}, "", "client_not_enabled"},
		"unlisted origin":     {mapStore{"host-app": active}, "https://evil.example", "origin_not_allowed"},
		"origin, not enabled": {mapStore{}, corsOrigin, "client_not_enabled"},
	} {
		for _, op := range ops {
			lim := &spyLimiter{}
			lim.reset(true)
			h := gateHandler(t, tc.store, lim)
			req := httptest.NewRequestWithContext(t.Context(), op.method, op.path, strings.NewReader("{}"))
			req.Header.Set("Authorization", "Bearer token-a")
			req.Header.Set("Idempotency-Key", "k1")
			req.Header.Set("Content-Type", "application/json")
			origin := tc.origin
			if origin != "" {
				req.Header.Set("Origin", origin)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != 403 || !strings.Contains(rec.Body.String(), `"`+tc.code+`"`) {
				t.Errorf("%s %s %s: %d %s", name, op.method, op.path, rec.Code, rec.Body)
			}
			if n := len(lim.calls()); n != 0 {
				t.Errorf("%s %s: the limiter was asked %d times for a refused request", name, op.method, n)
			}
			if origin != "" && rec.Header().Get("Access-Control-Allow-Origin") != origin {
				t.Errorf("%s %s: 403 without the CORS headers: %v", name, op.method, rec.Header())
			}
		}
	}
}

// An enabled client with a listed Origin passes, and a first-party client is
// unaffected by what the store holds.
func TestClientGatePassesEnabledAndFirstParty(t *testing.T) {
	t.Parallel()
	active := clientgate.Row{State: embedding.StateEnabled, RegistryState: embedding.RegistryStateActive, AllowedOrigins: []string{corsOrigin}}
	lim := &spyLimiter{}
	lim.reset(true)
	h := gateHandler(t, mapStore{"host-app": active}, lim)
	for _, origin := range []string{corsOrigin, ""} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/me", nil)
		req.Header.Set("Authorization", "Bearer token-a")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Errorf("origin %q: %d %s", origin, rec.Code, rec.Body)
		}
	}
	if n := len(lim.calls()); n != 2 {
		t.Errorf("limiter asked %d times, want 2", n)
	}
	// First-party: no row anywhere.
	lim.reset(true)
	fp := gateClients{"token-a": "nava-web"}
	tel, err := telemetry.New(t.Context(), config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(t.Context()) })
	h2, err := server.NewHandler(slog.New(slog.DiscardHandler), tel, fp, stubPaths{},
		server.WithFirstPartyClients([]string{"nava-web"}), server.WithClientStore(mapStore{}), server.WithLimiter(lim))
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/me", nil)
	req.Header.Set("Authorization", "Bearer token-a")
	req.Header.Set("Origin", "https://anything.example")
	rec := httptest.NewRecorder()
	h2.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Errorf("first-party: %d %s", rec.Code, rec.Body)
	}
}

// A client with no first-party list and no database is refused: the default
// fails closed.
func TestClientGateWithoutAnyConfigurationRefuses(t *testing.T) {
	t.Parallel()
	tel, err := telemetry.New(t.Context(), config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(t.Context()) })
	h, err := server.NewHandler(slog.New(slog.DiscardHandler), tel, gateClients{"token-a": "nava-web"}, stubPaths{})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/me", nil)
	req.Header.Set("Authorization", "Bearer token-a")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Errorf("= %d %s", rec.Code, rec.Body)
	}
}
