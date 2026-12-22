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

// stateTransitionFn is the function tenants_state_transition calls.
const stateTransitionFn = "public.tenants_state_transition()"

// StateTransitionSource is the body of tenants_state_transition() as
// 20261222020000_tenant_abandon.sql writes it (TICK-1522, ADR-018 D1, D9):
// the four legal state changes. ciTenantState pins it byte for byte, line
// endings aside. Row-level security does not back it up: tenants_suspend's
// USING (active) with tenants_abandon's CHECK (abandoned) would let
// nava_onboard cancel a live tenant, and only this function refuses that.
const StateTransitionSource = `
BEGIN
    IF (OLD.state = 'provisioning' AND NEW.state = 'active')
       OR (OLD.state = 'active' AND NEW.state = 'suspended')
       OR (OLD.state = 'suspended' AND NEW.state = 'active')
       OR (OLD.state = 'provisioning' AND NEW.state = 'abandoned') THEN
        NEW.state_version := OLD.state_version + 1;
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'tenants.state: % to % is not a legal change (ADR-016 D3, ADR-018 D1)', OLD.state, coalesce(NEW.state, 'null')
        USING ERRCODE = 'insufficient_privilege',
              HINT = 'Legal: provisioning to active, active to suspended, suspended to active, provisioning to abandoned. state_version is set by the database.';
END
`

// stateTransitionConfig is the function's prosecdef and proconfig as
// ciTenantState reads them: SECURITY INVOKER and the search_path the
// migration sets, so neither a definer's rights nor a schema planted ahead
// of pg_catalog changes what the pinned text does.
const stateTransitionConfig = "false search_path=pg_catalog, public"

// stateCheckSQL reads tenants_state_check as PostgreSQL deparses it; no row
// when the constraint, or the table, is missing.
const stateCheckSQL = `SELECT pg_catalog.pg_get_constraintdef(c.oid) FROM pg_catalog.pg_constraint c
	WHERE c.conrelid = pg_catalog.to_regclass('public.tenants') AND c.conname = 'tenants_state_check'`

// abandonDue reports whether ADR-018 D9's migration (20261222020000,
// TICK-1522) has run, so its policies and the function pins are due. It
// fails closed: the pins are off only while tenants_state_check exists and
// does not list 'abandoned'. A dropped constraint keeps them on.
func abandonDue(ctx context.Context, q Querier) (bool, error) {
	defs, err := strs(ctx, q, stateCheckSQL)
	if err != nil {
		return false, err
	}
	for _, def := range defs {
		if !strings.Contains(def, "'abandoned'") {
			return false, nil
		}
	}
	return true, nil
}

// ciTenantState is ADR-016 D3's pin: both triggers are present, enabled and
// unchanged; and, once ADR-018 D9's migration has run, the transition
// function's text is StateTransitionSource and it runs as
// stateTransitionConfig. The policies that let nava_onboard write
// tenants.state do not bound it alone, because permissive policies combine with OR. Due once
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
	abandoned, err := abandonDue(ctx, q)
	if err != nil || !abandoned {
		return out, err
	}
	src, err := strs(ctx, q, `SELECT p.prosrc FROM pg_catalog.pg_proc p WHERE p.oid = pg_catalog.to_regprocedure($1)`, stateTransitionFn)
	if err != nil {
		return nil, err
	}
	switch {
	case len(src) == 0:
		out = append(out, "CI-D3: function "+stateTransitionFn+" is missing")
	case strings.ReplaceAll(src[0], "\r\n", "\n") != StateTransitionSource:
		out = append(out, fmt.Sprintf("CI-D3: function %s text is %q, want StateTransitionSource (%q)", stateTransitionFn, src[0], StateTransitionSource))
	}
	cfg, err := strs(ctx, q, `SELECT concat_ws(' ', p.prosecdef::text, pg_catalog.array_to_string(p.proconfig, ','))
		FROM pg_catalog.pg_proc p WHERE p.oid = pg_catalog.to_regprocedure($1)`, stateTransitionFn)
	if err != nil {
		return nil, err
	}
	switch {
	case len(cfg) == 0:
		if len(src) != 0 {
			out = append(out, "CI-D3: function "+stateTransitionFn+" is missing")
		}
	case cfg[0] != stateTransitionConfig:
		out = append(out, fmt.Sprintf("CI-D3: function %s runs as %q (prosecdef, proconfig), want %q", stateTransitionFn, cfg[0], stateTransitionConfig))
	}
	return out, nil
}
