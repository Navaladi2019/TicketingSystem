//go:build integration

// TICK-1667 (ADR-023 D16, ADR-012-E7, AR-TICK-792-01): a script on a host
// application's page can read the signed-in admin's token. A connector change
// outlasts that token, so it is accepted only through a first-party client.

package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// covers: putAdapter 403
func TestAdapterPutThroughAHostApplicationIsRefused(t *testing.T) {
	for _, c := range []struct{ name, client, origin string }{
		{"browser", hostBrowser, gateOrigin},
		{"integration", hostIntegration, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newHostAPIEnv(t)
			p := e.tokens["admin-a"]
			p.ClientID = c.client
			e.tokens["admin-host"] = p
			call := func(method, path, token, ifMatch, body string) *httptest.ResponseRecorder {
				req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
				req.Header.Set("Authorization", "Bearer "+token)
				if method == http.MethodPut {
					req.Header.Set("Content-Type", "application/json")
					req.Header.Set("Idempotency-Key", uuid.NewString())
					req.Header.Set("If-Match", ifMatch)
				}
				if token == "admin-host" && c.origin != "" {
					req.Header.Set("Origin", c.origin)
				}
				rec := httptest.NewRecorder()
				e.h.ServeHTTP(rec, req)
				return rec
			}
			// Reading stays open.
			if rec := call(http.MethodGet, adPath, "admin-host", "", ""); rec.Code != http.StatusOK {
				t.Fatalf("GET = %d %s, want 200", rec.Code, rec.Body)
			}
			// The caller is refused before the body is read.
			if rec := call(http.MethodPut, adHook, "admin-host", `W/"0"`, `{"x":1}`); rec.Code != http.StatusForbidden {
				t.Errorf("PUT with an unknown member = %d %s, want 403", rec.Code, rec.Body)
			}
			rec := call(http.MethodPut, adHook, "admin-host", `W/"0"`, adOn)
			if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"forbidden"`) {
				t.Errorf("PUT = %d %s, want 403 forbidden", rec.Code, rec.Body)
			}
			if n := e.count(t, "SELECT (SELECT count(*) FROM tenant_adapter) + (SELECT count(*) FROM audit_log WHERE subject_type = 'tenant_adapter')"); n != 0 {
				t.Errorf("%d rows and audit entries written, want 0", n)
			}
			// The same person through a first-party client.
			if rec := call(http.MethodPut, adHook, "admin-a", `W/"0"`, adOn); rec.Code != http.StatusOK {
				t.Errorf("first-party PUT = %d %s, want 200", rec.Code, rec.Body)
			}
		})
	}
}
