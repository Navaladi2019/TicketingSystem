//go:build integration

// P19-05 (TICK-1578): POST /api/v1/workflows/date-sweep:restart against a
// real PostgreSQL, through the real handler (ADR-019 D11, annex 2).

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

const restartPath = "/api/v1/workflows/date-sweep:restart"

// sweepHead gives tenant a date_sweep_head at version 1 whose run is the
// pending outbox row it returns, due at offset from now (a Postgres
// interval).
func (x *exportEnv) sweepHead(t *testing.T, tenant uuid.UUID, offset string) uuid.UUID {
	t.Helper()
	o := uuid.Must(uuid.NewV7())
	ctx := t.Context()
	if _, err := x.super.Exec(ctx, `INSERT INTO date_sweep_head (tenant_id, version) VALUES ($1, 1)`, tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := x.super.Exec(ctx, `INSERT INTO outbox (id, tenant_id, kind, kind_version, dedupe_key, target_key, target_seq,
		causation_id, causation_depth, payload) VALUES ($1::uuid, $2::uuid, 'date.sweep', 1, 'date.sweep:1', 'date.sweep:' || $1::text,
		1, $1::uuid, 0, '{}')`, o, tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := x.super.Exec(ctx, `UPDATE date_sweep_head SET next_outbox_id = $2, next_at = now() + $3::interval WHERE tenant_id = $1`,
		tenant, o, offset); err != nil {
		t.Fatal(err)
	}
	return o
}

func (x *exportEnv) restartSweep(t *testing.T, token, key string) *httptest.ResponseRecorder {
	t.Helper()
	return x.do(t, http.MethodPost, restartPath, token, key, "")
}

type sweepState struct {
	version int64
	next    uuid.NullUUID
	nextAt  string
}

func (x *exportEnv) sweepState(t *testing.T, tenant uuid.UUID) sweepState {
	t.Helper()
	var s sweepState
	if err := x.super.QueryRow(t.Context(), `SELECT version, next_outbox_id, coalesce(next_at::text, '') FROM date_sweep_head WHERE tenant_id = $1`,
		tenant).Scan(&s.version, &s.next, &s.nextAt); err != nil {
		t.Fatal(err)
	}
	return s
}

func (x *exportEnv) pendingSweeps(t *testing.T, tenant uuid.UUID) int {
	t.Helper()
	return x.count(t, `SELECT count(*) FROM outbox WHERE tenant_id = $1 AND kind = 'date.sweep' AND dispatched_at IS NULL`, tenant)
}

func (x *exportEnv) restartEntries(t *testing.T, tenant uuid.UUID) int {
	t.Helper()
	return x.count(t, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND domain = 'config' AND action = 'restart' AND subject_type = 'date_sweep'`, tenant)
}

type restartBody struct {
	RestartID     uuid.UUID `json:"restart_id"`
	SweepOutboxID uuid.UUID `json:"sweep_outbox_id"`
}

// A dead chain restarts: one new pending row, the head repointed, one audit
// entry on the tenant's id with the old next_at and the new row. The same
// key again answers the same body and writes nothing more.
//
// covers: restartDateSweep 200
func TestRestartDateSweepDeadChainAndReplay(t *testing.T) {
	x := newExportEnv(t)
	old := x.sweepHead(t, x.a.id, "-11 minutes")
	before := x.sweepState(t, x.a.id)
	key := uuid.NewString()

	rec := x.restartSweep(t, "admin-a", key)
	if rec.Code != http.StatusOK {
		t.Fatalf("restart = %d: %s", rec.Code, rec.Body)
	}
	var out restartBody
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	after := x.sweepState(t, x.a.id)
	if !after.next.Valid || after.next.UUID != out.SweepOutboxID || out.SweepOutboxID == old || after.version != before.version+1 {
		t.Fatalf("head %+v, response %+v, old %s: want the new run at version %d", after, out, old, before.version+1)
	}
	if n := x.count(t, `SELECT count(*) FROM outbox WHERE id = $1 AND tenant_id = $2 AND kind = 'date.sweep' AND dispatched_at IS NULL AND available_at <= now()`,
		out.SweepOutboxID, x.a.id); n != 1 {
		t.Errorf("the new row is not a pending, due date.sweep row (%d)", n)
	}
	if n := x.pendingSweeps(t, x.a.id); n != 2 {
		t.Errorf("%d pending date.sweep rows, want the old one and the new one", n)
	}
	var subject uuid.UUID
	var diff string
	if err := x.super.QueryRow(t.Context(), `SELECT subject_id, diff::text FROM audit_log WHERE tenant_id = $1 AND id = $2 AND domain = 'config'
		AND action = 'restart' AND subject_type = 'date_sweep' AND actor_principal_id IS NOT NULL`, x.a.id, out.RestartID).Scan(&subject, &diff); err != nil {
		t.Fatalf("the restart entry: %v", err)
	}
	var ops []struct {
		Op    string `json:"op"`
		Path  string `json:"path"`
		Value any    `json:"value"`
	}
	if err := json.Unmarshal([]byte(diff), &ops); err != nil || len(ops) != 2 {
		t.Fatalf("diff %s: %v", diff, err)
	}
	oldAt, err := time.Parse("2006-01-02 15:04:05.999999-07", before.nextAt)
	if err != nil {
		t.Fatalf("parse the old next_at %q: %v", before.nextAt, err)
	}
	gotAt, err := time.Parse(time.RFC3339Nano, fmt.Sprint(ops[0].Value))
	if err != nil || !gotAt.Equal(oldAt) {
		t.Errorf("diff old next_at %v (%v), want %v", ops[0].Value, err, oldAt)
	}
	if subject != x.a.id || ops[0].Path != "/next_at" || ops[0].Value == nil || ops[1].Path != "/next_outbox_id" || ops[1].Value != out.SweepOutboxID.String() {
		t.Errorf("entry subject %s, diff %s: want the tenant id, the old next_at and the new row", subject, diff)
	}

	again := x.restartSweep(t, "admin-a", key)
	if again.Code != http.StatusOK || again.Body.String() != rec.Body.String() {
		t.Errorf("replay = %d %s, want the first answer %s", again.Code, again.Body, rec.Body)
	}
	if n := x.restartEntries(t, x.a.id); n != 1 {
		t.Errorf("%d restart entries after a replay, want 1", n)
	}
	if n := x.pendingSweeps(t, x.a.id); n != 2 {
		t.Errorf("%d pending rows after a replay, want 2", n)
	}
}

// A live chain is 409 date_sweep_alive and nothing is written; a new key
// restarts it once the chain is dead.
//
// covers: restartDateSweep 409
func TestRestartDateSweepAliveRefusedThenDead(t *testing.T) {
	x := newExportEnv(t)
	x.sweepHead(t, x.a.id, "-5 minutes") // late, but not dead
	before := x.sweepState(t, x.a.id)
	key := uuid.NewString()

	rec := x.restartSweep(t, "admin-a", key)
	if rec.Code != http.StatusConflict || patchProblemCode(t, rec) != "date_sweep_alive" {
		t.Fatalf("alive restart = %d: %s", rec.Code, rec.Body)
	}
	if got := x.sweepState(t, x.a.id); got != before || x.pendingSweeps(t, x.a.id) != 1 || x.restartEntries(t, x.a.id) != 0 {
		t.Errorf("a refused restart wrote: head %+v, was %+v", got, before)
	}
	if _, err := x.super.Exec(t.Context(), `UPDATE date_sweep_head SET next_at = now() - interval '11 minutes' WHERE tenant_id = $1`, x.a.id); err != nil {
		t.Fatal(err)
	}
	// As on the reseed route, the 409 is the key's stored answer: the same
	// key replays it, and a new key restarts the dead chain.
	if rec := x.restartSweep(t, "admin-a", key); rec.Code != http.StatusConflict || patchProblemCode(t, rec) != "date_sweep_alive" {
		t.Errorf("same key after a refusal = %d: %s, want the stored 409", rec.Code, rec.Body)
	}
	if x.restartEntries(t, x.a.id) != 0 {
		t.Error("the replayed refusal wrote an entry")
	}
	if rec := x.restartSweep(t, "admin-a", uuid.NewString()); rec.Code != http.StatusOK {
		t.Errorf("new key after the chain died = %d: %s", rec.Code, rec.Body)
	}
}

// No head, and an ended chain, are 409 date_sweep_absent with nothing
// written.
//
// covers: restartDateSweep 409
func TestRestartDateSweepAbsent(t *testing.T) {
	x := newExportEnv(t)
	if rec := x.restartSweep(t, "admin-a", uuid.NewString()); rec.Code != http.StatusConflict || patchProblemCode(t, rec) != "date_sweep_absent" {
		t.Errorf("no head = %d: %s", rec.Code, rec.Body)
	}
	x.sweepHead(t, x.a.id, "-11 minutes")
	if _, err := x.super.Exec(t.Context(), `UPDATE date_sweep_head SET next_outbox_id = NULL, next_at = NULL WHERE tenant_id = $1`, x.a.id); err != nil {
		t.Fatal(err)
	}
	before := x.sweepState(t, x.a.id)
	if rec := x.restartSweep(t, "admin-a", uuid.NewString()); rec.Code != http.StatusConflict || patchProblemCode(t, rec) != "date_sweep_absent" {
		t.Errorf("ended chain = %d: %s", rec.Code, rec.Body)
	}
	if got := x.sweepState(t, x.a.id); got != before || x.pendingSweeps(t, x.a.id) != 1 || x.restartEntries(t, x.a.id) != 0 || x.restartEntries(t, x.b.id) != 0 {
		t.Errorf("a refused restart wrote: head %+v", got)
	}
}

// Auth and the tenant boundary: 403 for a member, 401 without a token, 400
// without a key; tenant A's restart leaves dead tenant B alone.
//
// covers: restartDateSweep 400 401 403
func TestRestartDateSweepAuthAndTenantBoundary(t *testing.T) {
	x := newExportEnv(t)
	x.sweepHead(t, x.a.id, "-20 minutes")
	bOld := x.sweepHead(t, x.b.id, "-20 minutes")
	bBefore := x.sweepState(t, x.b.id)

	if rec := x.restartSweep(t, "user-a", uuid.NewString()); rec.Code != http.StatusForbidden || patchProblemCode(t, rec) != "forbidden" {
		t.Errorf("member = %d: %s", rec.Code, rec.Body)
	}
	if rec := x.restartSweep(t, "admin-a", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("no Idempotency-Key = %d, want 400", rec.Code)
	}
	if rec := x.restartSweep(t, "", uuid.NewString()); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d, want 401", rec.Code)
	}
	if n := x.restartEntries(t, x.a.id) + x.restartEntries(t, x.b.id); n != 0 {
		t.Errorf("refused calls wrote %d entries", n)
	}
	if rec := x.restartSweep(t, "admin-a", uuid.NewString()); rec.Code != http.StatusOK {
		t.Fatalf("admin-a = %d: %s", rec.Code, rec.Body)
	}
	if got := x.sweepState(t, x.b.id); got != bBefore || !got.next.Valid || got.next.UUID != bOld || x.pendingSweeps(t, x.b.id) != 1 || x.restartEntries(t, x.b.id) != 0 {
		t.Errorf("tenant B changed: %+v, was %+v", got, bBefore)
	}
	var dead int
	if err := x.super.QueryRow(t.Context(), `SELECT count(*) FROM date_sweep_head WHERE tenant_id = $1 AND next_at < now() - interval '10 minutes'`, x.b.id).Scan(&dead); err != nil || dead != 1 {
		t.Errorf("tenant B is not still dead (%d, %v)", dead, err)
	}
}

// Two restarts at once with different keys: one 200, one 409, one new
// pending row, one entry.
//
// covers: restartDateSweep 200
// covers: restartDateSweep 409
func TestRestartDateSweepConcurrent(t *testing.T) {
	x := newExportEnv(t)
	x.sweepHead(t, x.a.id, "-20 minutes")
	codes := make([]int, 2)
	recs := make([]*httptest.ResponseRecorder, 2)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			recs[i] = x.restartSweep(t, "admin-a", uuid.NewString())
			codes[i] = recs[i].Code
		}()
	}
	wg.Wait()
	if (codes[0] != 200 || codes[1] != 409) && (codes[0] != 409 || codes[1] != 200) {
		t.Fatalf("codes %v, want one 200 and one 409", codes)
	}
	for _, rec := range recs {
		if rec.Code == http.StatusConflict && patchProblemCode(t, rec) != "date_sweep_alive" {
			t.Errorf("the refused restart answered %s, want date_sweep_alive", rec.Body)
		}
	}
	if n := x.pendingSweeps(t, x.a.id); n != 2 {
		t.Errorf("%d pending rows, want the old one and one new", n)
	}
	if n := x.restartEntries(t, x.a.id); n != 1 {
		t.Errorf("%d entries, want 1", n)
	}
}
