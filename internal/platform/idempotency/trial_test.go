package idempotency_test

import (
	"context"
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
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// A trial run (PassTrials) needs a well-formed key and stores nothing: the
// pool here is never dialled, so any claim would fail the request with 500.
func TestPassTrialsStoresNoKey(t *testing.T) {
	t.Parallel()
	pool, err := pgxpool.New(t.Context(), "postgres://nobody@127.0.0.1:1/none")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	data, err := api.Files.ReadFile("errors.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := problem.LoadRegistry(data)
	if err != nil {
		t.Fatal(err)
	}
	mw, err := idempotency.New(pool, reg, slog.New(slog.DiscardHandler), noop.NewMeterProvider())
	if err != nil {
		t.Fatal(err)
	}
	const pattern = "POST /trial"
	mw.PassTrials(pattern, func(r *http.Request) bool { return r.URL.Query().Get("dry_run") == "true" })
	var runs int
	mux := http.NewServeMux()
	mux.Handle(pattern, mw.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		runs++
		b, _ := io.ReadAll(r.Body)
		if string(b) != `{"a":1}` {
			t.Errorf("the handler read body %q", b)
		}
		w.WriteHeader(http.StatusOK)
	})))
	send := func(url, key string) int {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, url, strings.NewReader(`{"a":1}`))
		if key != "" {
			req.Header.Set(idempotency.Header, key)
		}
		req = req.WithContext(identity.NewContext(req.Context(), identity.Principal{TenantID: uuid.New(), PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}
	for range 2 { // the same key again simply runs again
		if got := send("/trial?dry_run=true", "k1"); got != http.StatusOK {
			t.Fatalf("trial run: status %d, want 200", got)
		}
	}
	if runs != 2 {
		t.Fatalf("the handler ran %d times, want 2", runs)
	}
	if got := send("/trial?dry_run=true", ""); got != http.StatusBadRequest {
		t.Fatalf("trial run without a key: status %d, want 400", got)
	}
	if runs != 2 {
		t.Fatalf("a trial run without a key reached the handler")
	}
	if got := send("/trial", "k1"); got != http.StatusInternalServerError {
		t.Fatalf("a real run must claim its key (the pool is away): status %d, want 500", got)
	}
}
