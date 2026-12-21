package main

// CI-11, server part (ADR-016 D11).

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
)

const opIssuer = "https://id.example.test/realms/nava-operators"

func serveWeb(t *testing.T, operators []config.OperatorEntry) (http.Handler, error) {
	t.Helper()
	tel, err := telemetry.New(t.Context(), config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	api := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	return withOperatorWeb(slog.New(slog.DiscardHandler), tel, api, operators, "b1")
}

func TestOperatorWebSharesTheListenerWithTheAPI(t *testing.T) {
	h, err := serveWeb(t, []config.OperatorEntry{{Issuer: opIssuer, Subject: "a"}, {Issuer: opIssuer, Subject: "b"}})
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		return rec
	}
	for _, path := range []string{"/", "/tenants", "/operator-console/config.json"} {
		rec := get(path)
		if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Security-Policy"), "connect-src 'self' https://id.example.test;") {
			t.Errorf("%s: %d %v", path, rec.Code, rec.Header())
		}
	}
	// Every API, widget, health and metrics path stays with the API handler,
	// encoded forms included.
	for _, path := range []string{"/api/v1/operator/tenants", "/api/v1/me", "/api%2Fv1/me", "/embed/v1/x.js", "/metrics"} {
		if rec := get(path); rec.Code != http.StatusTeapot {
			t.Errorf("%s: %d, want the API handler", path, rec.Code)
		}
	}
}

func TestOperatorWebNeedsOneIssuer(t *testing.T) {
	for name, ops := range map[string][]config.OperatorEntry{
		"none": nil,
		"two":  {{Issuer: opIssuer, Subject: "a"}, {Issuer: "https://other.test/realms/x", Subject: "b"}},
		"bad":  {{Issuer: "https://bad_host/realms/x", Subject: "a"}},
	} {
		if _, err := serveWeb(t, ops); err == nil {
			t.Errorf("%s: err = nil", name)
		}
	}
}

// nava-core, which parses every tenant's input, does not carry the app.
func TestOnlyNavaOnboardEmbedsTheOperatorWeb(t *testing.T) {
	const pkg = "github.com/Navaladi2019/TicketingSystem/internal/consolebundle/operatorbundle"
	for cmd, want := range map[string]bool{"../nava-onboard": true, "../nava-core": false} {
		out, err := exec.CommandContext(t.Context(), "go", "list", "-deps", cmd).Output()
		if err != nil {
			t.Fatalf("go list %s: %v", cmd, err)
		}
		if got := strings.Contains(string(out), pkg+"\n"); got != want {
			t.Errorf("%s imports the operator web = %v, want %v", cmd, got, want)
		}
	}
}
