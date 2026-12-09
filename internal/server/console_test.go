package server_test

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Navaladi2019/TicketingSystem/internal/consolebundle"
	"github.com/Navaladi2019/TicketingSystem/internal/embedbundle"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// TestConsoleMountNeverShadowsTheAPI is TICK-1376: the console answers "/" and
// client routes, and /api/, /embed/, /healthz, /readyz and /metrics keep the
// answer they have without it (never index.html, never the console's headers).
func TestConsoleMountNeverShadowsTheAPI(t *testing.T) {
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
	console, err := consolebundle.Handler(fstest.MapFS{
		"index.html": {Data: []byte(`<meta property="csp-nonce"><p>SHELL</p>`)},
	}, consolebundle.Config{Issuer: "https://id.example.test/realms/nava"})
	if err != nil {
		t.Fatal(err)
	}
	embed, err := embedbundle.Handler(fstest.MapFS{"nava-records.1.0.0.js": {Data: []byte("x")}})
	if err != nil {
		t.Fatal(err)
	}
	h, err := newTestHandler(slog.New(slog.DiscardHandler), tel, &spyResolver{}, stubPaths{},
		server.WithEmbedBundle(embed), server.WithConsole(console))
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		return rec
	}
	for _, p := range []string{"/", "/tickets/42", "/console/config.json"} {
		rec := get(p)
		if rec.Code != 200 || rec.Header().Get("Content-Security-Policy") == "" {
			t.Errorf("GET %s = %d, CSP %q", p, rec.Code, rec.Header().Get("Content-Security-Policy"))
		}
	}
	if !strings.Contains(get("/tickets/42").Body.String(), "SHELL") {
		t.Error("client route did not fall back to index.html")
	}
	// Each reserved prefix keeps its own answer.
	if rec := get("/embed/v1/nava-records.1.0.0.js"); rec.Code != 200 || rec.Header().Get("Content-Security-Policy") != "" {
		t.Errorf("/embed/ = %d, CSP %q", rec.Code, rec.Header().Get("Content-Security-Policy"))
	}
	if rec := get("/api/v1/me"); rec.Code != 401 {
		t.Errorf("/api/v1/me = %d, want 401", rec.Code)
	}
	for _, p := range []string{"/api/v1/unknown", "/api/", "/healthz", "/readyz", "/metrics", "/embed/v1/nope.js", "/%61pi/v1/unknown"} {
		rec := get(p)
		if rec.Code == 200 || strings.Contains(rec.Body.String(), "SHELL") {
			t.Errorf("GET %s = %d %q: the console shadowed it", p, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Content-Security-Policy") != "" {
			t.Errorf("GET %s carries the console's CSP", p)
		}
	}
}
