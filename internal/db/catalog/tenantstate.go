package catalog

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
)

// tenantsTable is the tenants table, schema-qualified.
const tenantsTable = "public.tenants"

// tenantStateTriggers are the triggers ADR-016 D3 needs on tenants, each as
// ciTenantState reads it: name, function, tgenabled, tgtype (19 is BEFORE
// UPDATE FOR EACH ROW), the UPDATE OF columns and the WHEN clause.
//
//   - tenants_state_transition allows only the legal state changes, for every
//     role, so it has no WHEN.
//   - tenants_access_two_person_suspended_guard keeps the operator's
//     two-person override off a suspended tenant, which tenants_suspend and
//     tenants_reactivate together would admit.
func tenantStateTriggers() []string {
	return []string{
		"tenants_state_transition public.tenants_state_transition() O 19 state,state_version []",
		"tenants_access_two_person_suspended_guard public.tenants_access_two_person_suspended_guard() O 19 access_two_person " +
			"[((old.state = 'suspended'::text) AND (CURRENT_USER = 'nava_onboard'::name))]",
	}
}

// ciTenantState is ADR-016 D3's pin: both triggers are present, enabled and
// unchanged. The policies that let nava_onboard write tenants.state do not
// bound it alone, because permissive policies combine with OR. Due once
// tenants has state_version, so a run that stops before that migration passes
// and a run that lost a trigger and its function does not.
func ciTenantState(ctx context.Context, q Querier, _ *grants.Manifest, _ *GlobalTables) ([]string, error) {
	due, err := strs(ctx, q, `SELECT a.attname::text FROM pg_catalog.pg_attribute a
		WHERE a.attrelid = pg_catalog.to_regclass($1) AND a.attname = 'state_version' AND NOT a.attisdropped`, tenantsTable)
	if err != nil || len(due) == 0 {
		return nil, err
	}
	got, err := strs(ctx, q, `SELECT concat_ws(' ', t.tgname, `+funcSig("n", "p")+`, t.tgenabled, t.tgtype,
		       (SELECT string_agg(a.attname, ',' ORDER BY a.attname) FROM pg_catalog.pg_attribute a
		        WHERE a.attrelid = t.tgrelid AND a.attnum = ANY (t.tgattr)),
		       '[' || coalesce(substring(pg_catalog.pg_get_triggerdef(t.oid) FROM ' WHEN \((.*)\) EXECUTE FUNCTION '), '') || ']')
		FROM pg_catalog.pg_trigger t JOIN pg_catalog.pg_proc p ON p.oid = t.tgfoid
		     JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
		WHERE t.tgrelid = pg_catalog.to_regclass($1) AND NOT t.tgisinternal ORDER BY 1`, tenantsTable)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, want := range tenantStateTriggers() {
		if slices.Contains(got, want) {
			continue
		}
		name, _, _ := strings.Cut(want, " ")
		found := "missing"
		if i := slices.IndexFunc(got, func(g string) bool { return strings.HasPrefix(g, name+" ") }); i >= 0 {
			found = fmt.Sprintf("%q", got[i])
		}
		out = append(out, fmt.Sprintf("CI-D3: trigger %s on %s is %s, want %q", name, tenantsTable, found, want))
	}
	return out, nil
}
