package server_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

const corsOrigin = "https://host.example"

func corsHandler(t *testing.T, res *countingResolver, opts ...server.Option) http.Handler {
	t.Helper()
	tel, err := telemetry.New(t.Context(), config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(t.Context()) })
	opts = append([]server.Option{server.WithOperator(stubOperators{}, &stubOnboarder{})}, opts...)
	h, err := server.NewHandler(slog.New(slog.DiscardHandler), tel, res, stubPaths{}, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

type countingResolver struct{ calls atomic.Int64 }

func (c *countingResolver) Resolve(ctx context.Context, raw string) (identity.Principal, error) {
	c.calls.Add(1)
	return twoTenants{}.Resolve(ctx, raw)
}

func TestCORSHeadersOnEveryStatus(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, method, path, token string
		body                      string
		want                      int
		burst                     int
		prime                     int
	}{
		{"200", "GET", "/api/v1/me", "token-a", "", 200, 0, 0},
		{"400", "GET", "/api/v1/entity-types?limit=abc", "token-a", "", 400, 0, 0},
		{"401", "GET", "/api/v1/me", "", "", 401, 0, 0},
		{"403", "GET", "/api/v1/operator/tenants/x/limits", "token-a", "", 403, 0, 0},
		{"404", "GET", "/api/v1/nope", "token-a", "", 404, 0, 0},
		{"405", "DELETE", "/api/v1/me", "token-a", "", 405, 0, 0},
		{"429", "GET", "/api/v1/me", "token-a", "", 429, 1, 1},
		{"501", "POST", "/api/v1/entity-types", "token-a", `{}`, 501, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var opts []server.Option
			if tc.burst > 0 {
				opts = append(opts, server.WithRateLimit(config.RateLimit{Rate: 0.001, Burst: tc.burst}))
			}
			h := corsHandler(t, &countingResolver{}, opts...)
			do := func() *httptest.ResponseRecorder {
				req := httptest.NewRequestWithContext(t.Context(), tc.method, tc.path, strings.NewReader(tc.body))
				req.Header.Set("Origin", corsOrigin)
				req.Header.Set("Content-Type", "application/json")
				if tc.token != "" {
					req.Header.Set("Authorization", "Bearer "+tc.token)
				}
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				return rec
			}
			for range tc.prime {
				do()
			}
			rec := do()
			if rec.Code != tc.want {
				t.Fatalf("status %d, want %d: %s", rec.Code, tc.want, rec.Body)
			}
			hd := rec.Header()
			if hd.Get("Access-Control-Allow-Origin") != corsOrigin ||
				hd.Get("Access-Control-Expose-Headers") != "ETag, Location, Retry-After" ||
				!strings.Contains(strings.Join(hd.Values("Vary"), ","), "Origin") {
				t.Errorf("D3 headers missing: %v", hd)
			}
			if _, ok := hd["Access-Control-Allow-Credentials"]; ok {
				t.Error("Allow-Credentials set")
			}
		})
	}
}

func TestCORSPreflightSkipsAuthn(t *testing.T) {
	t.Parallel()
	res := &countingResolver{}
	h := corsHandler(t, res)
	for _, path := range []string{"/api/v1/me", "/api/v1/entity-types", "/api/v1/operator/tenants"} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodOptions, path, nil)
		req.Header.Set("Origin", corsOrigin)
		req.Header.Set("Access-Control-Request-Method", "POST")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNoContent || rec.Header().Get("Access-Control-Max-Age") != "7200" {
			t.Errorf("%s: %d %v", path, rec.Code, rec.Header())
		}
	}
	if n := res.calls.Load(); n != 0 {
		t.Errorf("authn called %d times by preflights", n)
	}
}

func TestNoOriginNoCORSHeaders(t *testing.T) {
	t.Parallel()
	h := corsHandler(t, &countingResolver{})
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/me", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	for k := range rec.Header() {
		if strings.HasPrefix(k, "Access-Control-") {
			t.Errorf("unexpected %s without Origin", k)
		}
	}
}
