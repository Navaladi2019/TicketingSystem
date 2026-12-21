package catalog

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// The substring that names each of ciTenantState's queries to fakeQ.
const (
	tsDue      = "a.attname = 'state_version'"
	tsTriggers = "pg_get_triggerdef(t.oid)"
)

func tenantStateGood() map[string][][]any {
	rows := map[string][][]any{tsDue: {{"state_version"}}}
	for _, want := range tenantStateTriggers() {
		rows[tsTriggers] = append(rows[tsTriggers], []any{want})
	}
	return rows
}

func TestCITenantState(t *testing.T) {
	t.Parallel()
	edit := func(i int, from, to string) func(map[string][][]any) {
		return func(r map[string][][]any) {
			r[tsTriggers][i][0] = strings.Replace(r[tsTriggers][i][0].(string), from, to, 1)
		}
	}
	const transition = "CI-D3: trigger tenants_state_transition on public.tenants is "
	const suspended = "CI-D3: trigger tenants_access_two_person_suspended_guard on public.tenants is "
	cases := []struct {
		name string
		edit func(map[string][][]any)
		want string // prefix of the one expected problem, "" for none
	}{
		{"as migrated", func(map[string][][]any) {}, ""},
		{"run stopped before the migration", func(r map[string][][]any) { clear(r) }, ""},
		{"transition dropped", func(r map[string][][]any) { r[tsTriggers] = r[tsTriggers][1:] }, transition + "missing"},
		{"transition disabled", edit(0, " O 19", " D 19"), transition + `"`},
		{"transition AFTER", edit(0, " O 19", " O 17"), transition + `"`},
		{"transition on state only", edit(0, "state,state_version", "state"), transition + `"`},
		{"transition exempts superusers", edit(0, "[]", "[(NOT is_superuser)]"), transition + `"`},
		{"transition calls another function", edit(0, "public.tenants_state_transition()", "public.other()"), transition + `"`},
		{"suspended guard dropped", func(r map[string][][]any) { r[tsTriggers] = r[tsTriggers][:1] }, suspended + "missing"},
		{"suspended guard disabled", edit(1, " O 19", " D 19"), suspended + `"`},
		{"suspended guard for another state", edit(1, "'suspended'", "'provisioning'"), suspended + `"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			q := newFakeQ(fault{})
			q.rows = tenantStateGood()
			c.edit(q.rows)
			got, err := ciTenantState(context.Background(), q, testManifest(), nil)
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

func TestCITenantStateFails(t *testing.T) {
	t.Parallel()
	for _, match := range []string{tsDue, tsTriggers} {
		q := newFakeQ(fault{match, "query"})
		q.rows = tenantStateGood()
		if _, err := Check(context.Background(), q, testManifest(), nil); !errors.Is(err, errInjected) {
			t.Errorf("%s fails: err = %v, want the injected failure", match, err)
		}
	}
}

// TICK-1489 (ADR-016 D1): the list policies admit nava_tenant_list alone,
// read-only.
func TestTenantListPoliciesAllowListed(t *testing.T) {
	t.Parallel()
	want := Policy{Cmd: "SELECT", Roles: "nava_tenant_list", Qual: "true"}
	for _, key := range []string{"public.tenants.tenants_list", "public.tenant_email_domain.email_domain_list"} {
		if got := AllowList()[key]; got != want {
			t.Errorf("%s = %+v, want %+v", key, got, want)
		}
	}
	for key, p := range AllowList() {
		if strings.Contains(p.Roles, "nava_tenant_list") && p != want {
			t.Errorf("%s admits nava_tenant_list as %+v", key, p)
		}
	}
}
