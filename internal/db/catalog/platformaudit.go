package catalog

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
)

// The platform audit sink (ADR-004-A3, TICK-1266,
// db/migrations/20261204120000_platform_audit_log.sql).
const (
	// PlatformAuditTable is the sink, schema-qualified.
	PlatformAuditTable = "public.platform_audit_log"
	// PlatformAuditRole is the one role that reads and appends to it.
	PlatformAuditRole = "nava_onboard"
	// PlatformAuditSelectPolicy and PlatformAuditInsertPolicy are its two
	// policies, both TO PlatformAuditRole, both on the A.3 allow-list.
	PlatformAuditSelectPolicy = "platform_audit_log_onboard_select"
	PlatformAuditInsertPolicy = "platform_audit_log_onboard_insert"
	// PlatformAuditInsertAssert is the BEFORE INSERT row trigger that pins
	// occurred_at and txid; PlatformAuditAppendOnly the BEFORE UPDATE OR
	// DELETE OR TRUNCATE statement guard (A3-5).
	PlatformAuditInsertAssert = "platform_audit_log_insert_assert"
	PlatformAuditAppendOnly   = "platform_audit_log_append_only"
)

// ciPlatformAudit is ADR-004-A3 A3-7, checked after every migrator run and
// in CI, once the sink exists (a run that stops before its migration has
// none; a full run that lost it fails CI-1, which reads
// db/global-tables.yaml):
//
//   - C1: exactly the two policies, each with polroles = {nava_onboard} and
//     its command, permissive; so nothing for PUBLIC, UPDATE or DELETE. Their
//     predicates are the allow-list's (PolicyProblems).
//   - C2: no member of nava_onboard: a TO nava_onboard policy applies to its
//     members too.
//   - C3: both guard triggers present, on the sink, calling their own
//     function, and enabled with tgenabled = 'O'.
//   - ENABLE and FORCE ROW LEVEL SECURITY, which CI-1 does not check on a
//     global table.
func ciPlatformAudit(ctx context.Context, q Querier, _ *grants.Manifest, _ *GlobalTables) ([]string, error) {
	// No row when the sink does not exist yet.
	flags, err := strs(ctx, q, `SELECT c.relrowsecurity::text || ' ' || c.relforcerowsecurity::text
		FROM pg_catalog.pg_class c WHERE c.oid = pg_catalog.to_regclass($1)`, PlatformAuditTable)
	if err != nil || len(flags) == 0 {
		return nil, err
	}
	var out []string
	bad := func(format string, args ...any) { out = append(out, "CI-A3-7: "+fmt.Sprintf(format, args...)) }
	if flags[0] != "true true" {
		bad("%s must ENABLE and FORCE ROW LEVEL SECURITY (relrowsecurity, relforcerowsecurity = %s)", PlatformAuditTable, flags[0])
	}

	policies, err := strs(ctx, q, `SELECT p.polname || ' ' || CASE p.polcmd WHEN 'r' THEN 'SELECT' WHEN 'a' THEN 'INSERT'
			WHEN 'w' THEN 'UPDATE' WHEN 'd' THEN 'DELETE' ELSE 'ALL' END
		       || ' ' || CASE WHEN p.polpermissive THEN 'permissive' ELSE 'restrictive' END
		       || ' {' || coalesce((SELECT string_agg(n, ',' ORDER BY n) FROM (SELECT CASE WHEN r = 0 THEN 'public'
		                            ELSE pg_catalog.pg_get_userbyid(r)::text END AS n FROM unnest(p.polroles) r) rn), '') || '}'
		FROM pg_catalog.pg_policy p WHERE p.polrelid = pg_catalog.to_regclass($1) ORDER BY 1`, PlatformAuditTable)
	if err != nil {
		return nil, err
	}
	want := []string{
		PlatformAuditInsertPolicy + " INSERT permissive {" + PlatformAuditRole + "}",
		PlatformAuditSelectPolicy + " SELECT permissive {" + PlatformAuditRole + "}",
	}
	if !slices.Equal(policies, want) {
		bad("C1: policies on %s are [%s], want exactly [%s]", PlatformAuditTable, strings.Join(policies, "; "), strings.Join(want, "; "))
	}

	members, err := strs(ctx, q, `SELECT pg_catalog.pg_get_userbyid(am.member)::text FROM pg_catalog.pg_auth_members am
		JOIN pg_catalog.pg_roles r ON r.oid = am.roleid WHERE r.rolname = $1 ORDER BY 1`, PlatformAuditRole)
	if err != nil {
		return nil, err
	}
	for _, m := range members {
		bad("C2: %s is a member of %s, so the %s policies apply to it", m, PlatformAuditRole, PlatformAuditTable)
	}

	triggers, err := strs(ctx, q, `SELECT t.tgname || ' ' || p.proname || ' ' || t.tgenabled::text
		FROM pg_catalog.pg_trigger t JOIN pg_catalog.pg_proc p ON p.oid = t.tgfoid
		WHERE t.tgrelid = pg_catalog.to_regclass($1) AND NOT t.tgisinternal ORDER BY 1`, PlatformAuditTable)
	if err != nil {
		return nil, err
	}
	for _, name := range []string{PlatformAuditAppendOnly, PlatformAuditInsertAssert} {
		w := name + " " + name + " O"
		if !slices.Contains(triggers, w) {
			bad("C3: trigger %s on %s calling %s() and enabled (tgenabled 'O') is missing; triggers are [%s]",
				name, PlatformAuditTable, name, strings.Join(triggers, "; "))
		}
	}
	return out, nil
}
