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

// TestEmbedV2CannotTunnelPastAuthn (TICK-1408): /embed/v2/ is mounted ahead of
// authn like v1, so it serves the exact v2 files without asking the resolver and
// nothing else: no spelling of a path reaches an /api/v1 handler through it.
func TestEmbedV2CannotTunnelPastAuthn(t *testing.T) {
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
	const js = "/*v2*/"
	bundle, err := embedbundle.Handler(fstest.MapFS{"nava-widget.2.0.0.js": {Data: []byte(js)}, "secret.txt": {Data: []byte("s")}})
	if err != nil {
		t.Fatal(err)
	}
	spy := &spyResolver{}
	h, err := newTestHandler(slog.New(slog.DiscardHandler), tel, spy, stubPaths{}, server.WithEmbedBundle(bundle))
	if err != nil {
		t.Fatal(err)
	}
	do := func(method, target string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), method, target, nil)
		req.Header.Set("Authorization", "Bearer forged-tenant-b")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	file, manifest := do(http.MethodGet, "/embed/v2/nava-widget.2.0.0.js"), do(http.MethodGet, "/embed/v2/manifest.json")
	if file.Code != http.StatusOK || file.Body.String() != js || file.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("v2 file = %d %q %v", file.Code, file.Body.String(), file.Header())
	}
	if manifest.Code != http.StatusOK || spy.calls.Load() != 0 {
		t.Fatalf("v2 manifest = %d, resolver calls = %d; want 200 and 0", manifest.Code, spy.calls.Load())
	}
	for _, target := range []string{
		"/embed/v2/../api/v1/me", "/embed/v2/%2e%2e/%2e%2e/api/v1/me", "/embed/v2/..%2f..%2fapi/v1/me",
		"/embed/v2//api/v1/me", "/embed/v2/nava-widget.2.0.0.js/../../../api/v1/me", "/embed/v2/manifest.json%00/../../api/v1/me",
		"/embed/v2/secret.txt", "/embed/v2/%2e%2e/v1/secret.txt", "/embed/v2/",
		"/embed%2fv2/../../api/v1/me", "/EMBED/v2/../../api/v1/me", "/api/v1/../../embed/v2/manifest.json",
	} {
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodOptions} {
			rec := do(method, target)
			if body := rec.Body.String(); rec.Code/100 == 2 && body != "" && body != js && body != manifest.Body.String() {
				t.Errorf("%s %s = %d with a body that is neither the module nor the manifest: %.120q", method, target, rec.Code, body)
			}
			if rec.Header().Get("Access-Control-Allow-Credentials") != "" {
				t.Errorf("%s %s sent Access-Control-Allow-Credentials", method, target)
			}
		}
	}
	for _, p := range []string{"/embed/v2/manifest.json", "/embed/v2/nava-widget.2.0.0.js"} {
		op := operatorHandler(t, server.WithOperator(stubOperators{}, &stubOnboarder{}), server.OperatorOnly(), server.WithEmbedBundle(bundle))
		rec := httptest.NewRecorder()
		op.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, p, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("operator-only GET %s = %d, want 404", p, rec.Code)
		}
	}
}
