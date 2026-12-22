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
	tsAbandon  = "conname = 'tenants_state_check'"
	tsSource   = "SELECT p.prosrc"
	tsConfig   = "p.prosecdef"
)

// Deparsed tenants_state_check after and before 20261222020000.
const (
	stateCheckAbandoned = "CHECK ((state = ANY (ARRAY['provisioning'::text, 'active'::text, 'suspended'::text, 'abandoned'::text])))"
	stateCheckBefore    = "CHECK ((state = ANY (ARRAY['provisioning'::text, 'active'::text, 'suspended'::text])))"
)

func tenantStateGood() map[string][][]any {
	rows := map[string][][]any{tsDue: {{"state_version"}}, tsAbandon: {{stateCheckAbandoned}},
		tsSource: {{StateTransitionSource}}, tsConfig: {{stateTransitionConfig}}}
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
	const textChanged = "CI-D3: function public.tenants_state_transition() text is "
	const configChanged = "CI-D3: function public.tenants_state_transition() runs as "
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
		// TICK-1522 (ADR-018 D9): the function's text, with the trigger
		// still enabled and unchanged.
		{"function text from CRLF checkout", func(r map[string][][]any) {
			r[tsSource][0][0] = strings.ReplaceAll(StateTransitionSource, "\n", "\r\n")
		}, ""},
		{"function admits active to abandoned", func(r map[string][][]any) {
			r[tsSource][0][0] = strings.Replace(StateTransitionSource, "OLD.state = 'provisioning' AND NEW.state = 'abandoned'",
				"OLD.state IN ('provisioning', 'active') AND NEW.state = 'abandoned'", 1)
		}, textChanged},
		{"function returns NEW always", func(r map[string][][]any) { r[tsSource][0][0] = "\nBEGIN\n    RETURN NEW;\nEND\n" }, textChanged},
		{"function missing", func(r map[string][][]any) { delete(r, tsSource) }, "CI-D3: function public.tenants_state_transition() is missing"},
		{"before the abandon migration, any text", func(r map[string][][]any) {
			r[tsAbandon][0][0] = stateCheckBefore
			r[tsSource][0][0] = "anything"
			r[tsConfig][0][0] = "true"
		}, ""},
		// Fail closed: only a CHECK that exists and lacks 'abandoned' turns
		// the pins off; a dropped one keeps them on.
		{"state check dropped keeps the pins", func(r map[string][][]any) {
			delete(r, tsAbandon)
			r[tsSource][0][0] = "anything"
		}, textChanged},
		{"function SECURITY DEFINER", func(r map[string][][]any) {
			r[tsConfig][0][0] = strings.Replace(stateTransitionConfig, "false", "true", 1)
		}, configChanged},
		{"function search_path changed", func(r map[string][][]any) {
			r[tsConfig][0][0] = "false search_path=public, pg_catalog"
		}, configChanged},
		{"function search_path reset", func(r map[string][][]any) { r[tsConfig][0][0] = "false" }, configChanged},
		{"function config missing", func(r map[string][][]any) { delete(r, tsConfig) }, "CI-D3: function public.tenants_state_transition() is missing"},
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
	for _, match := range []string{tsDue, tsTriggers, tsAbandon, tsSource, tsConfig} {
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

// TICK-1522 (ADR-018 D9): the four cancel policies are pinned TO nava_onboard,
// own tenant; before the migration only email_domain_release is, in its
// provisioning form.
func TestAbandonPoliciesPinned(t *testing.T) {
	t.Parallel()
	own := func(col string) string { return TenantPred(col) }
	abandoned := "(tenant_id IN ( SELECT tenants.id\n   FROM tenants\n  WHERE (tenants.state = 'abandoned'::text)))"
	want := map[string]Policy{
		"public.tenants.tenants_abandon": {"UPDATE", "nava_onboard",
			"(" + own("id") + " AND (state = 'provisioning'::text))", "(" + own("id") + " AND (state = 'abandoned'::text))"},
		"public.tenant_email_domain.email_domain_release":       {"DELETE", "nava_onboard", "(" + own("tenant_id") + " AND " + abandoned + ")", ""},
		"public.tenant_identity_binding.binding_release":        {"DELETE", "nava_onboard", "(" + own("tenant_id") + " AND " + abandoned + ")", ""},
		"public.tenant_identity_binding.binding_onboard_select": {"SELECT", "nava_onboard", own("tenant_id"), ""},
	}
	pinned := PinnedTenantPolicies()
	for key, p := range want {
		if pinned[key] != p {
			t.Errorf("%s = %+v, want %+v", key, pinned[key], p)
		}
	}
	before := beforeAbandon(pinned)
	for key := range want {
		_, ok := before[key]
		if key == "public.tenant_email_domain.email_domain_release" {
			if !ok || !strings.Contains(before[key].Qual, "'provisioning'::text") {
				t.Errorf("before the migration %s = %+v, want the provisioning form", key, before[key])
			}
			continue
		}
		if ok {
			t.Errorf("before the migration %s is pinned", key)
		}
	}
	if !strings.Contains(pinned["public.tenant_email_domain.email_domain_release"].Qual, "'abandoned'::text") {
		t.Error("beforeAbandon changed the pinned map it was given")
	}
}
