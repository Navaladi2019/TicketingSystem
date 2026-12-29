//go:build integration

// TICK-1645: what the secret check of the audit entry costs a record save.

package server_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// Attack: a user saves a record whose untyped list holds long names, nested,
// around many small values. Each value has all those names in its pointer.
// covers: createRecord 422
func TestRecordSaveWithLongNestedNamesIsFast(t *testing.T) {
	e := newETEnv(t)
	createTagsType(t, e)
	// A save takes under 1 s. The old check took over a minute for the large one.
	const depth, budget = 54, 30 * time.Second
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
			wantProblem(t, rec, http.StatusUnprocessableEntity, problem.ChangeTooLarge)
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
// Diff refuses more than jsondiff.MaxBytes, and then nothing is written.
// covers: patchRecord 200
// covers: patchRecord 422
func TestRecordUpdateBelowLongNamesNeedsLittleMemory(t *testing.T) {
	e := newETEnv(t)
	createTagsType(t, e)
	const depth, budget = 54, 256 << 20
	tags := func(leaf string, values int) string {
		return `[` + strings.Repeat(`{"`+strings.Repeat("n", 128)+`":`, depth) +
			`[` + leaf + strings.Repeat(","+leaf, values-1) + `]` + strings.Repeat("}", depth) + `]`
	}
	for _, tc := range []struct {
		name   string
		values int
		want   int
	}{
		{"just below the limit", 4_770, http.StatusOK},
		{"just above it", 4_800, http.StatusUnprocessableEntity},
		{"far above it", 9_000, http.StatusUnprocessableEntity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := e.mustCreateRec(t, "user-a", "ticket", strings.ReplaceAll(tc.name, " ", "-"), `{"short_description": "x", "tags": `+tags("1", tc.values)+`}`)
			rows := withoutIdempotencyKeys(e.rowCounts(t))
			rec, used := patchTags(t, e, r.ID, tags("2", tc.values))
			if rec.Code != tc.want {
				t.Fatalf("PATCH = %d, want %d: %.300s", rec.Code, tc.want, rec.Body)
			}
			if used > budget {
				t.Errorf("PATCH allocated %d MiB, want at most %d", used>>20, budget>>20)
			}
			if tc.want == http.StatusOK {
				return
			}
			wantProblem(t, rec, tc.want, problem.ChangeTooLarge)
			if after := withoutIdempotencyKeys(e.rowCounts(t)); !slices.Equal(rows, after) {
				t.Errorf("the refused PATCH changed rows:\nbefore %v\nafter  %v", rows, after)
			}
			if got := e.do(t, http.MethodGet, "/api/v1/records/ticket/"+r.ID, "user-a", "", ""); got.Header().Get("ETag") != `W/"1"` {
				t.Errorf("ETag after the refused PATCH = %s, want W/\"1\"", got.Header().Get("ETag"))
			}
		})
	}
}

// Ordinary data near the 1 MiB body limit can be changed, every value at once.
// covers: patchRecord 200
func TestRecordUpdateOfAFlatOneMiBList(t *testing.T) {
	e := newETEnv(t)
	createTagsType(t, e)
	for name, item := range map[string]func(version, i int) string{
		"email addresses":   func(v, i int) string { return fmt.Sprintf(`"u%d@v%d.io"`, i, v) },
		"six-digit numbers": func(v, i int) string { return strconv.Itoa(100_000*v + i%100_000) },
	} {
		t.Run(name, func(t *testing.T) {
			tags := func(v int) string {
				var b strings.Builder
				b.WriteByte('[')
				for i := 0; b.Len() < 1<<20-200; i++ { // the rest of the body needs some room
					if i > 0 {
						b.WriteByte(',')
					}
					b.WriteString(item(v, i))
				}
				return b.String() + "]"
			}
			r := e.mustCreateRec(t, "user-a", "ticket", strings.ReplaceAll(name, " ", "-"), `{"short_description": "x", "tags": `+tags(1)+`}`)
			if rec, _ := patchTags(t, e, r.ID, tags(2)); rec.Code != http.StatusOK {
				t.Errorf("PATCH = %d, want 200: %.300s", rec.Code, rec.Body)
			}
		})
	}
}

// Attack (security review of PR #1571): memory grows with the number of changed
// values, not only with the length of their paths. A 1 MiB list of digits holds
// 520,000, and a few such PATCHes at once held gigabytes.
// covers: patchRecord 422
func TestRecordUpdateOfTooManyValuesIsRefused(t *testing.T) {
	e := newETEnv(t)
	createTagsType(t, e)
	tags := func(leaf string) string { return "[" + leaf + strings.Repeat(","+leaf, 520_000-1) + "]" }
	r := e.mustCreateRec(t, "user-a", "ticket", "create", `{"short_description": "x", "tags": `+tags("1")+`}`)
	rows := withoutIdempotencyKeys(e.rowCounts(t))
	rec, _ := patchTags(t, e, r.ID, tags("2"))
	wantProblem(t, rec, http.StatusUnprocessableEntity, problem.ChangeTooLarge)
	if after := withoutIdempotencyKeys(e.rowCounts(t)); !slices.Equal(rows, after) {
		t.Errorf("the refused PATCH changed rows:\nbefore %v\nafter  %v", rows, after)
	}
	got := e.do(t, http.MethodGet, "/api/v1/records/ticket/"+r.ID, "user-a", "", "")
	if got.Header().Get("ETag") != `W/"1"` || strings.Contains(got.Body.String(), "2,2") {
		t.Errorf("the refused PATCH changed the record: ETag %s", got.Header().Get("ETag"))
	}
}

// createTagsType creates the type ticket with an untyped list, tags.
func createTagsType(t *testing.T, e *etEnv) {
	t.Helper()
	schema := strings.Replace(recSchema, `"properties": {`, `"properties": {"tags": {"type": "array", "items": {}},`, 1)
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "type", strings.Replace(recTypeBody("ticket", "TKT"), recSchema, schema, 1)); rec.Code != http.StatusCreated {
		t.Fatalf("create type = %d: %s", rec.Code, rec.Body)
	}
}

// patchTags replaces the tags of a record at version 1. used is what the
// request allocated.
func patchTags(t *testing.T, e *etEnv, id, tags string) (rec *httptest.ResponseRecorder, used uint64) {
	t.Helper()
	body := `{"data": {"tags": ` + tags + `}}`
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	rec = e.patch(t, "user-a", "ticket", id, `W/"1"`, body)
	took := time.Since(start)
	runtime.ReadMemStats(&after)
	used = after.TotalAlloc - before.TotalAlloc
	t.Logf("PATCH of %d bytes = %d in %v, %d MiB allocated", len(body), rec.Code, took, used>>20)
	return rec, used
}
