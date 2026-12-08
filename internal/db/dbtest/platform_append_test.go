//go:build integration

package dbtest

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/secrets"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// TICK-1267 (S23, PLAN-005-A3 T-A3-2; ADR-004-A3 A3-12, A3-13):
// platform.AppendPlatform against the real sink, as the real nava_onboard
// role, in the caller's transaction.

// platformRows counts the entries for key, read as the superuser.
func platformRows(t *testing.T, super *pgx.Conn, key string) int {
	t.Helper()
	var n int
	if err := super.QueryRow(context.Background(), "SELECT count(*) FROM platform_audit_log WHERE subject_key = $1", key).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func tick1267Operator(t *testing.T, sub string) platform.Actor {
	t.Helper()
	a, err := platform.OperatorActor(identity.Operator{PrincipalID: sub})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func registryCreate(t *testing.T, key string) platform.PlatformEntry {
	t.Helper()
	return platform.PlatformEntry{
		Actor:       tick1267Operator(t, "op-sub-1"),
		Action:      platform.ActionCreate,
		SubjectType: subjects.PlatformEmbeddingClientRegistry,
		SubjectKey:  key,
		Source:      platform.SourceSystem,
		RequestID:   "req-" + key,
		Detail:      platform.Change{After: platform.RegistryDetail{ClientID: key, DisplayName: "Host", Kind: "browser", State: "active"}},
	}
}

// One entry is written in the caller's transaction, as nava_onboard with no
// app.tenant_id, and it satisfies the registry's commit check; the stored
// row carries the database's txid and occurred_at, and the detail patch.
func TestTick1267AppendPlatformInCallerTx(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	onboard := asRole(t, "nava_onboard")
	ctx := context.Background()
	key := "t1267-" + uuid.NewString()[:8]

	tx, err := onboard.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	id, err := platform.AppendPlatform(ctx, tx, registryCreate(t, key))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, registerClient, key, "browser"); err != nil {
		t.Fatal(err)
	}
	var txid string
	if err := tx.QueryRow(ctx, "SELECT pg_current_xact_id()::text").Scan(&txid); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit with the entry: %v", err)
	}

	var (
		action, subject, gotKey, actor, source, gotTxid string
		requestID, detail                               *string
	)
	if err := super.QueryRow(ctx, `SELECT action, subject_type, subject_key, actor_system, source, request_id, detail::text, txid::text
		FROM platform_audit_log WHERE id = $1`, id).Scan(&action, &subject, &gotKey, &actor, &source, &requestID, &detail, &gotTxid); err != nil {
		t.Fatal(err)
	}
	if action != "create" || subject != "embedding_client_registry" || gotKey != key || actor != "operator:op-sub-1" || source != "system" {
		t.Errorf("row = %s %s %s %s %s", action, subject, gotKey, actor, source)
	}
	if requestID == nil || *requestID != "req-"+key {
		t.Errorf("request_id = %v", requestID)
	}
	if gotTxid != txid {
		t.Errorf("txid = %s, want the caller's %s", gotTxid, txid)
	}
	if detail == nil {
		t.Fatal("detail is NULL")
	}
	var got, want any
	if err := json.Unmarshal([]byte(*detail), &got); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal([]byte(`[{"op":"add","path":"/client_id","value":"`+key+`"},{"op":"add","path":"/display_name","value":"Host"},`+
		`{"op":"add","path":"/kind","value":"browser"},{"op":"add","path":"/state","value":"active"}]`), &want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("detail = %s", *detail)
	}
}

// A rolled-back transaction leaves no entry.
func TestTick1267AppendPlatformRollback(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	onboard := asRole(t, "nava_onboard")
	ctx := context.Background()
	key := "t1267-rb-" + uuid.NewString()[:8]

	tx, err := onboard.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := platform.AppendPlatform(ctx, tx, registryCreate(t, key)); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if n := platformRows(t, super, key); n != 0 {
		t.Errorf("entries after rollback = %d, want 0", n)
	}
}

// A second identical entry in one transaction is ErrDuplicateEntry (23505 on
// platform_audit_log_commit_key); another action for the same subject in the
// same transaction, and the same entry in another transaction, are not.
func TestTick1267AppendPlatformDuplicate(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	onboard := asRole(t, "nava_onboard")
	ctx := context.Background()
	key := "t1267-dup-" + uuid.NewString()[:8]

	tx, err := onboard.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := platform.AppendPlatform(ctx, tx, registryCreate(t, key)); err != nil {
		t.Fatal(err)
	}
	// A savepoint, so the failed INSERT does not abort the transaction.
	sp, err := tx.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := platform.AppendPlatform(ctx, sp, registryCreate(t, key)); !errors.Is(err, platform.ErrDuplicateEntry) {
		t.Fatalf("second entry: err = %v, want ErrDuplicateEntry", err)
	}
	_ = sp.Rollback(ctx)
	upd := registryCreate(t, key)
	upd.Action = platform.ActionUpdate
	if _, err := platform.AppendPlatform(ctx, tx, upd); err != nil {
		t.Fatalf("another action, same subject: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	tx2, err := onboard.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx2.Rollback(ctx) }()
	if _, err := platform.AppendPlatform(ctx, tx2, registryCreate(t, key)); err != nil {
		t.Fatalf("same entry, next transaction: %v", err)
	}
	if err := tx2.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if n := platformRows(t, super, key); n != 3 {
		t.Errorf("entries = %d, want 3", n)
	}
}

// Every action, source and subject type the package offers is accepted by
// the table's CHECKs, and the onboarding actor is stored as "onboarding":
// the Go vocabulary and the CHECKs cannot drift apart.
func TestTick1267AppendPlatformEveryValueRoundTrips(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	onboard := asRole(t, "nava_onboard")
	ctx := context.Background()
	for _, a := range platform.Actions() {
		for _, s := range platform.Sources() {
			for _, st := range subjects.Platform() {
				key := "t1267-rt-" + uuid.NewString()[:8]
				e := platform.PlatformEntry{Actor: platform.Onboarding(), Action: a, SubjectType: st, SubjectKey: key, Source: s}
				tx, err := onboard.Begin(ctx)
				if err != nil {
					t.Fatal(err)
				}
				id, err := platform.AppendPlatform(ctx, tx, e)
				if err != nil {
					_ = tx.Rollback(ctx)
					t.Fatalf("%s/%s/%s: %v", a, s, st, err)
				}
				if err := tx.Commit(ctx); err != nil {
					t.Fatal(err)
				}
				var ga, gs, gst, actor string
				var rid, detail *string
				if err := super.QueryRow(ctx, "SELECT action, source, subject_type, actor_system, request_id, detail::text FROM platform_audit_log WHERE id = $1", id).
					Scan(&ga, &gs, &gst, &actor, &rid, &detail); err != nil {
					t.Fatal(err)
				}
				if ga != string(a) || gs != string(s) || gst != string(st) || actor != "onboarding" || rid != nil || detail != nil {
					t.Errorf("stored %s %s %s %s %v %v", ga, gs, gst, actor, rid, detail)
				}
			}
		}
	}
}

// PA-8: a secret-shaped detail is refused before the INSERT: no row, and the
// transaction is still usable (no statement failed in it).
func TestTick1267PA8SecretDetailWritesNothing(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	onboard := asRole(t, "nava_onboard")
	ctx := context.Background()
	key := "t1267-sec-" + uuid.NewString()[:8]

	tx, err := onboard.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	e := registryCreate(t, key)
	e.Detail = platform.Change{After: platform.RegistryDetail{ClientID: key, DisplayName: "AKIAABCDEFGHIJKLMNOP"}}
	var se *secrets.ErrSecretInDiff
	if _, err := platform.AppendPlatform(ctx, tx, e); !errors.As(err, &se) {
		t.Fatalf("err = %v, want *secrets.ErrSecretInDiff", err)
	}
	if _, err := tx.Exec(ctx, "SELECT 1"); err != nil {
		t.Errorf("the transaction was aborted, so a statement reached it: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if n := platformRows(t, super, key); n != 0 {
		t.Errorf("entries = %d, want 0", n)
	}
}

// PA-8: request-derived text that spoofs an operator never becomes the
// actor; the stored actor is operator:<validated sub>.
func TestTick1267PA8SpoofedOperatorStoresValidatedSub(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	onboard := asRole(t, "nava_onboard")
	ctx := context.Background()
	key := "t1267-spoof-" + uuid.NewString()[:8]

	tx, err := onboard.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	e := registryCreate(t, key)
	e.Actor = tick1267Operator(t, "validated-sub")
	e.RequestID = "operator:attacker"
	e.Detail = platform.Change{After: platform.RegistryDetail{ClientID: key, DisplayName: "operator:attacker"}}
	id, err := platform.AppendPlatform(ctx, tx, e)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if got := queryString(t, super, "SELECT actor_system FROM platform_audit_log WHERE id = $1", id); got != "operator:validated-sub" {
		t.Errorf("actor_system = %q, want operator:validated-sub", got)
	}
}

// A tenant-facing role cannot use the writer: the grants refuse it (42501),
// whatever the entry.
func TestTick1267AppendPlatformRefusedForTenantRoles(t *testing.T) {
	migratedPlatform(t)
	ctx := context.Background()
	for _, role := range tenantFacingRoles() {
		conn := asRole(t, role)
		tx, err := conn.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_, err = platform.AppendPlatform(ctx, tx, registryCreate(t, "t1267-"+role))
		wantSQLState(t, role, err, "42501")
		_ = tx.Rollback(ctx)
	}
}
