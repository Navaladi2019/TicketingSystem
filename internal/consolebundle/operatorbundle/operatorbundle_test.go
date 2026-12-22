package operatorbundle_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/consolebundle/operatorbundle"
)

const issuer = "https://id.example.test/realms/nava-operators"

func get(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	h, err := operatorbundle.Handler(issuer, "b1")
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, nil))
	return rec
}

func TestServesThePlaceholderWithTheExactCSP(t *testing.T) {
	t.Parallel()
	const csp = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; " +
		"connect-src 'self' https://id.example.test; form-action 'self' https://id.example.test; " +
		"frame-ancestors 'none'; base-uri 'none'; object-src 'none'"
	for _, path := range []string{"/", "/tenants/42"} {
		rec := get(t, path)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Nava Operator") {
			t.Errorf("%s: %d %q", path, rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Content-Security-Policy"); got != csp {
			t.Errorf("%s: CSP = %q", path, got)
		}
	}
}

func TestConfig(t *testing.T) {
	t.Parallel()
	rec := get(t, "/operator-console/config.json")
	want := `{"issuer":"` + issuer + `","client_id":"nava-operator-web","build_id":"b1"}`
	if rec.Code != 200 || rec.Body.String() != want {
		t.Errorf("config: %d %q, want %q", rec.Code, rec.Body.String(), want)
	}
}

func TestBadIssuerIsRefused(t *testing.T) {
	t.Parallel()
	if _, err := operatorbundle.Handler("nope", ""); err == nil {
		t.Error("Handler accepted a bad issuer")
	}
}
