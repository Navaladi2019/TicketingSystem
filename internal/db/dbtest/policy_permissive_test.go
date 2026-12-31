//go:build integration

package dbtest

import (
	"context"
	"maps"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/db/catalog"
)

// TICK-759: the policy gate compares each policy's PERMISSIVE/RESTRICTIVE
// mode. PostgreSQL ORs PERMISSIVE policies and ANDs RESTRICTIVE ones, so a
// RESTRICTIVE policy that turns PERMISSIVE widens access, and the reverse
// narrows it; both are drift. Each case changes one policy in a rolled-back
// transaction on a freshly migrated database and expects the gate to name
// exactly that policy on its table.
func TestTICK759PolicyGateCatchesPermissiveFlip(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	ctx := context.Background()
	canon := "tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid"
	extraKey := "public.records.records_select_restrictive"
	extra := "CREATE POLICY records_select_restrictive ON records AS %s FOR SELECT TO nava_app USING (" + canon + ")"
	for _, c := range []struct {
		name        string
		ddl         []string
		restrictive map[string]bool // expected RESTRICTIVE besides RestrictivePolicies
		want        string
	}{
		{
			name: "permissive to restrictive",
			ddl: []string{
				"DROP POLICY records_select ON records",
				"CREATE POLICY records_select ON records AS RESTRICTIVE FOR SELECT TO nava_app, nava_worker USING (" + canon + ")",
			},
			want: "records_select on records is RESTRICTIVE, want PERMISSIVE",
		},
		{
			name:        "restrictive to permissive",
			ddl:         []string{strings.Replace(extra, "%s", "PERMISSIVE", 1)},
			restrictive: map[string]bool{extraKey: true},
			want:        "records_select_restrictive on records is PERMISSIVE, want RESTRICTIVE",
		},
		{
			name:        "restrictive as expected",
			ddl:         []string{strings.Replace(extra, "%s", "RESTRICTIVE", 1)},
			restrictive: map[string]bool{extraKey: true},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			tx, err := super.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			for _, s := range c.ddl {
				if _, err := tx.Exec(ctx, s); err != nil {
					t.Fatalf("%s: %v", s, err)
				}
			}
			restrictive := catalog.RestrictivePolicies()
			maps.Copy(restrictive, c.restrictive)
			problems, _, err := catalog.PolicyProblemsExpecting(ctx, tx, restrictive)
			if err != nil {
				t.Fatal(err)
			}
			if c.want == "" {
				for _, p := range problems {
					t.Errorf("unexpected problem: %s", p)
				}
				return
			}
			if len(problems) != 1 || problems[0] != c.want {
				t.Errorf("problems = %q, want [%q]", problems, c.want)
			}
		})
	}
	// The migrated catalogue has no drift.
	problems, _, err := catalog.PolicyProblems(ctx, super)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
}
