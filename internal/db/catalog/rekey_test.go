package catalog

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

// The substring that names each of ciRekey's queries to fakeQ.
const (
	rkDue      = "to_regclass('public.tenant_secret')"
	rkHeld     = "a.attrelid = 'public.tenant_secret'::pg_catalog.regclass"
	rkPolicies = "= ANY (roles) ORDER BY 1"
)

func rekeyGood() map[string][][]any {
	return map[string][][]any{
		rkDue:  {{"due"}},
		rkHeld: {{"SELECT (id)"}, {"SELECT (kind)"}, {"SELECT (tenant_id)"}, {"SELECT (version)"}},
		rkPolicies: {
			{"public.tenant_secret.tenant_secret_rekey_select"}, {"public.tenant_secret_key.tenant_secret_key_rekey_delete"},
			{"public.tenant_secret_key.tenant_secret_key_rekey_insert"}, {"public.tenant_secret_key.tenant_secret_key_rekey_select"},
		},
	}
}

// ADR-023 D14: nava_rekey's four policies are allow-listed, one per table and
// command, TO it alone.
func TestRekeyPoliciesAllowListed(t *testing.T) {
	t.Parallel()
	want := map[string]Policy{
		"public.tenant_secret.tenant_secret_rekey_select":         {"SELECT", "nava_rekey", "true", ""},
		"public.tenant_secret_key.tenant_secret_key_rekey_select": {"SELECT", "nava_rekey", "true", ""},
		"public.tenant_secret_key.tenant_secret_key_rekey_insert": {"INSERT", "nava_rekey", "", "true"},
		"public.tenant_secret_key.tenant_secret_key_rekey_delete": {"DELETE", "nava_rekey", "true", ""},
	}
	got := map[string]Policy{}
	for key, p := range AllowList() {
		if strings.Contains(p.Roles, "nava_rekey") || strings.HasPrefix(key, "public.tenant_secret") || strings.HasPrefix(key, "public.tenant_adapter") {
			got[key] = p
		}
	}
	if len(got) != len(want) {
		t.Errorf("allow-listed = %+v, want %+v", got, want)
	}
	for key, p := range want {
		if got[key] != p {
			t.Errorf("%s = %+v, want %+v", key, got[key], p)
		}
	}
}

func TestCIRekey(t *testing.T) {
	t.Parallel()
	const held = "CI-K3: nava_rekey holds "
	for _, c := range []struct {
		name string
		edit func(map[string][][]any)
		want string // prefix of the one expected problem, "" for none
	}{
		{"as migrated", func(map[string][][]any) {}, ""},
		{"run stopped before the migration", func(r map[string][][]any) { clear(r) }, ""},
		{"one more column", func(r map[string][][]any) { r[rkHeld] = append(r[rkHeld], []any{"SELECT (ciphertext)"}) }, held},
		{"one column missing", func(r map[string][][]any) { r[rkHeld] = r[rkHeld][1:] }, held},
		{"no column", func(r map[string][][]any) { delete(r, rkHeld) }, held + "nothing"},
		{"the whole table", func(r map[string][][]any) { r[rkHeld] = append(r[rkHeld], []any{"SELECT"}) }, held},
		{"a fifth policy", func(r map[string][][]any) { r[rkPolicies] = append(r[rkPolicies], []any{"public.records.fifth"}) }, "CI-K3: policy public.records.fifth"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			q := newFakeQ(fault{})
			q.rows = rekeyGood()
			c.edit(q.rows)
			got, err := ciRekey(context.Background(), q, testManifest(), nil)
			if err != nil {
				t.Fatal(err)
			}
			if c.want == "" {
				if len(got) != 0 {
					t.Errorf("problems = %q, want none", got)
				}
				return
			}
			if len(got) != 1 || !strings.HasPrefix(got[0], c.want) {
				t.Errorf("problems = %q, want one starting %q", got, c.want)
			}
		})
	}
}

func TestCIRekeyFails(t *testing.T) {
	t.Parallel()
	for _, match := range []string{rkDue, rkHeld, rkPolicies} {
		q := newFakeQ(fault{match, "query"})
		q.rows = rekeyGood()
		if _, err := Check(context.Background(), q, testManifest(), nil); !errors.Is(err, errInjected) {
			t.Errorf("%s fails: err = %v, want the injected failure", match, err)
		}
	}
	if !slices.IsSorted(rekeySecretPrivileges()) {
		t.Errorf("%q is not sorted", rekeySecretPrivileges())
	}
}
