package server_test

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"testing/fstest"

	"github.com/Navaladi2019/TicketingSystem/internal/consolebundle"
	"github.com/Navaladi2019/TicketingSystem/internal/embedbundle"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/httpobs"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// TICK-1527: every status under /api/ carries Cache-Control: no-store.
func TestNoStoreEveryAPIStatus(t *testing.T) {
	t.Parallel()
	for _, code := range []int{200, 401, 403, 404, 412, 422, 429, 500} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			t.Parallel()
			h := server.NoStoreAPI(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/records", nil))
			if rec.Code != code || rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("status %d Cache-Control %q", rec.Code, rec.Header().Get("Cache-Control"))
			}
		})
	}
}

// A handler panic becomes a 500 that still says no-store.
func TestNoStoreSurvivesPanic500(t *testing.T) {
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
	h := httpobs.Middleware(slog.New(slog.DiscardHandler), tel, server.NoStoreAPI(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/records", nil))
	if rec.Code != 500 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d Cache-Control %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
}

// Real routes: the 401 from authn, the router's 404, and a path the router
// would clean, all carry no-store; the static bundles keep their own policy.
func TestNoStoreRealHandlerAndStatics(t *testing.T) {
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
	console, err := consolebundle.Handler(fstest.MapFS{"index.html": {Data: []byte("<meta property=\"csp-nonce\"><p>SHELL</p>")}}, consolebundle.Config{Issuer: "https://id.example.test/realms/nava"})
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
	for _, p := range []string{"/api/v1/me", "/api/v1/nope", "/api/v1//me", "/api/nope"} {
		rec := get(p)
		if rec.Code < 400 || rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: status %d Cache-Control %q", p, rec.Code, rec.Header().Get("Cache-Control"))
		}
	}
	if cc := get("/embed/v1/nava-records.1.0.0.js").Header().Get("Cache-Control"); cc == "" || cc == "no-store" {
		t.Errorf("embed Cache-Control %q", cc)
	}
	if cc := get("/").Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("console Cache-Control %q", cc)
	}
}
