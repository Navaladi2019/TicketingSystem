package server_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"github.com/Navaladi2019/TicketingSystem/internal/embedbundle"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

type spyResolver struct{ calls atomic.Int32 }

func (s *spyResolver) Resolve(context.Context, string) (identity.Principal, error) {
	s.calls.Add(1)
	return identity.Principal{}, identity.ErrInvalidToken
}

// TestEmbedBundleOutsideAPIAndNeverAuthenticates is TICK-837: /embed/v1 is
// served without a token, and no request to it reaches the identity resolver.
func TestEmbedBundleOutsideAPIAndNeverAuthenticates(t *testing.T) {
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
	spy := &spyResolver{}
	h, err := newTestHandler(slog.New(slog.DiscardHandler), tel, spy, stubPaths{}, server.WithEmbedBundle(bundle))
	if err != nil {
		t.Fatal(err)
	}
	get := func(path, auth string) int {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for _, p := range []string{"/embed/v1/nava-records.1.0.0.js", "/embed/v1/manifest.json"} {
		if c := get(p, ""); c != 200 {
			t.Errorf("GET %s = %d, want 200", p, c)
		}
		if c := get(p, "Bearer garbage"); c != 200 {
			t.Errorf("GET %s with a bad token = %d, want 200", p, c)
		}
	}
	if c := get("/embed/v1/nope.js", "Bearer garbage"); c != 404 {
		t.Errorf("unknown = %d, want 404", c)
	}
	if n := spy.calls.Load(); n != 0 {
		t.Fatalf("resolver called %d times for /embed/v1", n)
	}
	// Control: the spy does see /api/v1 traffic, so the zero above means something.
	if c := get("/api/v1/me", "Bearer garbage"); c != 401 || spy.calls.Load() == 0 {
		t.Errorf("control /api/v1/me = %d, resolver calls %d", c, spy.calls.Load())
	}
}

func TestEmbedBundleAbsentIs404(t *testing.T) {
	t.Parallel()
	public, _, _ := newServers(t)
	if code, _, _ := request(t, http.MethodGet, public.URL+"/embed/v1/manifest.json", ""); code != http.StatusNotFound {
		t.Errorf("without WithEmbedBundle = %d, want 404", code)
	}
}

// TestEmbedBundleAccessLogRoutes: the access log names the bundle route, and an
// unknown path stays "unmatched", not the mount's own pattern.
func TestEmbedBundleAccessLogRoutes(t *testing.T) {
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
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	h, err := newTestHandler(log, tel, stubResolver{}, stubPaths{}, server.WithEmbedBundle(bundle))
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"/embed/v1/nava-records.1.0.0.js": "route=/embed/v1/",
		"/nope":                           "route=unmatched",
	} {
		buf.Reset()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		if line := buf.String(); !strings.Contains(line, want) {
			t.Errorf("GET %s: access log %q lacks %s", path, line, want)
		}
	}
}
