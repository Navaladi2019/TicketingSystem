package server_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/portalsession"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/portalcookie"
	"github.com/Navaladi2019/TicketingSystem/internal/portalhost"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// A request on a portal address shows its route in the access log, the span and
// the metrics, as on a staff address (TICK-1535). With no cookie it is refused
// before any query, so the database is never reached.
func TestPortalRequestsShowTheirRoute(t *testing.T) {
	t.Parallel()
	key, err := portalcookie.ParseKey(base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32))))
	if err != nil {
		t.Fatal(err)
	}
	pool := lazyPool(t)
	const route = "/api/v1/records/{entity}"
	for name, host := range map[string]string{"portal address": "acme.portal.test", "staff address": "nava.test"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			spans := tracetest.NewInMemoryExporter()
			tel, err := telemetry.New(t.Context(), config.Telemetry{}, telemetry.WithSpanExporter(spans))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = tel.Shutdown(t.Context()) })
			var logs bytes.Buffer
			h, err := newTestHandler(slog.New(slog.NewJSONHandler(&logs, nil)), tel, &spyResolver{}, stubPaths{},
				server.WithPool(pool), server.WithAllocatorPool(pool), server.WithPortal(portalsession.Config{Key: key, Rules: portalhost.Rules{
					Domain: "portal.test", TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
				}}))
			if err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/records/ticket", nil)
			r.Host, r.RemoteAddr = host, "10.0.0.1:4000"
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d %s, want 401", w.Code, w.Body)
			}

			lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
			var access struct{ Msg, Route string }
			if err := json.Unmarshal([]byte(lines[len(lines)-1]), &access); err != nil || access.Msg != "http request" {
				t.Fatalf("last log line = %s, %v, want the access line", lines[len(lines)-1], err)
			}
			if access.Route != "GET "+route {
				t.Errorf("access log route = %q, want %q", access.Route, "GET "+route)
			}
			ended := spans.GetSpans()
			if len(ended) != 1 {
				t.Fatalf("%d spans, want 1", len(ended))
			}
			got := ""
			for _, a := range ended[0].Attributes {
				if a.Key == "http.route" {
					got = a.Value.AsString()
				}
			}
			if got != route || !strings.Contains(ended[0].Name, route) {
				t.Errorf("span %q has http.route %q, want %s in both", ended[0].Name, got, route)
			}
			m := httptest.NewRecorder()
			promhttp.HandlerFor(tel.Registry, promhttp.HandlerOpts{}).ServeHTTP(m, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
			if !strings.Contains(m.Body.String(), `http_route="`+route+`"`) {
				t.Errorf("no HTTP metric has the route %s", route)
			}
		})
	}
}
