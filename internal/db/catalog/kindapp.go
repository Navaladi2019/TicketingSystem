package catalog

import (
	"context"
	"maps"
	"strings"
)

// staffKinds is the deparsed test of a principal's kind in the five policies
// that reach staff and integrations only (ADR-025, TICK-1684).
const staffKinds = "kind = ANY (ARRAY['user'::text, 'integration'::text])"

// memberOfKind is the deparsed check of a membership table's INSERT policy:
// the tenant predicate, and a principal of that tenant that passes kindTest.
func memberOfKind(table, kindTest string) string {
	return "(" + TenantPred("tenant_id") + " AND (EXISTS ( SELECT 1\n   FROM principals p\n  WHERE ((p.tenant_id = " + table +
		".tenant_id) AND (p.id = " + table + ".principal_id) AND (p." + kindTest + ")))))"
}

// kindAppDue reports whether 20261231200200 (TICK-1684) has run, so the
// policies it creates and narrows are due. It fails closed, as abandonDue: they
// are not due only while principals_kind_check exists and does not list 'app'.
func kindAppDue(ctx context.Context, q Querier) (bool, error) {
	defs, err := strs(ctx, q, `SELECT pg_catalog.pg_get_constraintdef(c.oid) FROM pg_catalog.pg_constraint c
		WHERE c.conrelid = pg_catalog.to_regclass('public.principals') AND c.conname = 'principals_kind_check'`)
	if err != nil {
		return false, err
	}
	for _, def := range defs {
		if !strings.Contains(def, "'app'") {
			return false, nil
		}
	}
	return true, nil
}

// beforeKindApp is pinned as it was before 20261231200200: nava_app has no
// policy for kind app, and the five policies refuse only outside users.
// PolicyProblems uses it while kindAppDue is false, so a run that stops before
// that migration passes.
func beforeKindApp(pinned map[string]Policy) map[string]Policy {
	const notExternal = "kind <> 'external'::text"
	own := "(" + TenantPred("tenant_id") + " AND (" + notExternal + "))"
	out := maps.Clone(pinned)
	delete(out, "public.principals.principals_app_insert")
	delete(out, "public.principals.principals_app_update")
	out["public.principals.principals_groupsync_select"] = Policy{"SELECT", "nava_groupsync", own, ""}
	out["public.principals.principals_insert"] = Policy{"INSERT", "nava_groupsync", "", own}
	out["public.principals.principals_update"] = Policy{"UPDATE", "nava_groupsync", own, own}
	out["public.group_members.group_members_insert"] = Policy{"INSERT", "nava_groupsync", "", memberOfKind("group_members", notExternal)}
	out["public.org_unit_members.org_unit_members_insert"] = Policy{"INSERT", "nava_groupsync", "", memberOfKind("org_unit_members", notExternal)}
	return out
}
