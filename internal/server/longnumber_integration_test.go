//go:build integration

package server_test

import (
	"fmt"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
)

// The API saves a record with a 100,000-digit number, and testing it with a
// workflow's when of 64 leaves of 100 values reads it once (TICK-1953; by
// calculation it took about 10 minutes, with the transaction open). The when
// still decides by value: only the workflow that matches starts.
// covers: createRecord 201
func TestRecordWithLongNumberAndWhen(t *testing.T) {
	e := newWFEnv(t)
	schema := strings.Replace(etSchema, `"properties": {`, `"properties": {"amount": {"type": "number"}, `, 1)
	if rec := etPublishKey(t, e, "incident", "admin-a", "amount", schema); rec.Code != http.StatusCreated {
		t.Fatalf("publish the schema = %d: %s", rec.Code, rec.Body)
	}
	long := "7" + strings.Repeat("3", 99_999)
	values := make([]string, 100)
	for i := range values {
		values[i] = strconv.Itoa(i + 1)
	}
	leaf := `{"field": {"path": "/amount", "op": "in", "value": [` + strings.Join(values, ",") + `]}}`
	group := `{"any": [` + strings.Repeat(leaf+",", 15) + leaf + `]}`
	never := `, "when": {"any": [` + strings.Repeat(group+",", 3) + group + `]}`
	mustPublishID(t, e, "admin-a", "never", wfTriggerBody("record.created", never))
	matches := mustPublishID(t, e, "admin-a", "matches", wfTriggerBody("record.created", `, "when": {"not": `+group+`}`))

	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	rec := e.do(t, http.MethodPost, "/api/v1/records/incident", "user-a", "long", fmt.Sprintf(`{"data": {"short_description": "x", "amount": %s}}`, long))
	runtime.ReadMemStats(&after)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d: %.300s", rec.Code, rec.Body)
	}
	if n := (after.TotalAlloc - before.TotalAlloc) >> 20; n > 200 {
		t.Errorf("the create allocates %d MB, want at most 200", n)
	}
	var stored string
	if err := e.super.QueryRow(t.Context(), `SELECT data->>'amount' FROM records WHERE tenant_id = $1`, e.a.id).Scan(&stored); err != nil || stored != long {
		t.Errorf("stored a number of %d characters (%v), want the %d sent", len(stored), err, len(long))
	}
	var started string
	if err := e.super.QueryRow(t.Context(), `SELECT coalesce(string_agg(payload->>'definition_version_id', ','), '')
FROM outbox WHERE tenant_id = $1 AND kind = $2`, e.a.id, outbox.InterpreterKind).Scan(&started); err != nil {
		t.Fatal(err)
	}
	if started != matches.String() {
		t.Errorf("started versions %q, want only %s", started, matches)
	}
}
