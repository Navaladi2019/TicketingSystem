//go:build integration

// TICK-1883 (ADR-024 D5, PLAN-024 D-24-13): PUT .../state against a real
// PostgreSQL. That nothing starts while a workflow is off, and what starts
// after it is on again, is proven in internal/records/pipeline and
// internal/datesweep.

package server_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

func (e *etEnv) putState(t *testing.T, token, key, idem, body string) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(t, http.MethodPut, wfPath+"/"+key+"/state", token, idem, body)
}

func (e *etEnv) mustState(t *testing.T, key string, enabled bool) {
	t.Helper()
	rec := e.putState(t, "admin-a", key, uuid.NewString(), fmt.Sprintf(`{"enabled": %t}`, enabled))
	got := decodeInto[struct {
		Key     string `json:"key"`
		Enabled *bool  `json:"enabled"`
	}](t, rec, http.StatusOK)
	if got.Key != key || got.Enabled == nil || *got.Enabled != enabled {
		t.Fatalf("state = %s, want %s %v", rec.Body, key, enabled)
	}
}

// switchEntries is the definition's enable and disable entries, oldest first.
func (e *etEnv) switchEntries(t *testing.T, key string) string {
	t.Helper()
	var s string
	if err := e.super.QueryRow(t.Context(), `SELECT coalesce(string_agg(l.action || ' ' || l.diff::text || ' ' || (l.actor_principal_id = $3)::text, '; ' ORDER BY l.occurred_at, l.id), '')
		FROM audit_log l JOIN workflow_definitions d ON d.tenant_id = l.tenant_id AND d.id = l.subject_id
		WHERE l.tenant_id = $1 AND d.key = $2 AND l.action IN ('enable', 'disable')`, e.a.id, key, e.a.admin.PrincipalID).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (e *etEnv) defRow(t *testing.T, key string) string {
	t.Helper()
	var s string
	if err := e.super.QueryRow(t.Context(), `SELECT to_jsonb(d)::text FROM workflow_definitions d WHERE tenant_id = $1 AND key = $2`, e.a.id, key).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// covers: putWorkflowDefinitionState 200
func TestWorkflowSwitchedOffAndOn(t *testing.T) {
	e := newWFEnv(t)
	mustPublishID(t, e, "admin-a", "triage", wfBody("incident", "short_description"))
	row := e.defRow(t, "triage")
	e.mustState(t, "triage", true) // it is on already: nothing at all is written
	if got := e.defRow(t, "triage"); got != row || e.switchEntries(t, "triage") != "" {
		t.Errorf("switching on what is on wrote:\n%s\n%s", row, got)
	}

	const off = `disable [{"op":"replace","path":"/enabled","value":false}] true`
	const on = `enable [{"op":"replace","path":"/enabled","value":true}] true`
	want := func(name, entries string, enabled bool) {
		t.Helper()
		var isOn, stamped bool
		if err := e.super.QueryRow(t.Context(), `SELECT enabled, switched_off_at IS NOT NULL FROM workflow_definitions WHERE tenant_id = $1 AND key = 'triage'`, e.a.id).Scan(&isOn, &stamped); err != nil {
			t.Fatal(err)
		}
		if isOn != enabled || stamped == enabled {
			t.Errorf("%s: enabled %v, switched_off_at set %v", name, isOn, stamped)
		}
		if got := e.switchEntries(t, "triage"); got != entries {
			t.Errorf("%s: entries %q, want %q", name, got, entries)
		}
		if items := e.wfList(t, "admin-a", "").Items; len(items) != 1 || items[0].Enabled != enabled {
			t.Errorf("%s: list %+v", name, items)
		}
	}
	e.mustState(t, "triage", false)
	want("off", off, false)
	row = e.defRow(t, "triage")
	e.mustState(t, "triage", false)
	want("off twice", off, false)
	if e.defRow(t, "triage") != row {
		t.Error("switching off what is off moved the row")
	}

	// It can be read and published while off, and stays off.
	if rec := e.do(t, http.MethodGet, wfPath+"/triage", "admin-a", "", ""); rec.Code != http.StatusOK {
		t.Errorf("read while off = %d", rec.Code)
	}
	if code, b := e.wfPublish(t, "admin-a", "triage", "p2", wfBodyV2("incident", "short_description")); code != http.StatusCreated {
		t.Fatalf("publish while off = %d: %s", code, b)
	}
	want("published while off", off, false)
	e.mustState(t, "triage", true)
	want("on", off+"; "+on, true)
}

// ADR-024 D7: publishing a workflow books the tenant's first check for dead
// runs, a second publish finds it, and switching one on, here one without a
// date trigger, starts a chain that broke again. Switching off books nothing, and another tenant's rows are not touched.
// covers: publishWorkflowDefinitionVersion 201
// covers: putWorkflowDefinitionState 200
func TestWorkflowPublishAndSwitchOnBookTheRunCheck(t *testing.T) {
	e := newWFEnv(t)
	want := func(when string, n int) {
		t.Helper()
		var got, others int
		if err := e.super.QueryRow(t.Context(), `SELECT count(*) FILTER (WHERE tenant_id = $1), count(*) FILTER (WHERE tenant_id <> $1)
			FROM outbox WHERE kind = 'run.check' AND available_at <= now()`, e.a.id).Scan(&got, &others); err != nil {
			t.Fatal(err)
		}
		// Two of them only if an hour ended in between.
		if got < n || got > 2*n || others != 0 {
			t.Errorf("%s: %d checks, %d of other tenants; want %d and 0", when, got, others, n)
		}
	}
	want("before", 0)
	mustPublishID(t, e, "admin-a", "triage", wfBody("incident", "short_description"))
	want("published", 1)
	mustPublishID(t, e, "admin-a", "second", wfBody("incident", "short_description"))
	want("published another", 1)
	if _, err := e.super.Exec(t.Context(), "DELETE FROM outbox WHERE kind = 'run.check'"); err != nil {
		t.Fatal(err)
	}
	e.mustState(t, "triage", false)
	want("switched off", 0)
	e.mustState(t, "triage", true)
	want("switched on", 1)
}

// A publish and a switch-on of two date workflows at the same time, in an hour
// without a run.check row, both succeed: each takes the sweep's head before the
// check's outbox key. Both wait for the head here, the publish first, so with
// the other order in either of them PostgreSQL ends one as a deadlock.
// covers: publishWorkflowDefinitionVersion 201
// covers: putWorkflowDefinitionState 200
func TestWorkflowPublishAndSwitchOnAtOnce(t *testing.T) {
	e := newDateEnv(t)
	mustPublishID(t, e, "admin-a", "first", dueBody("due", "P0D", ""))
	e.mustState(t, "first", false)
	if _, err := e.super.Exec(t.Context(), "DELETE FROM outbox WHERE kind = 'run.check'"); err != nil {
		t.Fatal(err)
	}
	holder, err := pgx.ConnectConfig(t.Context(), e.super.Config())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Close(context.Background()) }()
	head, err := holder.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if tag, err := head.Exec(t.Context(), "SELECT 1 FROM date_sweep_head WHERE tenant_id = $1 FOR UPDATE", e.a.id); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("lock the head: %v, %v", tag, err)
	}
	waiting := func(want int) {
		t.Helper()
		for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			var n int
			if err := e.super.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity
				WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE '%date_sweep_head%'`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%d requests wait for the head, want %d", n, want)
			}
		}
	}
	published, switched := make(chan *httptest.ResponseRecorder, 1), make(chan *httptest.ResponseRecorder, 1)
	go func() {
		published <- e.do(t, http.MethodPost, wfPath+"/second/versions", "admin-a", "at-once-1", dueBody("due", "P1D", ""))
	}()
	waiting(1)
	go func() { switched <- e.putState(t, "admin-a", "first", "at-once-2", `{"enabled": true}`) }()
	waiting(2)
	if err := head.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if rec := <-published; rec.Code != http.StatusCreated {
		t.Errorf("publish = %d: %s", rec.Code, rec.Body)
	}
	if rec := <-switched; rec.Code != http.StatusOK {
		t.Errorf("switch on = %d: %s", rec.Code, rec.Body)
	}
	var checks int
	if err := e.super.QueryRow(t.Context(), "SELECT count(*) FROM outbox WHERE tenant_id = $1 AND kind = 'run.check'", e.a.id).Scan(&checks); err != nil {
		t.Fatal(err)
	}
	if checks < 1 || checks > 2 { // two only if an hour ended in between
		t.Errorf("%d checks, want 1", checks)
	}
}

// covers: putWorkflowDefinitionState 400 404 422
func TestWorkflowStateRefusalsWriteNothing(t *testing.T) {
	e := newWFEnv(t)
	mustPublishID(t, e, "admin-a", "triage", wfBody("incident", "short_description"))
	e.mustDraft(t, "admin-a", "only_draft", draftOf(`{}`, 0))
	before := e.wfWrites(t) + e.defRow(t, "triage")
	for i, tc := range []struct {
		name, key, body string
		status          int
		code            problem.Code
	}{
		{"never published", "only_draft", `{"enabled": false}`, 404, problem.NotFound},
		{"unknown", "no_such", `{"enabled": false}`, 404, problem.NotFound},
		{"a malformed key", "Bad-Key", `{"enabled": false}`, 422, problem.WorkflowDefinitionInvalid},
		{"a duplicate member", "triage", `{"enabled": true, "enabled": false}`, 422, problem.WorkflowDefinitionInvalid},
		{"no enabled", "triage", `{}`, 400, problem.ValidationFailed},
		{"null", "triage", `{"enabled": null}`, 400, problem.ValidationFailed},
		{"text", "triage", `{"enabled": "false"}`, 400, problem.ValidationFailed},
		{"another member", "triage", `{"enabled": false, "why": "x"}`, 400, problem.UnknownField},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wantProblem(t, e.putState(t, "admin-a", tc.key, fmt.Sprintf("s-%d", i), tc.body), tc.status, tc.code)
		})
	}
	wantProblem(t, e.putState(t, "admin-a", "triage", "", `{"enabled": false}`), http.StatusBadRequest, problem.ValidationFailed)
	if after := e.wfWrites(t) + e.defRow(t, "triage"); after != before {
		t.Errorf("a refused switch wrote:\n%s\n%s", before, after)
	}
}

// The same Idempotency-Key switches once and audits once, also after someone
// switched it back.
// covers: putWorkflowDefinitionState 200
func TestWorkflowStateReplay(t *testing.T) {
	e := newWFEnv(t)
	mustPublishID(t, e, "admin-a", "triage", wfBody("incident", "short_description"))
	first := e.putState(t, "admin-a", "triage", "same", `{"enabled": false}`)
	e.mustState(t, "triage", true)
	entries := e.switchEntries(t, "triage")
	again := e.putState(t, "admin-a", "triage", "same", `{"enabled": false}`)
	if first.Code != http.StatusOK || again.Code != http.StatusOK || first.Body.String() != again.Body.String() {
		t.Errorf("first %d %s, repeat %d %s", first.Code, first.Body, again.Code, again.Body)
	}
	if got := e.switchEntries(t, "triage"); got != entries {
		t.Errorf("the repeat switched again: %s", got)
	}
	wantProblem(t, e.putState(t, "admin-a", "triage", "same", `{"enabled": true}`), http.StatusConflict, problem.IdempotencyKeyReuse)
}

// Switching a date workflow on again resets its sweep state to the tenant's
// today, unless it was switched off the same tenant day or the state is still
// unswept; the chain is live again in all three cases. The tenant's date is
// never the UTC date here.
// covers: putWorkflowDefinitionState 200
func TestWorkflowDateSwitchedOnAgain(t *testing.T) {
	e := newDateEnv(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := e.super.Exec(t.Context(), sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	var hour int
	if err := e.super.QueryRow(t.Context(), `SELECT extract(hour FROM now() AT TIME ZONE 'UTC')::int`).Scan(&hour); err != nil {
		t.Fatal(err)
	}
	zone := "Etc/GMT+12" // yesterday, until noon UTC
	if hour >= 11 {
		zone = "Etc/GMT-14" // tomorrow, from 10:00 UTC
	}
	execTenant(t, e.super, platformtest.Update, e.a.id, `UPDATE tenants SET time_zone = $2 WHERE id = $1`, e.a.id, zone)
	const midnight = `(SELECT date_trunc('day', now() AT TIME ZONE time_zone) AT TIME ZONE time_zone FROM tenants WHERE id = $1)`

	for i, tc := range []struct {
		name, offAt string
		unswept     bool
		reset       bool
	}{
		{"the same tenant day", midnight, false, false},
		{"across the tenant's midnight", midnight + ` - interval '1 millisecond'`, false, true},
		{"days later, still unswept", midnight + ` - interval '3 days'`, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := fmt.Sprintf("w_on_%d", i)
			mustPublishID(t, e, "admin-a", key, dueBody("due", "P0D", ""))
			through := `'2026-01-05'`
			if tc.unswept {
				through = `NULL`
			}
			exec(`UPDATE date_sweep_state SET sweep_from = `+through+`, swept_through = `+through+`, last_completed_at = now() - interval '9 days'
				WHERE tenant_id = $1 AND definition_id = (SELECT id FROM workflow_definitions WHERE tenant_id = $1 AND key = $2)`, e.a.id, key)
			before, _ := e.dateSweepOf(t, key)
			e.mustState(t, key, true) // on already
			if got, _ := e.dateSweepOf(t, key); got.String() != before.String() {
				t.Errorf("switching on what is on moved the state: %s, was %s", got, before)
			}
			e.mustState(t, key, false)
			if got, _ := e.dateSweepOf(t, key); got.String() != before.String() {
				t.Errorf("switching off moved the state: %s, was %s", got, before)
			}
			// The chain ended while it was off.
			exec(`UPDATE date_sweep_head SET next_outbox_id = NULL, next_at = NULL WHERE tenant_id = $1`, e.a.id)
			exec(`WITH r AS (UPDATE workflow_definitions SET switched_off_at = `+tc.offAt+` WHERE tenant_id = $1 AND key = $2 RETURNING tenant_id, id)
				INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source, content_sha256)
				SELECT tenant_id, gen_random_uuid(), 'config', 'update', 'workflow_definition', id, 'system', 'system', sha256(''::bytea) FROM r`, e.a.id, key)
			e.mustState(t, key, true)
			got, ok := e.dateSweepOf(t, key)
			if !ok {
				t.Fatal("the sweep state is gone")
			}
			if today := e.today(t); tc.reset {
				if got.From == nil || got.Through == nil || *got.From != today || *got.Through != today || got.Completed == before.Completed {
					t.Errorf("state %s, want the tenant's today %s, completed now", got, today)
				}
			} else if got.String() != before.String() {
				t.Errorf("state %s, want it left as %s", got, before)
			}
			if n := e.chains(t); n != 1 {
				t.Errorf("%d live chains, want 1", n)
			}
		})
	}

	// A workflow without a date trigger touches neither.
	exec(`UPDATE date_sweep_head SET next_outbox_id = NULL, next_at = NULL WHERE tenant_id = $1`, e.a.id)
	mustPublishID(t, e, "admin-a", "w_rec", wfBody("incident", "short_description"))
	e.mustState(t, "w_rec", false)
	e.mustState(t, "w_rec", true)
	if _, ok := e.dateSweepOf(t, "w_rec"); ok || e.chains(t) != 0 {
		t.Error("switching a record workflow on made a sweep state or a chain")
	}
}
