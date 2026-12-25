package server_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

func getOperator(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer op-token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// deadListPool is a pool nothing listens behind: every transaction fails.
func deadListPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), "postgres://nava_tenant_list:x@127.0.0.1:1/nava?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestTenantListRoutesNotConfiguredAre501(t *testing.T) {
	h := operatorHandler(t, server.WithOperator(stubOperators{}, &stubOnboarder{}), server.OperatorOnly())
	for _, path := range []string{"/api/v1/operator/tenants", "/api/v1/operator/tenants/8f1d2c3b-0000-4000-8000-00000000000b"} {
		if rec := getOperator(t, h, path); rec.Code != http.StatusNotImplemented || code(t, rec) != "not_implemented" {
			t.Errorf("%s = %d %s", path, rec.Code, rec.Body)
		}
	}
}

func TestListTenantsRefusesBadQueryBeforeTheDatabase(t *testing.T) {
	h := operatorHandler(t, server.WithOperator(stubOperators{}, &stubOnboarder{}), server.OperatorOnly(), server.WithOperatorTenantList(deadListPool(t)))
	for _, q := range []string{"limit=0", "limit=201", "limit=x", "state=deleted", "domain=a%00b", "domain=%ff", "after=zzz"} {
		if rec := getOperator(t, h, "/api/v1/operator/tenants?"+q); rec.Code != http.StatusBadRequest || code(t, rec) != "validation_failed" {
			t.Errorf("%s = %d %s", q, rec.Code, rec.Body)
		}
	}
	if rec := getOperator(t, h, "/api/v1/operator/tenants/not-a-uuid"); rec.Code != http.StatusBadRequest {
		t.Errorf("bad id = %d", rec.Code)
	}
}

// A database that cannot be reached is 500 with no cause, and the call is
// still logged once with the operator and the outcome.
func TestTenantListDatabaseDownIs500AndLogged(t *testing.T) {
	var buf bytes.Buffer
	tel, err := telemetry.New(t.Context(), config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(t.Context()) })
	h, err := newTestHandler(slog.New(slog.NewTextHandler(&buf, nil)), tel, stubResolver{}, stubPaths{},
		server.WithOperator(stubOperators{}, &stubOnboarder{}), server.OperatorOnly(), server.WithOperatorTenantList(deadListPool(t)))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/v1/operator/tenants?domain=Secret.Example", "/api/v1/operator/tenants/8f1d2c3b-0000-4000-8000-00000000000b"} {
		rec := getOperator(t, h, path)
		if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "127.0.0.1") {
			t.Errorf("%s = %d %s", path, rec.Code, rec.Body)
		}
	}
	logs := buf.String()
	if strings.Count(logs, "outcome=error") != 2 || strings.Contains(strings.ToLower(logs), "secret.example") {
		t.Errorf("logs: %s", logs)
	}
}
