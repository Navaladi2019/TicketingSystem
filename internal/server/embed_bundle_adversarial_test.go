package server_test

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/Navaladi2019/TicketingSystem/internal/embedbundle"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// TestEmbedBundleCannotTunnelPastAuthn is the TICK-837 security regression
// guard. /embed/v1/ is mounted ahead of authn, so it must be a dead end: no
// spelling of a path (traversal, encoded separators, case, double slashes) may
// reach an /api/v1 handler without the resolver being asked, and the only 200s
// it can give are the exact bundle bytes and the manifest.
func TestEmbedBundleCannotTunnelPastAuthn(t *testing.T) {
	t.Parallel()
	cfg, err := config.Load(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	tel, err := telemetry.New(t.Context(), cfg.Telemetry)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(t.Context()) })
	const js = "/*bundle*/"
	bundle, err := embedbundle.Handler(fstest.MapFS{"nava-records.1.0.0.js": {Data: []byte(js)}})
	if err != nil {
		t.Fatal(err)
	}
	spy := &spyResolver{}
	h, err := newTestHandler(slog.New(slog.DiscardHandler), tel, spy, stubPaths{}, server.WithEmbedBundle(bundle))
	if err != nil {
		t.Fatal(err)
	}
	manifest := func() string {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/embed/v1/manifest.json", nil))
		return rec.Body.String()
	}()

	for _, target := range []string{
		"/embed/v1/../api/v1/me",
		"/embed/v1/%2e%2e/api/v1/me",
		"/embed/v1/%2E%2E/%2E%2E/api/v1/me",
		"/embed/v1/..%2fapi%2fv1%2fme",
		"/embed/v1/..%2f..%2fapi/v1/me",
		"/embed/v1/%2fapi/v1/me",
		"/embed/v1//api/v1/me",
		"/embed/v1/./../../api/v1/me",
		"/embed/v1/nava-records.1.0.0.js/../../../api/v1/me",
		"/embed/v1/manifest.json%00/../../api/v1/me",
		"/embed%2fv1/../api/v1/me",
		"/EMBED/v1/../api/v1/me",
		"/embed/v1%2f..%2f..%2fapi/v1/me",
		"/api/v1/../embed/v1/manifest.json",
		"/api/v1/me/../../../embed/v1/manifest.json",
		"//embed/v1/manifest.json",
		"/embed/v1/manifest.json?x=/api/v1/me",
	} {
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodOptions} {
			req := httptest.NewRequestWithContext(t.Context(), method, target, nil)
			req.Header.Set("Authorization", "Bearer forged-tenant-b")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			body := rec.Body.String()
			if rec.Code/100 == 2 && body != "" && body != js && body != manifest {
				t.Errorf("%s %s = %d with a body that is neither the bundle nor the manifest: %.120q", method, target, rec.Code, body)
			}
			if rec.Header().Get("Access-Control-Allow-Credentials") != "" {
				t.Errorf("%s %s sent Access-Control-Allow-Credentials", method, target)
			}
			if loc := rec.Header().Get("Location"); loc != "" && (loc[0] != '/' || (len(loc) > 1 && (loc[1] == '/' || loc[1] == '\\'))) {
				t.Errorf("%s %s redirects off-origin to %q", method, target, loc)
			}
		}
	}

	// The API behind the mount still authenticates: a forged token on a real
	// route is asked of the resolver and refused.
	before := spy.calls.Load()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/me", nil)
	req.Header.Set("Authorization", "Bearer forged-tenant-b")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || spy.calls.Load() == before {
		t.Fatalf("GET /api/v1/me behind the mount = %d (resolver calls %d -> %d), want 401 through authn", rec.Code, before, spy.calls.Load())
	}
}

// TestEmbedBundleNotOnOperatorProcess: the operator-only process (nava-onboard)
// never serves the public bundle, even if the option is passed by mistake.
func TestEmbedBundleNotOnOperatorProcess(t *testing.T) {
	t.Parallel()
	bundle, err := embedbundle.Handler(fstest.MapFS{"nava-records.1.0.0.js": {Data: []byte("x")}})
	if err != nil {
		t.Fatal(err)
	}
	h := operatorHandler(t, server.WithOperator(stubOperators{}, &stubOnboarder{}), server.OperatorOnly(), server.WithEmbedBundle(bundle))
	for _, p := range []string{"/embed/v1/manifest.json", "/embed/v1/nava-records.1.0.0.js"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, p, nil))
		if rec.Code != http.StatusNotFound || rec.Header().Get("Access-Control-Allow-Origin") == "*" {
			t.Errorf("operator-only GET %s = %d (ACAO %q), want 404 without the bundle's CORS", p, rec.Code, rec.Header().Get("Access-Control-Allow-Origin"))
		}
	}
}

// TestEmbedBundleMountLeavesAPIPipelineUnchanged: mounting /embed/v1/ must not
// change how any other path is answered. Contract C2 (ADR-007 D3) puts CORS
// outermost and authn before anything else on /api/v1, so an unclean
// /api/v1 spelling answered 401 with CORS headers before the mount; a root
// http.ServeMux in front would instead answer an unauthenticated 307 with no
// CORS headers, i.e. a response on /api/v1 that skipped the pipeline.
func TestEmbedBundleMountLeavesAPIPipelineUnchanged(t *testing.T) {
	t.Parallel()
	cfg, err := config.Load(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	tel, err := telemetry.New(t.Context(), cfg.Telemetry)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(t.Context()) })
	bundle, err := embedbundle.Handler(fstest.MapFS{"nava-records.1.0.0.js": {Data: []byte("x")}})
	if err != nil {
		t.Fatal(err)
	}
	build := func(opts ...server.Option) http.Handler {
		h, err := newTestHandler(slog.New(slog.DiscardHandler), tel, &spyResolver{}, stubPaths{}, opts...)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	plain, mounted := build(), build(server.WithEmbedBundle(bundle))
	for _, target := range []string{
		"/api/v1//me", "/api/v1/./me", "/api/v1/x/../me", "/api/v1/me", "/api/v1/nope",
		"/embed%2fv1/manifest.json", "/embedx/v1/manifest.json", "/",
	} {
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodOptions} {
			do := func(h http.Handler) *httptest.ResponseRecorder {
				req := httptest.NewRequestWithContext(t.Context(), method, target, nil)
				req.Header.Set("Authorization", "Bearer forged-tenant-b")
				req.Header.Set("Origin", "https://host.example")
				if method == http.MethodOptions {
					req.Header.Set("Access-Control-Request-Method", http.MethodGet)
				}
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				return rec
			}
			want, got := do(plain), do(mounted)
			if got.Code != want.Code || got.Header().Get("Location") != want.Header().Get("Location") ||
				got.Header().Get("Access-Control-Allow-Origin") != want.Header().Get("Access-Control-Allow-Origin") {
				t.Errorf("%s %s with the bundle mounted = %d (Location %q, ACAO %q); without it = %d (Location %q, ACAO %q)",
					method, target, got.Code, got.Header().Get("Location"), got.Header().Get("Access-Control-Allow-Origin"),
					want.Code, want.Header().Get("Location"), want.Header().Get("Access-Control-Allow-Origin"))
			}
		}
	}
}
