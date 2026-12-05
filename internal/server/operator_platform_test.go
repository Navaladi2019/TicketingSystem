package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// PA-6 (TICK-1267, ADR-004-A3 A3-8): no tenant token is ever served on
// /api/v1/operator/*, the only routes behind which nava-onboard holds the
// nava_onboard pool that can reach platform_audit_log. Every operator path,
// including the registry route TICK-814 adds and one that does not exist,
// is refused before any handler runs: a tenant token whose tenant resolves
// is 403 forbidden (the TICK-298 boundary and the OpenAPI contract), one
// whose tenant does not resolve, or any other non-operator token, is 401.
func TestTick1267PA6TenantTokenNeverReachesOperatorRoutes(t *testing.T) {
	ob := &stubOnboarder{}
	tenant := "11111111-1111-1111-1111-111111111111"
	routes := []struct{ method, path string }{
		{http.MethodPost, "/api/v1/operator/tenants"},
		{http.MethodPut, "/api/v1/operator/tenants/" + tenant + "/limits"},
		{http.MethodGet, "/api/v1/operator/tenants/" + tenant + "/entity-types/t/fields/f"},
		{http.MethodPost, "/api/v1/operator/tenants/" + tenant + "/entity-types/t/fields/f/promote"},
		{http.MethodPost, "/api/v1/operator/tenants/" + tenant + "/entity-types/t/fields/f/demote"},
		{http.MethodPost, "/api/v1/operator/embedding-clients"},
		{http.MethodGet, "/api/v1/operator/platform-audit"},
	}
	for name, h := range map[string]http.Handler{
		"nava-core":    operatorHandler(t, server.WithOperator(stubOperators{}, ob)),
		"nava-onboard": operatorHandler(t, server.WithOperator(stubOperators{}, ob), server.OperatorOnly()),
	} {
		for _, rt := range routes {
			for _, c := range []struct {
				token  string
				status int
				code   string
			}{
				{"token-a", http.StatusForbidden, "forbidden"},
				{"token-unresolved", http.StatusUnauthorized, "invalid_token"},
				{"not-a-token", http.StatusUnauthorized, "invalid_token"},
			} {
				req := httptest.NewRequestWithContext(t.Context(), rt.method, rt.path, strings.NewReader(onboardBody))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Idempotency-Key", "k1")
				req.Header.Set("Authorization", "Bearer "+c.token)
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				if rec.Code != c.status || code(t, rec) != c.code {
					t.Errorf("%s %s %s with %s: %d %q, want %d %s: %s", name, rt.method, rt.path, c.token, rec.Code, code(t, rec), c.status, c.code, rec.Body)
				}
			}
		}
	}
	if ob.gotKey != "" {
		t.Errorf("the onboarder ran for a non-operator token (key %q)", ob.gotKey)
	}
}
