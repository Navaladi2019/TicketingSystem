//go:build integration

// TICK-1422 (ADR-012-A1 A1-12, OQ1): the platform operator's override of the
// two-person rule, as nava_app and nava_onboard against real PostgreSQL.

package server_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

const twoPersonOnSQL = "SELECT count(*) FROM tenants WHERE id = $1 AND access_two_person"

func TestTick1422OperatorOverride(t *testing.T) {
	e := &tpEnv{etEnv: newPatchEnv(t)}
	e.setTwoPerson(t, e.a.id, true)
	e.setTwoPerson(t, e.b.id, true)
	pool := roleLoginPool(t, "nava_onboard", 2)
	off := func(tenant uuid.UUID) error {
		return onboard.DisableTwoPerson(t.Context(), e.pool, pool, onboard.TwoPersonOff{
			Tenant: tenant, Operator: identity.Operator{PrincipalID: "op-1422"}, Reason: "only one admin left",
		})
	}
	entries := func() []platformtest.Entry {
		t.Helper()
		out, err := platformtest.Entries(t.Context(), e.super, subjects.PlatformTenant, e.a.id.String())
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	refused := func(what string, tenant uuid.UUID) {
		t.Helper()
		before := len(entries())
		if err := off(tenant); !errors.Is(err, onboard.ErrNotOneAdmin) {
			t.Errorf("%s: error = %v, want ErrNotOneAdmin", what, err)
		}
		if n := e.count(t, twoPersonOnSQL, e.a.id); n != 1 || len(entries()) != before {
			t.Errorf("%s: a refused override wrote", what)
		}
	}
	refused("unknown tenant", uuid.New())
	second := e.addAdmin(t, e.a, "bob")
	refused("two admins", e.a.id)

	// An integration in the admin group approves nothing, so it is not counted.
	e.sql(t, "UPDATE principals SET kind = 'integration' WHERE id = $1", second)
	before := len(entries())
	if err := off(e.a.id); err != nil {
		t.Fatalf("one admin user: %v", err)
	}
	if e.count(t, twoPersonOnSQL, e.a.id) != 0 || e.count(t, twoPersonOnSQL, e.b.id) != 1 {
		t.Error("want the rule off for tenant A and on for tenant B")
	}
	got := entries()
	if len(got) != before+1 {
		t.Fatalf("platform entries = %d, want %d", len(got), before+1)
	}
	last := got[len(got)-1]
	if last.Action != "update" || last.ActorSystem != "operator:op-1422" {
		t.Errorf("entry = %+v", last)
	}
	if !strings.Contains(last.Detail, "only one admin left") {
		t.Errorf("detail = %s", last.Detail)
	}
}

// What the database allows nava_onboard, whatever the code does.
func TestTick1422OnboardRoleOnTenants(t *testing.T) {
	e := &tpEnv{etEnv: newPatchEnv(t)}
	e.setTwoPerson(t, e.a.id, true)
	e.setTwoPerson(t, e.b.id, true)
	pool := roleLoginPool(t, "nava_onboard", 2)
	inA := func(fn func(context.Context, pgx.Tx) error) error {
		return tenancy.InTenantTx(t.Context(), pool, e.a.id, func(tx pgx.Tx) error { return fn(t.Context(), tx) })
	}
	code := func(err error) string {
		var pg *pgconn.PgError
		if errors.As(err, &pg) {
			return pg.Code
		}
		return ""
	}

	// No platform entry: the commit fails.
	err := inA(func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE tenants SET access_two_person = false WHERE id = $1", e.a.id)
		return err
	})
	if code(err) != "23514" {
		t.Errorf("update without an entry: %v, want 23514", err)
	}
	if e.count(t, twoPersonOnSQL, e.a.id) != 1 {
		t.Error("the rule was turned off without an entry")
	}

	// An update naming no tenant reaches the transaction's row alone.
	if err := inA(func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "UPDATE tenants SET access_two_person = false")
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			t.Errorf("rows = %d, want 1", tag.RowsAffected())
		}
		return platformtest.Append(ctx, tx, subjects.PlatformTenant, e.a.id.String(), "update")
	}); err != nil {
		t.Fatalf("update with an entry: %v", err)
	}
	if e.count(t, twoPersonOnSQL, e.b.id) != 1 {
		t.Error("tenant B's row changed")
	}

	// An active tenant cannot be moved back: the state guard skips the row.
	err = inA(func(ctx context.Context, tx pgx.Tx) error {
		if err := platformtest.Tenant(ctx, tx, "update", e.a.id); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, "UPDATE tenants SET state = 'provisioning' WHERE id = $1", e.a.id)
		if err == nil && tag.RowsAffected() != 0 {
			t.Errorf("active to provisioning: %d rows, want 0", tag.RowsAffected())
		}
		return err
	})
	if err != nil || e.count(t, "SELECT count(*) FROM tenants WHERE id = $1 AND state = 'active'", e.a.id) != 1 {
		t.Errorf("active to provisioning: %v, want no error and the tenant still active", err)
	}
}
