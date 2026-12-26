//go:build integration

package pipeline_test

import (
	"context"
	"errors"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The shipped lock statement, given tenant A's id, in tenant B's transaction.
func TestAfterLockAdversarialLockUnderRLS(t *testing.T) {
	e := migrated(t)
	a, b := seedTenant(t, e), seedTenant(t, e)
	p := newPipeline(e, nil)
	id := mustCreate(t, e, p, a, map[string]any{"title": "t"}).RecordID
	src, err := os.ReadFile("pipeline.go")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile("const lockRecordSQL = `([^`]+)`").FindSubmatch(src)
	if m == nil {
		t.Fatal("no lockRecordSQL")
	}
	sql := string(m[1])
	ctx := context.Background()
	hold, err := e.super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(ctx) }()
	if _, err := hold.Exec(ctx, `SELECT 1 FROM records WHERE id=$1 FOR UPDATE`, id); err != nil {
		t.Fatal(err)
	}
	worker := e
	worker.app = newWorker(t, e).pool
	for name, x := range map[string]env{"app": e, "worker": worker} {
		for who, tenant := range map[string]uuid.UUID{"A": a.id, "B": b.id} {
			c, cancel := context.WithTimeout(ctx, 3*time.Second)
			start := time.Now()
			err := tenancy.InTenantTx(c, x.app, tenant, func(tx pgx.Tx) error {
				var one int
				return tx.QueryRow(c, sql, a.id, id, int64(1)).Scan(&one)
			})
			cancel()
			t.Logf("%s in tenant %s: %v after %v", name, who, err, time.Since(start))
			if who == "B" && !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("%s: B got %v", name, err)
			}
			if who == "A" && (err == nil || errors.Is(err, pgx.ErrNoRows)) {
				t.Errorf("%s: control: A did not wait: %v", name, err)
			}
		}
	}
}

// No refused caller reaches the hook or waits for the row lock, and a foreign
// id answers like a missing one while the row is held.
func TestAfterLockAdversarialRefusedBeforeHook(t *testing.T) {
	e := migrated(t)
	a, b := seedTenant(t, e), seedTenant(t, e)
	p := newPipeline(e, nil)
	ctx := context.Background()
	id := mustCreate(t, e, p, a, map[string]any{"title": "t"}).RecordID
	stranger := a
	stranger.principal = identity.Principal{TenantID: a.id, PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}
	hold, err := e.super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(ctx) }()
	if _, err := hold.Exec(ctx, `SELECT 1 FROM records WHERE id=$1 FOR UPDATE`, id); err != nil {
		t.Fatal(err)
	}
	ok := map[string]any{"summary": "x"}
	foreignActor := updateCmd(b, id, 1, ok)
	cases := []struct {
		name   string
		tenant uuid.UUID
		cmd    pipeline.Command
		want   error
	}{
		{"foreign user", b.id, updateCmd(b, id, 1, ok), pipeline.ErrNotFound},
		{"foreign user stale", b.id, updateCmd(b, id, 9, ok), pipeline.ErrNotFound},
		{"missing user", b.id, updateCmd(b, uuid.New(), 1, ok), pipeline.ErrNotFound},
		{"foreign step", b.id, stepCmd(b, id, 1, "f", ok), pipeline.ErrNotFound},
		{"missing step", b.id, stepCmd(b, uuid.New(), 1, "m", ok), pipeline.ErrNotFound},
		{"B actor in A tx", a.id, foreignActor, authz.ErrForbidden},
		{"unreadable", a.id, updateCmd(stranger, id, 1, ok), pipeline.ErrNotFound},
		{"unreadable stale", a.id, updateCmd(stranger, id, 9, ok), pipeline.ErrNotFound},
		{"stale", a.id, updateCmd(a, id, 9, ok), pipeline.ErrVersionConflict},
		{"invalid", a.id, updateCmd(a, id, 1, map[string]any{"priority": "zz"}), nil},
	}
	texts := map[string]string{}
	for _, c := range cases {
		called := false
		c.cmd.AfterLock = func(context.Context, pgx.Tx) error { called = true; return nil }
		tctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_, err := write(tctx, e, p, c.tenant, c.cmd)
		timedOut := tctx.Err() != nil
		cancel()
		t.Logf("%s: %v", c.name, err)
		if err == nil || called || timedOut || (c.want != nil && !errors.Is(err, c.want)) {
			t.Errorf("%s: err=%v called=%v waited=%v", c.name, err, called, timedOut)
		}
		texts[c.name] = err.Error()
	}
	if texts["foreign user"] != texts["missing user"] || texts["foreign step"] != texts["missing step"] {
		t.Errorf("foreign and missing differ: %v", texts)
	}
}

// A principal who can read but not write never reaches the hook.
func TestAfterLockAdversarialReadOnlyBeforeHook(t *testing.T) {
	e := migrated(t)
	f := seedTenant(t, e)
	id := mustCreate(t, e, newPipeline(e, nil), f, map[string]any{"title": "t"}).RecordID
	readonly(t, e, f)
	called := false
	cmd := updateCmd(f, id, 1, map[string]any{"summary": "x"})
	cmd.AfterLock = func(context.Context, pgx.Tx) error { called = true; return nil }
	_, err := write(context.Background(), e, newPipeline(e, nil), f.id, cmd)
	t.Logf("read-only: %v", err)
	if called || err == nil || errors.Is(err, pipeline.ErrNotFound) {
		t.Errorf("err=%v called=%v", err, called)
	}
}

func readonly(t *testing.T, e env, f tenantFixture) {
	t.Helper()
	inTx(t, e, f.id, func(tx pgx.Tx) error {
		_, err := acltest.Publish(context.Background(), tx, entityKey, authz.Rule{ID: "ro", Ops: []string{authz.OpRead}, Who: authz.Subject{Users: []uuid.UUID{f.principal.PrincipalID}}})
		return err
	})
}
