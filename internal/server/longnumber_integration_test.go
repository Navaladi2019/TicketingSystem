//go:build integration

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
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

// A record whose unique field holds a 100,000-digit number is saved cheaply,
// and the value stays unique however it is written (TICK-1953). So is a list
// of numbers with a huge exponent, up to the point where PostgreSQL refuses
// them: writing out each took 0.3 seconds.
// covers: createRecord 201
func TestRecordWithLongUniqueNumber(t *testing.T) {
	e := newETEnv(t)
	schema := strings.Replace(etSchema, `"properties": {`, `"properties": {"serial": {"x-nava-unique": true, "maximum": 1e100000}, `, 1)
	if rec := etCreateWithSchema(t, e, "incident", "INC", "serial", schema); rec.Code != http.StatusCreated {
		t.Fatalf("create the type = %d: %s", rec.Code, rec.Body)
	}
	long := "7" + strings.Repeat("3", 99_999)
	tiny := "0." + strings.Repeat("0", 1000) + "1"
	for i, tc := range []struct {
		name, serial string
		want         int
	}{
		{"long", long, http.StatusCreated},
		{"the same with a fraction of 0", long + ".0", http.StatusConflict},
		{"the last digit differs", long[:99_999] + "4", http.StatusCreated},
		{"short", "1", http.StatusCreated},
		{"the same, written long", "1." + strings.Repeat("0", 1000), http.StatusConflict},
		{"small", tiny, http.StatusCreated},
		{"the same with an exponent", "1e-1001", http.StatusConflict},
		{"a list of huge exponents", "[" + strings.Repeat("1e999999,", 199) + "1e999999]", 0},
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		rec := e.do(t, http.MethodPost, "/api/v1/records/incident", "user-a", "unique-"+strconv.Itoa(i), fmt.Sprintf(`{"data": {"short_description": "x", "serial": %s}}`, tc.serial))
		runtime.ReadMemStats(&after)
		if tc.want == 0 && rec.Code == http.StatusCreated {
			t.Errorf("%s: the record is saved, but jsonb can't hold it", tc.name)
		}
		if tc.want != 0 && rec.Code != tc.want {
			t.Errorf("%s: create = %d, want %d: %.300s", tc.name, rec.Code, tc.want, rec.Body)
		}
		if n := (after.TotalAlloc - before.TotalAlloc) >> 20; n > 100 {
			t.Errorf("%s: the create allocates %d MB, want at most 100", tc.name, n)
		}
	}
}

// An action whose conditions read a 100,000-digit number, with 64 leaves of
// 100 values, runs cheaply, and the conditions still decide by value
// (TICK-1953).
// covers: runRecordAction 200 422
func TestActionWithConditionsOnALongNumber(t *testing.T) {
	e := newAREnv(t)
	values := make([]string, 100)
	for i := range values {
		values[i] = strconv.Itoa(i + 1)
	}
	leaf := `{"field": {"path": "/cost", "op": "in", "value": [` + strings.Join(values, ",") + `]}}`
	group := `{"any": [` + strings.Repeat(leaf+",", 15) + leaf + `]}`
	small := `{"any": [` + strings.Repeat(group+",", 3) + group + `]}`
	e.actions(t, e.a.id, "job", arDoc(`, "if_small": `+arMark(small)+`, "if_large": `+arMark(`{"not": `+small+`}`)))
	long := "7" + strings.Repeat("3", 99_999)
	created := e.createRec(t, "admin-a", "job", "long-cost", `{"short_description": "x", "cost": `+long+`}`)
	var r struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &r); err != nil || created.Code != http.StatusCreated {
		t.Fatalf("create = %d (%v): %.300s", created.Code, err, created.Body)
	}

	run := func(action string) *httptest.ResponseRecorder {
		t.Helper()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		w := e.send(t, arReq{id: r.ID, action: action})
		runtime.ReadMemStats(&after)
		n := (after.TotalAlloc - before.TotalAlloc) >> 20
		t.Logf("%s allocates %d MB", action, n)
		if n > 200 {
			t.Errorf("%s allocates %d MB, want at most 200", action, n)
		}
		return w
	}
	wantProblem(t, run("if_small"), http.StatusUnprocessableEntity, problem.ActionCriteriaFailed)
	if w := run("if_large"); w.Code != http.StatusOK {
		t.Fatalf("if_large = %d: %.300s", w.Code, w.Body)
	}
	var stored, note string
	if err := e.super.QueryRow(t.Context(), `SELECT data->>'cost', data->>'note' FROM records WHERE tenant_id = $1 AND id = $2`, e.a.id, r.ID).Scan(&stored, &note); err != nil || stored != long || note != "ran" {
		t.Errorf("stored a number of %d characters and note %q (%v), want the %d sent and the edit", len(stored), note, err, len(long))
	}
}
