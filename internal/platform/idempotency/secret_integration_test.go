//go:build integration

// Routes whose request or response holds a secret (SecretRoutes, ADR-023 D7),
// CI-K4: the secret is in no column of idempotency_keys.

package idempotency_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/metric/noop"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

const (
	marker      = "MARKER-one-time-secret"
	secretPath  = "/api/v1/secret-things"
	secretBody  = `{"client_secret":"` + marker + `"}`
	safeBody    = `{"client_secret":null}`
	secretInput = `{"name":"a","api_key":"` + marker + `"}`
)

func testPepper() []byte { return bytes.Repeat([]byte("p"), 32) }

// secretRoute is a registered route that answers status with the marker in its
// body and its Location header.
type secretRoute struct {
	status  int
	safe    bool   // the handler passes safeBody to CompleteInTx
	claimTx bool   // the route claims its key in the handler's transaction
	pepper  []byte // nil: SetPepper is not called
}

// handler returns the route behind the middleware and its run counter.
func (s secretRoute) handler(t *testing.T, e env) (http.Handler, *int) {
	t.Helper()
	data, err := api.Files.ReadFile("errors.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := problem.LoadRegistry(data)
	if err != nil {
		t.Fatal(err)
	}
	mw, err := idempotency.New(e.app, reg, slog.New(slog.DiscardHandler), noop.NewMeterProvider())
	if err != nil {
		t.Fatal(err)
	}
	const pattern = http.MethodPost + " " + secretPath
	mw.SecretRoutes(pattern)
	if s.claimTx {
		mw.ClaimInTx(pattern)
	}
	if s.pepper != nil {
		if err := mw.SetPepper(s.pepper); err != nil {
			t.Fatal(err)
		}
	}
	runs := new(int)
	mux := http.NewServeMux()
	mux.Handle(pattern, mw.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*runs++
		p, _ := identity.FromContext(r.Context())
		err := tenancy.InTenantTx(r.Context(), e.app, p.TenantID, func(tx pgx.Tx) error {
			b := &pgx.Batch{}
			if err := idempotency.QueueHold(r.Context(), tx, b); err != nil {
				return err
			}
			if err := idempotency.ResolveClaim(r.Context(), tx, tx.SendBatch(r.Context(), b).Close()); err != nil {
				return err
			}
			if !s.safe {
				return nil
			}
			return idempotency.CompleteInTx(r.Context(), tx, func(w http.ResponseWriter) error {
				w.WriteHeader(s.status)
				_, err := w.Write([]byte(safeBody))
				return err
			})
		})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Location", secretPath+"/"+marker)
		w.WriteHeader(s.status)
		_, _ = w.Write([]byte(secretBody))
	})))
	return mux, runs
}

func sendSecret(h http.Handler, p identity.Principal, key, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(identity.NewContext(context.Background(), p), http.MethodPost, secretPath, strings.NewReader(body))
	req.Header.Set(idempotency.Header, key)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

type storedRow struct {
	hash, body, headers []byte
	state               string
	status              *int16
}

func readRow(t *testing.T, e env, p identity.Principal, key string) storedRow {
	t.Helper()
	var r storedRow
	if err := e.super.QueryRow(context.Background(), `SELECT request_hash, state, response_status, response_body, response_headers::text::bytea
		FROM idempotency_keys WHERE tenant_id = $1 AND principal_id = $2 AND key = $3`, p.TenantID, p.PrincipalID, key).
		Scan(&r.hash, &r.state, &r.status, &r.body, &r.headers); err != nil {
		t.Fatal(err)
	}
	return r
}

// wantNoMarker fails if any column of any row holds the marker, as text or as
// bytes (a bytea prints as hex).
func wantNoMarker(t *testing.T, e env) {
	t.Helper()
	if n := countRows(t, e.super, `SELECT count(*) FROM idempotency_keys k
		WHERE strpos(k::text, $1) > 0 OR strpos(k::text, encode(convert_to($1, 'UTF8'), 'hex')) > 0`, marker); n != 0 {
		t.Errorf("%d rows of idempotency_keys hold the secret, want 0", n)
	}
}

// Without a safe body, the row holds the status and nothing else of the
// response, a refusal's too. The first caller gets the real response, and a
// replay the status with an empty body.
func TestSecretRouteWithoutSafeBodyStoresOnlyTheStatus(t *testing.T) {
	e := migrated(t)
	for _, status := range []int{http.StatusCreated, http.StatusUnprocessableEntity} {
		h, runs := secretRoute{status: status, pepper: testPepper()}.handler(t, e)
		p := principal()
		first := sendSecret(h, p, "k", secretInput)
		if first.Code != status || first.Body.String() != secretBody {
			t.Errorf("%d: first = %d %s, want the real response", status, first.Code, first.Body)
		}
		row := readRow(t, e, p, "k")
		if row.state != "completed" || row.status == nil || int(*row.status) != status || row.body != nil || row.headers != nil {
			t.Errorf("%d: row = %s, body %q, headers %q; want completed with the status only", status, row.state, row.body, row.headers)
		}
		wantNoMarker(t, e)
		replay := sendSecret(h, p, "k", secretInput)
		if replay.Code != status || replay.Body.Len() != 0 || replay.Header().Get(idempotency.ReplayedHeader) != "true" || *runs != 1 {
			t.Errorf("%d: replay = %d %q, runs %d; want the status, no body, one run", status, replay.Code, replay.Body, *runs)
		}
	}
}

// With a safe body, a replay gives it with a null secret; the first caller got
// the real one. The same for a route that claims in its own transaction.
func TestSecretRouteStoresTheSafeBody(t *testing.T) {
	e := migrated(t)
	for name, claimTx := range map[string]bool{"own claim": false, "ClaimInTx": true} {
		h, runs := secretRoute{status: http.StatusCreated, safe: true, claimTx: claimTx, pepper: testPepper()}.handler(t, e)
		p := principal()
		if first := sendSecret(h, p, "k", secretInput); first.Code != http.StatusCreated || first.Body.String() != secretBody {
			t.Errorf("%s: first = %d %s, want the real response", name, first.Code, first.Body)
		}
		wantNoMarker(t, e)
		if replay := sendSecret(h, p, "k", secretInput); replay.Code != http.StatusCreated || replay.Body.String() != safeBody || *runs != 1+btoi(claimTx) {
			t.Errorf("%s: replay = %d %s, runs %d; want the safe body", name, replay.Code, replay.Body, *runs)
		}
	}
}

// btoi: the middleware always calls a ClaimInTx handler, which stops at
// ResolveClaim on a replay.
func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// A ClaimInTx route has no fallback: without a safe body no response is stored.
func TestSecretClaimInTxRouteWithoutSafeBodyStoresNoResponse(t *testing.T) {
	e := migrated(t)
	h, _ := secretRoute{status: http.StatusCreated, claimTx: true, pepper: testPepper()}.handler(t, e)
	p := principal()
	if first := sendSecret(h, p, "k", secretInput); first.Code != http.StatusCreated || first.Body.String() != secretBody {
		t.Errorf("first = %d %s, want the real response", first.Code, first.Body)
	}
	if row := readRow(t, e, p, "k"); row.status != nil || row.body != nil || row.headers != nil {
		t.Errorf("row = %+v, want no response", row)
	}
	wantNoMarker(t, e)
}

// The stored hash is keyed with the pepper, so a leaked table gives no way to
// check a guessed secret; it still tells one request from another.
func TestSecretRouteHashIsKeyed(t *testing.T) {
	e := migrated(t)
	h, runs := secretRoute{status: http.StatusCreated, safe: true, pepper: testPepper()}.handler(t, e)
	p := principal()
	sendSecret(h, p, "k", secretInput)
	hash := readRow(t, e, p, "k").hash
	if len(hash) != 32 || bytes.Equal(hash, idempotency.RequestHash(http.MethodPost, secretPath, []byte(secretInput))) {
		t.Errorf("hash = %x, want 32 bytes that are not the plain SHA-256", hash)
	}
	reuse := sendSecret(h, p, "k", `{"name":"a","api_key":"other"}`)
	if reuse.Code != http.StatusConflict || problemCode(t, reuse) != problem.IdempotencyKeyReuse || *runs != 1 {
		t.Errorf("other body = %d %s, runs %d; want 409 idempotency_key_reuse, no run", reuse.Code, reuse.Body, *runs)
	}

	other, otherRuns := secretRoute{status: http.StatusCreated, safe: true, pepper: bytes.Repeat([]byte("q"), 32)}.handler(t, e)
	if rec := sendSecret(other, p, "k", secretInput); rec.Code != http.StatusConflict || problemCode(t, rec) != problem.IdempotencyKeyReuse || *otherRuns != 0 {
		t.Errorf("same request after the pepper changed = %d %s, want 409 idempotency_key_reuse", rec.Code, rec.Body)
	}
}

// Without a pepper every request to the route is refused before its handler
// runs, a replay too, and nothing is written. The key header is checked first.
func TestSecretRouteWithoutPepperIsRefused(t *testing.T) {
	e := migrated(t)
	p := principal()
	stored, _ := secretRoute{status: http.StatusCreated, safe: true, pepper: testPepper()}.handler(t, e)
	sendSecret(stored, p, "stored", secretInput)

	for _, claimTx := range []bool{false, true} {
		h, runs := secretRoute{status: http.StatusCreated, safe: true, claimTx: claimTx}.handler(t, e)
		for _, key := range []string{"new", "stored"} {
			rec := sendSecret(h, p, key, secretInput)
			if rec.Code != http.StatusUnprocessableEntity || problemCode(t, rec) != problem.SecretStoreNotAvailable {
				t.Errorf("ClaimInTx %v, key %s = %d %s, want 422 secret_store_not_available", claimTx, key, rec.Code, rec.Body)
			}
		}
		if rec := sendSecret(h, p, "", secretInput); rec.Code != http.StatusBadRequest {
			t.Errorf("ClaimInTx %v, no key = %d, want 400", claimTx, rec.Code)
		}
		if *runs != 0 {
			t.Errorf("ClaimInTx %v: the handler ran %d times, want 0", claimTx, *runs)
		}
	}
	if n := countRows(t, e.super, "SELECT count(*) FROM idempotency_keys"); n != 1 {
		t.Errorf("%d rows, want only the one stored before", n)
	}
}
