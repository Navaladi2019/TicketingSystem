//go:build integration

// TICK-1645: what the secret check of the audit entry costs a record save.

package server_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/secrets"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// Attack: a user saves a record whose untyped list holds long names, nested,
// around many small values. Each value has all those names in its pointer.
// covers: createRecord 422
func TestRecordSaveWithLongNestedNamesIsFast(t *testing.T) {
	e := newETEnv(t)
	schema := strings.Replace(recSchema, `"properties": {`, `"properties": {"tags": {"type": "array", "items": {}},`, 1)
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "type", strings.Replace(recTypeBody("ticket", "TKT"), recSchema, schema, 1)); rec.Code != http.StatusCreated {
		t.Fatalf("create type = %d: %s", rec.Code, rec.Body)
	}
	const depth, budget = 54, 10 * time.Second
	data := func(values int) string {
		return `{"short_description": "x", "tags": [` + strings.Repeat(`{"`+strings.Repeat("n", 128)+`":`, depth) +
			`[1` + strings.Repeat(",1", values-1) + `]` + strings.Repeat("}", depth) + `]}`
	}
	save := func(key string, values int) (code int, body []byte) {
		start := time.Now()
		rec := e.createRec(t, "user-a", "ticket", key, data(values))
		took := time.Since(start)
		t.Logf("%d values: %d in %v", values, rec.Code, took)
		if took > budget {
			t.Errorf("a save of %d values took %v, want at most %v", values, took, budget)
		}
		if rec.Code == http.StatusUnprocessableEntity {
			p := wantProblem(t, rec, http.StatusUnprocessableEntity, problem.RecordInvalid)
			if len(p.Errors) != 1 || p.Errors[0].Rule != secrets.Code {
				t.Errorf("errors = %+v, want one %s", p.Errors, secrets.Code)
			}
		}
		return rec.Code, rec.Body.Bytes()
	}

	if code, body := save("small", 500); code != http.StatusCreated {
		t.Errorf("8 KB = %d, want 201: %s", code, body)
	}
	before := withoutIdempotencyKeys(e.rowCounts(t))
	if code, body := save("large", 100_000); code != http.StatusUnprocessableEntity {
		t.Errorf("200 KB = %d, want 422: %s", code, body)
	}
	if after := withoutIdempotencyKeys(e.rowCounts(t)); !slices.Equal(before, after) {
		t.Errorf("the refused save changed rows:\nbefore %v\nafter  %v", before, after)
	}
}
