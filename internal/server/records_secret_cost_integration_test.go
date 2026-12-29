//go:build integration

// TICK-1645: what the secret check of the audit entry costs a record save.

package server_test

import (
	"net/http"
	"runtime"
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

// Attack (security review of PR #1571): a user saves such a record, then
// changes every small value in one PATCH. The audit diff holds one op per
// value, each with all the long names in its path: 7 KB of diff for each value
// of 2 bytes. A body near the 1 MiB limit asks for gigabytes.
// covers: patchRecord 200
func TestRecordUpdateBelowLongNamesNeedsLittleMemory(t *testing.T) {
	e := newETEnv(t)
	schema := strings.Replace(recSchema, `"properties": {`, `"properties": {"tags": {"type": "array", "items": {}},`, 1)
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "type", strings.Replace(recTypeBody("ticket", "TKT"), recSchema, schema, 1)); rec.Code != http.StatusCreated {
		t.Fatalf("create type = %d: %s", rec.Code, rec.Body)
	}
	const depth, values, budget = 54, 4_000, 128 << 20
	tags := func(leaf string) string {
		return `[` + strings.Repeat(`{"`+strings.Repeat("n", 128)+`":`, depth) +
			`[` + leaf + strings.Repeat(","+leaf, values-1) + `]` + strings.Repeat("}", depth) + `]`
	}
	r := e.mustCreateRec(t, "user-a", "ticket", "create", `{"short_description": "x", "tags": `+tags("1")+`}`)

	body := `{"data": {"tags": ` + tags("2") + `}}`
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	rec := e.patch(t, "user-a", "ticket", r.ID, `W/"1"`, body)
	took := time.Since(start)
	runtime.ReadMemStats(&after)
	used := after.TotalAlloc - before.TotalAlloc
	t.Logf("PATCH of %d bytes = %d in %v, %d MiB allocated", len(body), rec.Code, took, used>>20)
	if rec.Code != http.StatusOK && rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("PATCH = %d, want 200 or 422: %.300s", rec.Code, rec.Body)
	}
	if used > budget {
		t.Errorf("PATCH of %d bytes allocated %d MiB, want at most %d", len(body), used>>20, budget>>20)
	}
}
