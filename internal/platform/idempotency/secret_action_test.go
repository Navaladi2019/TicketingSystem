package idempotency_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/metric/noop"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/apihttp"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// A secret route with a verb ({id}:rotate) is registered as the contract
// spells it, which is what TestEverySecretRouteIsRegistered demands. Without a
// pepper it must be 422 secret_store_not_available like any other secret route.
// The pool is unreachable: a request that gets past the check is a 500.
func TestSecretRouteWithAVerbIsProtected(t *testing.T) {
	t.Parallel()
	data, err := api.Files.ReadFile("errors.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := problem.LoadRegistry(data)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(t.Context(), "postgres://nobody@127.0.0.1:1/none")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	for pattern, path := range map[string]string{
		"POST /api/v1/things":             "/api/v1/things",
		"POST /api/v1/things/{id}:rotate": "/api/v1/things/7:rotate",
	} {
		mw, err := idempotency.New(pool, reg, slog.New(slog.DiscardHandler), noop.NewMeterProvider())
		if err != nil {
			t.Fatal(err)
		}
		mw.SecretRoutes(pattern)
		mux := http.NewServeMux()
		apihttp.NewActionMux(mux, reg).HandleFunc(pattern, func(http.ResponseWriter, *http.Request) {})
		req := httptest.NewRequestWithContext(identity.NewContext(t.Context(), identity.Principal{TenantID: uuid.New(), PrincipalID: uuid.New()}),
			http.MethodPost, path, strings.NewReader(`{}`))
		req.Header.Set(idempotency.Header, "k")
		_, req.Pattern = mux.Handler(req) // as internal/server/api.go does
		rec := httptest.NewRecorder()
		mw.Handler(mux).ServeHTTP(rec, req)
		body, _ := io.ReadAll(rec.Body)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(string(body), "secret_store_not_available") {
			t.Errorf("%s (runtime pattern %q) = %d %s, want 422 secret_store_not_available", pattern, req.Pattern, rec.Code, body)
		}
	}
}
