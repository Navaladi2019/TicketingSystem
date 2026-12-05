package catalog

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// ADR-004-A3 A3-7 (TICK-1266): C1-C3 without a database. The checks against
// a real catalogue, with each pin drifted, are TestTick1266GatePins in
// internal/db/dbtest.

const (
	paFlags    = "relforcerowsecurity::text"
	paPolicies = "WHEN 'r' THEN 'SELECT'"
	paMembers  = "FROM pg_catalog.pg_auth_members am"
	paTriggers = "t.tgname || ' ' || p.proname"
)

func paGood() map[string][][]any {
	return map[string][][]any{
		paFlags: {{"true true"}},
		paPolicies: {
			{PlatformAuditInsertPolicy + " INSERT permissive {nava_onboard}"},
			{PlatformAuditSelectPolicy + " SELECT permissive {nava_onboard}"},
		},
		paTriggers: {
			{PlatformAuditAppendOnly + " " + PlatformAuditAppendOnly + " O"},
			{PlatformAuditInsertAssert + " " + PlatformAuditInsertAssert + " O"},
		},
	}
}

func TestCIPlatformAudit(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		edit func(map[string][][]any)
		want []string // substrings, one per expected problem
	}{
		{"as migrated", func(map[string][][]any) {}, nil},
		{"absent (run stopped before the migration)", func(r map[string][][]any) { delete(r, paFlags) }, nil},
		{"RLS not forced", func(r map[string][][]any) { r[paFlags] = [][]any{{"true false"}} }, []string{"must ENABLE and FORCE"}},
		{"C1 policy dropped", func(r map[string][][]any) { r[paPolicies] = r[paPolicies][:1] }, []string{"C1: "}},
		{"C1 policy to PUBLIC", func(r map[string][][]any) {
			r[paPolicies] = append(r[paPolicies], []any{"x UPDATE permissive {public}"})
		}, []string{"C1: "}},
		{"C2 member", func(r map[string][][]any) { r[paMembers] = [][]any{{"nava_app"}} }, []string{"C2: nava_app is a member of nava_onboard"}},
		{"C3 guard disabled", func(r map[string][][]any) {
			r[paTriggers] = [][]any{{PlatformAuditAppendOnly + " " + PlatformAuditAppendOnly + " D"}, r[paTriggers][1]}
		}, []string{"C3: trigger " + PlatformAuditAppendOnly}},
		{"C3 assert dropped", func(r map[string][][]any) { r[paTriggers] = r[paTriggers][:1] }, []string{"C3: trigger " + PlatformAuditInsertAssert}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			q := newFakeQ(fault{})
			q.rows = paGood()
			c.edit(q.rows)
			got, err := ciPlatformAudit(context.Background(), q, testManifest(), nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(c.want) {
				t.Fatalf("problems = %q, want %d", got, len(c.want))
			}
			for i, w := range c.want {
				if !strings.Contains(got[i], w) || !strings.HasPrefix(got[i], "CI-A3-7: ") {
					t.Errorf("problem %d = %q, want CI-A3-7 and %q", i, got[i], w)
				}
			}
		})
	}
}

func TestCIPlatformAuditFails(t *testing.T) {
	t.Parallel()
	for _, match := range []string{paFlags, paPolicies, paMembers, paTriggers} {
		q := newFakeQ(fault{match, "query"})
		q.rows = paGood()
		if _, err := ciPlatformAudit(context.Background(), q, testManifest(), nil); !errors.Is(err, errInjected) {
			t.Errorf("%s fails: err = %v, want the injected failure", match, err)
		}
	}
}

func TestPlatformAuditPoliciesAllowListed(t *testing.T) {
	t.Parallel()
	allow := AllowList()
	for key, want := range map[string]Policy{
		"public.platform_audit_log.platform_audit_log_onboard_select": {"SELECT", "nava_onboard", "true", ""},
		"public.platform_audit_log.platform_audit_log_onboard_insert": {"INSERT", "nava_onboard", "", "true"},
	} {
		if got := allow[key]; got != want {
			t.Errorf("AllowList()[%s] = %q, want %q", key, got, want)
		}
	}
	n := 0
	for key := range allow {
		if strings.HasPrefix(key, PlatformAuditTable+".") {
			n++
		}
	}
	if n != 2 || PlatformAuditRole != "nava_onboard" {
		t.Errorf("%d allow-listed policies on %s, want 2", n, PlatformAuditTable)
	}
}
