package catalog

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/lineage"
	"github.com/Navaladi2019/TicketingSystem/internal/datesweep/deadchain"
)

// Policy is one row of pg_policies as the allow-list guard compares it: the
// command, the sorted roles and the deparsed USING and WITH CHECK ("" when
// absent).
type Policy struct{ Cmd, Roles, Qual, Check string }

// TenantPred is the deparsed tenant predicate on column col.
func TenantPred(col string) string {
	return "(" + col + " = (NULLIF(current_setting('app.tenant_id'::text, true), ''::text))::uuid)"
}

// BindingLookupRoles are the roles binding_lookup lets read every tenant's
// binding: tenant resolution (nava_app), group sync's tenant list
// (nava_groupsync) and, since TICK-1070 (PLAN-011-A2 D-11A2-2), the N-hat_e
// refresh job's tenant list (nava_worker, column tenant_id only through
// db/grants.yaml). Editing it needs CTO sign-off (PLAN-001 D-P10).
const BindingLookupRoles = "nava_app,nava_groupsync,nava_worker"

// AllowList is ADR-001 A.3: the only policies that do not test app.tenant_id,
// keyed on schema.table.name and each pinned to its command, roles and exact
// predicates (T09, TICK-64). The key carries the table because PostgreSQL
// names policies per table: a copy of binding_lookup on records is not
// binding_lookup. Editing it needs CTO sign-off (PLAN-001 D-P10).
func AllowList() map[string]Policy {
	pending := "((dispatched_at IS NULL) AND (dead_at IS NULL))"
	refExpired := "(closed_at < (now() - '30 days'::interval))"
	keyExpired := "(expires_at < now())"
	challengeExpired := "(created_at < (now() - '24:00:00'::interval))"
	periodExpired := "(period_end < (now() - '2 days'::interval))"
	return map[string]Policy{
		"public.outbox.outbox_relay_select":                {"SELECT", "nava_relay", "true", ""},
		"public.outbox.outbox_relay_update":                {"UPDATE", "nava_relay", pending, "true"},
		"public.tenant_identity_binding.binding_lookup":    {"SELECT", BindingLookupRoles, "true", ""},
		"public.tenant_identity_binding.binding_onboard":   {"INSERT", "nava_onboard", "", "(tenant_id IN ( SELECT tenants.id\n   FROM tenants\n  WHERE (tenants.state = 'provisioning'::text)))"},
		"public.idempotency_keys.idempotency_purge":        {"DELETE", "nava_purge", keyExpired, ""},
		"public.idempotency_keys.idempotency_purge_select": {"SELECT", "nava_purge", keyExpired, ""},
		"public.outbox.outbox_purge":                       {"DELETE", "nava_purge", outboxPurgeable, ""},
		"public.outbox.outbox_purge_select":                {"SELECT", "nava_purge", outboxPurgeable, ""},
		"public.workflow_ref.workflow_ref_purge":           {"DELETE", "nava_purge", refExpired, ""},
		"public.workflow_ref.workflow_ref_purge_select":    {"SELECT", "nava_purge", "true", ""},
		// P5-34f (TICK-590): R17's predicate, shared with the chain:reseed gate.
		"public.audit_chain_head.audit_chain_head_purge_select": {"SELECT", "nava_purge", lineage.PolicyQual, ""},
		// P19-02 (TICK-1575, ADR-019 D11): the chain-dead alert's predicate,
		// shared with the date-sweep restart route.
		"public.date_sweep_head.date_sweep_head_purge_select": {"SELECT", "nava_purge", deadchain.PolicyQual, ""},
		// P6-10 (TICK-675, ADR-005 §4.3): period counters past the 2-day grace.
		"public.record_counters.record_counters_purge":        {"DELETE", "nava_purge", periodExpired, ""},
		"public.record_counters.record_counters_purge_select": {"SELECT", "nava_purge", periodExpired, ""},
		// TICK-1534 (ADR-017-E2 E2-1): sign-in challenges a day old, and expired
		// bot proofs and sessions, of every tenant; keys and expiry columns only.
		"public.external_challenge.external_challenge_purge":        {"DELETE", "nava_purge", challengeExpired, ""},
		"public.external_challenge.external_challenge_purge_select": {"SELECT", "nava_purge", challengeExpired, ""},
		"public.external_bot_proof.external_bot_proof_purge":        {"DELETE", "nava_purge", keyExpired, ""},
		"public.external_bot_proof.external_bot_proof_purge_select": {"SELECT", "nava_purge", keyExpired, ""},
		"public.external_session.external_session_purge":            {"DELETE", "nava_purge", keyExpired, ""},
		"public.external_session.external_session_purge_select":     {"SELECT", "nava_purge", keyExpired, ""},
		// TICK-1639 (ADR-017-E2 E2-1): expired company sign-ins under way.
		"public.external_login_state.external_login_state_purge":        {"DELETE", "nava_purge", keyExpired, ""},
		"public.external_login_state.external_login_state_purge_select": {"SELECT", "nava_purge", keyExpired, ""},
		// TICK-1348 (ADR-012-E6 E6-5, D-13-19): the AI's texts and the runs' keys,
		// of every tenant's runs that ended and whose retention is over.
		// agent_run_purge_select holds that test; the others ask for such a run.
		"public.tenant_ai_settings.tenant_ai_settings_purge_select": {"SELECT", "nava_purge", "true", ""},
		"public.agent_run.agent_run_purge_select":                   {"SELECT", "nava_purge", agentRunPurgeable, ""},
		"public.agent_run_key.agent_run_key_purge":                  {"DELETE", "nava_purge", ofPurgeableRun("agent_run_key"), ""},
		"public.agent_run_key.agent_run_key_purge_select":           {"SELECT", "nava_purge", ofPurgeableRun("agent_run_key"), ""},
		"public.agent_payload.agent_payload_purge":                  {"DELETE", "nava_purge", ofPurgeableRun("agent_payload"), ""},
		"public.agent_payload.agent_payload_purge_select":           {"SELECT", "nava_purge", ofPurgeableRun("agent_payload"), ""},
		"public.agent_turn.agent_turn_purge":                        emptiesOnly("agent_turn", "content"),
		"public.agent_turn.agent_turn_purge_select":                 {"SELECT", "nava_purge", ofPurgeableRun("agent_turn"), ""},
		"public.agent_action.agent_action_purge":                    emptiesOnly("agent_action", "target"),
		"public.agent_action.agent_action_purge_select":             {"SELECT", "nava_purge", ofPurgeableRun("agent_action"), ""},
		"public.ai_suggestion.ai_suggestion_purge":                  emptiesOnly("ai_suggestion", "payload"),
		"public.ai_suggestion.ai_suggestion_purge_select":           {"SELECT", "nava_purge", ofPurgeableRun("ai_suggestion"), ""},
		// TICK-1534 (ADR-017 D3): nava_portal finds the tenant of a live host,
		// before any tenant is set; host and tenant_id only (db/grants.yaml).
		"public.portal_address.portal_address_lookup": {"SELECT", "nava_portal", "(retired_at IS NULL)", ""},
		// TICK-1489 (ADR-016 D1): the operator's tenant list. Only
		// nava_tenant_list, in the columns db/grants.yaml lists.
		"public.tenants.tenants_list":                  {"SELECT", "nava_tenant_list", "true", ""},
		"public.tenant_email_domain.email_domain_list": {"SELECT", "nava_tenant_list", "true", ""},
		// TICK-1664 (ADR-023 D14): key rotation, every tenant. Of a secret it
		// reads the four columns ciRekey pins, never the value.
		"public.tenant_secret.tenant_secret_rekey_select":         {"SELECT", RekeyRole, "true", ""},
		"public.tenant_secret_key.tenant_secret_key_rekey_select": {"SELECT", RekeyRole, "true", ""},
		"public.tenant_secret_key.tenant_secret_key_rekey_insert": {"INSERT", RekeyRole, "", "true"},
		"public.tenant_secret_key.tenant_secret_key_rekey_delete": {"DELETE", RekeyRole, "true", ""},
		// TICK-1266 (ADR-004-A3 A3-6, A3-7 C1): the platform audit sink has no
		// tenant; only nava_onboard reads and appends (PlatformAuditPolicies).
		PlatformAuditTable + "." + PlatformAuditSelectPolicy: {"SELECT", PlatformAuditRole, "true", ""},
		PlatformAuditTable + "." + PlatformAuditInsertPolicy: {"INSERT", PlatformAuditRole, "", "true"},
	}
}

// agentRunPurgeable is the deparsed USING of agent_run_purge_select (TICK-1348,
// ADR-012-E6 E6-5): the run ended, and its tenant's retention, 30 days without a
// settings row, is over.
const agentRunPurgeable = `((closed_at + make_interval(days => COALESCE(( SELECT s.turn_text_retention_days
   FROM tenant_ai_settings s
  WHERE (s.tenant_id = agent_run.tenant_id)), 30))) <= now())`

// ofPurgeableRun is the deparsed test that nava_purge can see the row's run,
// which agent_run_purge_select decides.
func ofPurgeableRun(table string) string {
	return "(EXISTS ( SELECT 1\n   FROM agent_run r\n  WHERE ((r.tenant_id = " + table + ".tenant_id) AND (r.id = " + table + ".run_id))))"
}

// emptiesOnly is the policy that lets nava_purge set column to NULL on the rows
// of such a run, and do nothing else.
func emptiesOnly(table, column string) Policy {
	return Policy{"UPDATE", "nava_purge", "((" + column + " IS NOT NULL) AND " + ofPurgeableRun(table) + ")", "(" + column + " IS NULL)"}
}

// PinnedTenantPolicies are the tenant policies whose predicate adds a state
// test to the tenant predicate (the onboarding path), keyed as AllowList.
// tenants_onboard_two_person (TICK-1422) lets the operator override set
// access_two_person on its own active tenant, and keep it active.
// tenants_suspend and tenants_reactivate (TICK-1489, ADR-016 D3) let the
// operator suspend and reactivate it; ciTenantState pins the triggers that
// bound what these update policies add up to.
// email_domain_onboard (T18a) lets nava_onboard claim email domains only for
// its own tenant while it is provisioning, as binding_onboard binds one;
// email_domain_release (TICK-280) frees them, since TICK-1522 (ADR-018 D9)
// only once the tenant is abandoned. tenants_abandon (TICK-1522) lets the
// operator cancel its own provisioning tenant; binding_release deletes that
// abandoned tenant's binding, and binding_onboard_select shows the DELETE
// the binding's tenant_id, own tenant only. ciTenantState pins the trigger
// function that keeps tenants_suspend's USING with tenants_abandon's CHECK
// from cancelling a live tenant.
// pending_invite_insert and pending_invite_reinvite (T252a) do the same for
// the invites InviteUser writes (security finding 1 on PR #164).
// entity_definitions_onboard and entity_definition_versions_onboard (P3-02,
// TICK-340) let onboarding seed its own provisioning tenant's entity types.
// audit_log_onboard_insert and audit_log_onboard_select (ADR-004 R12,
// P5-11) are generated by internal/db/audited from db/audited-tables.yaml
// while nava_onboard writes an audited table: onboarding appends, and its
// commit check reads, its own provisioning tenant's entries only.
// tenant_admin_group_delete_tombstoned and tenant_auditor_group_delete_
// tombstoned (ADR-004-E5 D5, TICK-534) let group sync delete its own
// tenant's admins or auditors pointer only once the group it names is
// tombstoned; the outer columns are qualified with the pointer table (N1).
// audit_chain_head_onboard_insert and outbox_onboard_seal_insert (P5-33,
// TICK-441, ADR-001-A6.2) let onboarding seed the chain head and the first
// audit.seal start row (outbox: that kind only) while the tenant is
// provisioning.
// groups_insert_onboard_auditors, groups_select_onboard_auditors and
// tenant_auditor_group_insert_active (P5-23, TICK-568) let onboarding's
// upgrade reconcile write an active tenant's auditors group and pointer
// once, and read only that group.
// audit_log_limits_onboard_insert and audit_log_limits_onboard_select
// (TICK-751, AR-TICK-916-01) let the operator route, as nava_onboard, write
// and read back the tenant_limits entries of an active tenant, whose limits
// row only nava_onboard writes.
// audit_log_connection_onboard_insert and audit_log_connection_onboard_select
// (ADR-017-E2 E2-2, TICK-1639) do the same for the operator's company
// sign-ins, external_connection.
// schema_backfills_insert_app_pending (PLAN-010 D-10-11, TICK-916) lets the
// publish transaction insert its tenant's schema backfill job only as a fresh
// pending row: no counts, never started or finished.
// principals_groupsync_select, principals_insert and principals_update
// (ADR-017 D2, TICK-1510) keep outside users (kind external) out of group
// sync's reach. principals_external_select, principals_external_insert and
// principals_external_update (ADR-017 D3, TICK-1534) are the reverse: they let
// nava_portal read and create, and nava_app update, outside users only.
// principals_external_address_update and external_identity_address_update
// (ADR-017-E5 E5-3, TICK-1836) let nava_portal save a changed address, only of
// people who sign in at a company.
// group_members_insert and org_unit_members_insert (TICK-1534) refuse an
// outside user as a member. Since TICK-1684 (ADR-025) these five name the
// kinds they admit, user and integration, so group sync neither sees nor
// changes an app's account, and none is a member of a group or an org unit.
// principals_app_insert and principals_app_update (TICK-1684) let nava_app
// create and change accounts of kind app only.
// workflow_ref_update_app (ADR-024 D11, ADR-024-E1 E1-5, TICK-1957) lets
// nava_app update only its own tenant's open runs, and close one only as
// stopped, at now(). A second UPDATE policy for nava_app on workflow_ref would
// undo that, and this guard accepts one with the plain tenant test:
// TestTICK1957OneAppUpdatePolicy counts them.
// agent_run_app_stop (ADR-024-E1 E1-5) and ai_suggestion_app_decide
// (ADR-012-A3), both TICK-1348, do the same for an agent's run and for a
// suggestion: stop an open run at now(), decide an open suggestion before it
// expires. TestTICK1348OneAppUpdatePolicy counts them. agent_run_insert and
// ai_suggestion_insert let nava_worker insert only an open row.
// agent_run_key_open_run (ADR-012-E6 E6-4) is RESTRICTIVE: it narrows
// agent_run_key_insert to runs that are open.
func PinnedTenantPolicies() map[string]Policy {
	return pinnedTenantPolicies()
}

// pinnedRequires names, for a listed policy that a later table's migration
// creates on an older table, that later table: the policy is due once the
// later table has policies, so a run that stops before that migration does
// not report it missing.
//
//nolint:gochecknoglobals // read-only, set once
var pinnedRequires = map[string]string{
	"public.audit_log.audit_log_limits_onboard_insert":     "public.tenant_limits",
	"public.audit_log.audit_log_limits_onboard_select":     "public.tenant_limits",
	"public.audit_log.audit_log_connection_onboard_insert": "public.external_connection",
	"public.audit_log.audit_log_connection_onboard_select": "public.external_connection",
	"public.principals.principals_external_select":         portalDueTable,
	"public.principals.principals_external_insert":         portalDueTable,
	"public.principals.principals_external_update":         portalDueTable,
	"public.principals.principals_external_address_update": portalDueTable,
	"public.workflow_ref.workflow_ref_update_app":          walkLogDueTable,
}

// walkLogDueTable is the table whose policies show that 20261230020000
// (TICK-1957) has run: the next migration creates it.
const walkLogDueTable = "public.workflow_walk_log"

// portalDueTable is the table whose policies show that the portal tables'
// migration (20261224100000, TICK-1534) has run.
const portalDueTable = "public.external_identity"

// pinnedNarrows names, for a pinned policy that a later table's migration
// narrowed from the plain tenant predicate, that later table: the plain form
// passes only until the later table has policies.
//
//nolint:gochecknoglobals // read-only, set once
var pinnedNarrows = map[string]string{
	"public.group_members.group_members_insert":       portalDueTable,
	"public.org_unit_members.org_unit_members_insert": portalDueTable,
	"public.workflow_ref.workflow_ref_update_app":     walkLogDueTable,
}

// pinnedRequiresFunction is pinnedRequires for a migration that creates no
// table: the policy is due once the function the same migration creates
// exists (TICK-1422).
//
//nolint:gochecknoglobals // read-only, set once
var pinnedRequiresFunction = map[string]string{
	"public.tenants.tenants_onboard_two_person": "public.tenants_access_two_person_operator_audit_check()",
	// TICK-1489. A run that lost the function too fails ciTenantState.
	"public.tenants.tenants_suspend":               "public.tenants_state_transition()",
	"public.tenants.tenants_reactivate":            "public.tenants_state_transition()",
	"public.tenants.tenants_list":                  "public.tenants_state_transition()",
	"public.tenant_email_domain.email_domain_list": "public.tenants_state_transition()",
}

// columnGrant is UPDATE on one column, held by a role.
type columnGrant struct{ role, table, column string }

// pinnedRequiresGrant is pinnedRequires for a migration that creates neither a
// table nor a function: the policy is due while its role holds the column
// grant it serves. migrate.Run applies the grants before this gate, and CI-4
// reports a grant of the manifest that is not there, so losing both is
// reported too.
//
//nolint:gochecknoglobals // read-only, set once
var pinnedRequiresGrant = map[string]columnGrant{
	"public.principals.principals_external_address_update":      {"nava_portal", "public.principals", "email"},
	"public.external_identity.external_identity_address_update": {"nava_portal", "public.external_identity", "email_domain"},
}

// held reports whether the role holds g. No answer, or no such role, table or
// column, counts as yes, so the policy is still reported missing.
func (g columnGrant) held(ctx context.Context, q Querier) (bool, error) {
	rows, err := q.Query(ctx, `SELECT pg_catalog.has_column_privilege(r.oid, a.attrelid, a.attnum, 'UPDATE')
		FROM pg_catalog.pg_roles r, pg_catalog.pg_attribute a
		WHERE r.rolname = $1 AND a.attrelid = pg_catalog.to_regclass($2) AND a.attname = $3`, g.role, g.table, g.column)
	if err != nil {
		return false, err
	}
	held, err := pgx.CollectRows(rows, pgx.RowTo[bool])
	return len(held) == 0 || held[0], err
}

// functionExists reports whether the function with signature fn exists. No
// answer counts as yes, so the policy is still reported missing.
func functionExists(ctx context.Context, q Querier, fn string) (bool, error) {
	rows, err := q.Query(ctx, "SELECT to_regprocedure($1) IS NOT NULL", fn)
	if err != nil {
		return false, err
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[bool])
	return len(found) == 0 || found[0], err
}

func pinnedTenantPolicies() map[string]Policy {
	own := TenantPred("id")
	and := func(state string) string { return "(" + own + " AND (state = '" + state + "'::text))" }
	provisioning := "(tenant_id IN ( SELECT tenants.id\n   FROM tenants\n  WHERE (tenants.state = 'provisioning'::text)))"
	ownProvisioning := "(" + TenantPred("tenant_id") + " AND " + provisioning + ")"
	ownAbandoned := "(" + TenantPred("tenant_id") + " AND (tenant_id IN ( SELECT tenants.id\n   FROM tenants\n  WHERE (tenants.state = 'abandoned'::text))))"
	ownTombstoned := func(table string) string {
		return "(" + TenantPred("tenant_id") + " AND (EXISTS ( SELECT 1\n   FROM groups g\n  WHERE ((g.tenant_id = " + table +
			".tenant_id) AND (g.id = " + table + ".group_id) AND (g.deleted_at IS NOT NULL)))))"
	}
	// P5-23 (TICK-568): nava_onboard creates the auditors group of an active
	// tenant that has none, and only that group (migration 20261104191200).
	active := " AND (tenant_id IN ( SELECT t.id\n   FROM tenants t\n  WHERE (t.state = 'active'::text)))"
	auditorsPath := " AND (path = (('/t/'::text || (tenant_id)::text) || '/auditors'::text))"
	// ADR-017 D2 (TICK-1510), ADR-025 (TICK-1684): a tenant's staff and
	// integrations, so neither its outside users nor its apps.
	staff := "(" + TenantPred("tenant_id") + " AND (" + staffKinds + "))"
	// TICK-1684: a tenant's app and agent accounts only.
	app := "(" + TenantPred("tenant_id") + " AND (kind = 'app'::text))"
	// ADR-017 D3 (TICK-1534): a tenant's outside users only.
	external := "(" + TenantPred("tenant_id") + " AND (kind = 'external'::text))"
	companyIdentity := "(" + TenantPred("tenant_id") + " AND (method = 'oidc'::text))"
	companyPerson := "(" + TenantPred("tenant_id") + " AND (kind = 'external'::text) AND (EXISTS ( SELECT 1\n   FROM external_identity i\n" +
		"  WHERE ((i.tenant_id = principals.tenant_id) AND (i.principal_id = principals.id) AND (i.method = 'oidc'::text)))))"
	auditorsActive := TenantPred("tenant_id") + auditorsPath + active
	openRun := "(" + TenantPred("tenant_id") + " AND (closed_at IS NULL))"
	openOrStoppedNow := "(" + TenantPred("tenant_id") +
		" AND (((closed_at IS NULL) AND (outcome IS NULL)) OR ((closed_at = now()) AND (outcome = 'stopped'::text))))"
	return map[string]Policy{
		"public.groups.groups_insert_onboard_auditors": {"INSERT", "nava_onboard", "", "(" + auditorsActive +
			" AND (NOT (EXISTS ( SELECT 1\n   FROM tenant_auditor_group p\n  WHERE (p.tenant_id = groups.tenant_id)))))"},
		"public.groups.groups_select_onboard_auditors": {"SELECT", "nava_onboard", "(" + auditorsActive + ")", ""},
		"public.tenant_auditor_group.tenant_auditor_group_insert_active": {"INSERT", "nava_onboard", "", "(" + TenantPred("tenant_id") + active +
			" AND (EXISTS ( SELECT 1\n   FROM groups g\n  WHERE ((g.tenant_id = tenant_auditor_group.tenant_id) AND (g.id = tenant_auditor_group.group_id) AND (g.deleted_at IS NULL)))))"},
		// TICK-751, AR-TICK-916-01: the operator route writes and reads back
		// the tenant_limits entries of its transaction's tenant, any state.
		"public.audit_log.audit_log_limits_onboard_insert": {"INSERT", "nava_onboard", "", "(" + TenantPred("tenant_id") +
			" AND (subject_type = 'tenant_limits'::text))"},
		"public.audit_log.audit_log_limits_onboard_select": {"SELECT", "nava_onboard", "(" + TenantPred("tenant_id") +
			" AND (subject_type = 'tenant_limits'::text))", ""},
		"public.audit_log.audit_log_connection_onboard_insert": {"INSERT", "nava_onboard", "", "(" + TenantPred("tenant_id") +
			" AND (subject_type = 'external_connection'::text))"},
		"public.audit_log.audit_log_connection_onboard_select": {"SELECT", "nava_onboard", "(" + TenantPred("tenant_id") +
			" AND (subject_type = 'external_connection'::text))", ""},
		"public.principals.principals_groupsync_select": {"SELECT", "nava_groupsync", staff, ""},
		"public.principals.principals_insert":           {"INSERT", "nava_groupsync", "", staff},
		"public.principals.principals_update":           {"UPDATE", "nava_groupsync", staff, staff},
		"public.principals.principals_app_insert":       {"INSERT", "nava_app", "", app},
		"public.principals.principals_app_update":       {"UPDATE", "nava_app", app, app},
		"public.principals.principals_external_select":  {"SELECT", "nava_portal", external, ""},
		"public.principals.principals_external_insert":  {"INSERT", "nava_portal", "", external},
		"public.principals.principals_external_update":  {"UPDATE", "nava_app", external, external},
		// ADR-017-E5 E5-3 (TICK-1836): the address a company sign-in brings.
		"public.principals.principals_external_address_update":      {"UPDATE", "nava_portal", companyPerson, companyPerson},
		"public.external_identity.external_identity_address_update": {"UPDATE", "nava_portal", companyIdentity, companyIdentity},
		"public.group_members.group_members_insert":                 {"INSERT", "nava_groupsync", "", memberOfKind("group_members", staffKinds)},
		"public.org_unit_members.org_unit_members_insert":           {"INSERT", "nava_groupsync", "", memberOfKind("org_unit_members", staffKinds)},
		"public.workflow_ref.workflow_ref_update_app":               {"UPDATE", "nava_app", openRun, openOrStoppedNow},
		// TICK-1348: an agent's run and its suggestions.
		"public.agent_run.agent_run_app_stop": {"UPDATE", "nava_app", openRun, "(" + TenantPred("tenant_id") +
			" AND (status = 'cancelled'::text) AND (closed_at = now()))"},
		"public.agent_run.agent_run_insert": {"INSERT", "nava_worker", "", "(" + TenantPred("tenant_id") +
			" AND (status = 'starting'::text))"},
		"public.ai_suggestion.ai_suggestion_insert": {"INSERT", "nava_worker", "", "(" + TenantPred("tenant_id") +
			" AND (status = 'pending'::text))"},
		"public.ai_suggestion.ai_suggestion_app_decide": {"UPDATE", "nava_app", "(" + TenantPred("tenant_id") +
			" AND (status = 'pending'::text) AND (expires_at > now()))", "(" + TenantPred("tenant_id") +
			" AND (status = ANY (ARRAY['accepted'::text, 'rejected'::text])) AND (decided_by IS NOT NULL) AND (decided_at = now()))"},
		"public." + agentRunKeyOpenRun: {"INSERT", "nava_worker", "", "(EXISTS ( SELECT 1\n   FROM agent_run r\n" +
			"  WHERE ((r.tenant_id = agent_run_key.tenant_id) AND (r.id = agent_run_key.run_id) AND (r.closed_at IS NULL))))"},
		// PLAN-010 D-10-11 (TICK-916): publish queues a fresh schema backfill
		// job as nava_app, and only a fresh one (ADR-009 D1).
		"public.schema_backfills.schema_backfills_insert_app_pending": {"INSERT", "nava_app", "", "(" + TenantPred("tenant_id") +
			" AND (state = 'pending'::text) AND (rewritten = 0) AND (skipped = 0) AND (failed = 0) AND (started_at IS NULL) AND (finished_at IS NULL))"},
		"public.tenants.tenants_onboard_insert":                                {"INSERT", "nava_onboard", "", and("provisioning")},
		"public.tenants.tenants_activate":                                      {"UPDATE", "nava_onboard", and("provisioning"), and("active")},
		"public.tenants.tenants_onboard_two_person":                            {"UPDATE", "nava_onboard", and("active"), and("active")},
		"public.tenants.tenants_suspend":                                       {"UPDATE", "nava_onboard", and("active"), and("suspended")},
		"public.tenants.tenants_reactivate":                                    {"UPDATE", "nava_onboard", and("suspended"), and("active")},
		"public.tenant_email_domain.email_domain_onboard":                      {"INSERT", "nava_onboard", "", ownProvisioning},
		"public.tenants.tenants_abandon":                                       {"UPDATE", "nava_onboard", and("provisioning"), and("abandoned")},
		"public.tenant_email_domain.email_domain_release":                      {"DELETE", "nava_onboard", ownAbandoned, ""},
		"public.tenant_identity_binding.binding_release":                       {"DELETE", "nava_onboard", ownAbandoned, ""},
		"public.tenant_identity_binding.binding_onboard_select":                {"SELECT", "nava_onboard", TenantPred("tenant_id"), ""},
		"public.pending_invite.pending_invite_insert":                          {"INSERT", "nava_onboard", "", ownProvisioning},
		"public.pending_invite.pending_invite_reinvite":                        {"UPDATE", "nava_onboard", ownProvisioning, ownProvisioning},
		"public.groups.groups_insert_onboard":                                  {"INSERT", "nava_onboard", "", ownProvisioning},
		"public.groups.groups_select_onboard":                                  {"SELECT", "nava_onboard", ownProvisioning, ""},
		"public.tenant_admin_group.tenant_admin_group_insert":                  {"INSERT", "nava_onboard", "", ownProvisioning},
		"public.tenant_admin_group.tenant_admin_group_select_onboard":          {"SELECT", "nava_onboard", ownProvisioning, ""},
		"public.tenant_auditor_group.tenant_auditor_group_insert":              {"INSERT", "nava_onboard", "", ownProvisioning},
		"public.tenant_admin_group.tenant_admin_group_delete_tombstoned":       {"DELETE", "nava_groupsync", ownTombstoned("tenant_admin_group"), ""},
		"public.tenant_auditor_group.tenant_auditor_group_delete_tombstoned":   {"DELETE", "nava_groupsync", ownTombstoned("tenant_auditor_group"), ""},
		"public.entity_definitions.entity_definitions_onboard":                 {"INSERT", "nava_onboard", "", ownProvisioning},
		"public.entity_definition_versions.entity_definition_versions_onboard": {"INSERT", "nava_onboard", "", ownProvisioning},
		"public.audit_log.audit_log_onboard_insert":                            {"INSERT", "nava_onboard", "", ownProvisioning},
		"public.audit_log.audit_log_onboard_select":                            {"SELECT", "nava_onboard", ownProvisioning, ""},
		"public.audit_chain_head.audit_chain_head_onboard_insert":              {"INSERT", "nava_onboard", "", ownProvisioning},
		"public.outbox.outbox_onboard_seal_insert":                             {"INSERT", "nava_onboard", "", "(" + TenantPred("tenant_id") + " AND " + provisioning + " AND (kind = 'audit.seal'::text))"},
	}
}

// beforeAbandon is pinned as it was before 20261222020000 (TICK-1522): the
// three policies it creates are not listed, so one that exists anyway is
// judged as any other policy, and email_domain_release frees a provisioning
// tenant's domains. PolicyProblems uses it while abandonDue is false, so a
// run that stops before that migration passes.
func beforeAbandon(pinned map[string]Policy) map[string]Policy {
	out := maps.Clone(pinned)
	delete(out, "public.tenants.tenants_abandon")
	delete(out, "public.tenant_identity_binding.binding_release")
	delete(out, "public.tenant_identity_binding.binding_onboard_select")
	release := out["public.tenant_email_domain.email_domain_release"]
	release.Qual = "(" + TenantPred("tenant_id") + " AND (tenant_id IN ( SELECT tenants.id\n   FROM tenants\n  WHERE (tenants.state = 'provisioning'::text))))"
	out["public.tenant_email_domain.email_domain_release"] = release
	return out
}

// testsTenant reports whether p scopes every clause its command uses by
// exactly the tenant predicate on col: USING for SELECT and DELETE, WITH
// CHECK for INSERT, both for UPDATE. Other text, a missing clause or an extra
// one does not count, so neither "current_setting(...) IS NOT NULL" nor
// WITH CHECK (true) passes.
func testsTenant(p Policy, col string) bool {
	want := TenantPred(col)
	switch p.Cmd {
	case "SELECT", "DELETE":
		return p.Qual == want && p.Check == ""
	case "INSERT":
		return p.Qual == "" && p.Check == want
	case "UPDATE":
		return p.Qual == want && p.Check == want
	}
	return false
}

// RestrictivePolicies are the policies that must be AS RESTRICTIVE, keyed as
// AllowList; every other platform policy must be PERMISSIVE (TICK-759).
// PostgreSQL ORs the PERMISSIVE policies of a command and ANDs the
// RESTRICTIVE ones, so a RESTRICTIVE policy that turns PERMISSIVE widens who
// sees a row. The one there is refuses a secret key for an agent's run that has
// ended (TICK-1348, ADR-012-E6 E6-4). Editing it needs CTO sign-off (PLAN-001
// D-P10).
func RestrictivePolicies() map[string]bool {
	return map[string]bool{"public." + agentRunKeyOpenRun: true}
}

// agentRunKeyOpenRun is the table and name of the RESTRICTIVE policy.
const agentRunKeyOpenRun = "agent_run_key.agent_run_key_open_run"

// PolicyProblems is the allow-list guard (CI-1, I1). It reports every policy
// in a platform schema that is FOR ALL or TO PUBLIC, a policy name used more
// than once, a policy whose PERMISSIVE/RESTRICTIVE mode is not the one
// RestrictivePolicies gives it, an allow-listed or pinned policy that differs
// from its pinned form or is missing, and any other policy whose predicate is
// not exactly the tenant predicate. Policies are matched on
// schema.table.name. untested lists, by that key, the policies that do not
// test app.tenant_id.
func PolicyProblems(ctx context.Context, q Querier) (problems, untested []string, err error) {
	return PolicyProblemsExpecting(ctx, q, RestrictivePolicies())
}

// PolicyProblemsExpecting is PolicyProblems with the policies expected AS
// RESTRICTIVE given, keyed as AllowList; the gate tests use it to check a
// RESTRICTIVE policy that turns PERMISSIVE.
func PolicyProblemsExpecting(ctx context.Context, q Querier, restrictive map[string]bool) (problems, untested []string, err error) {
	// Asked before the policy query: one connection runs one query at a time.
	due, err := abandonDue(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	allow, pinned := AllowList(), PinnedTenantPolicies()
	if !due {
		pinned = beforeAbandon(pinned)
	}
	kindApp, err := kindAppDue(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	if !kindApp {
		pinned = beforeKindApp(pinned)
	}
	taken, err := signalTakenDue(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	if !taken {
		allow = beforeSignalTaken(allow)
	}
	rows, err := q.Query(ctx, `
		SELECT schemaname::text, tablename::text, policyname::text, permissive, cmd, roles::text[], coalesce(qual, ''), coalesce(with_check, '')
		FROM pg_catalog.pg_policies WHERE `+platformSchema("schemaname")+` ORDER BY policyname`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	tablesOf := map[string][]string{}
	plain := map[string]string{} // a pinnedNarrows policy in its plain form -> the problem once it is due
	for rows.Next() {
		var schema, table, name, mode string
		var roles []string
		var p Policy
		if err := rows.Scan(&schema, &table, &name, &mode, &p.Cmd, &roles, &p.Qual, &p.Check); err != nil {
			return nil, nil, err
		}
		slices.Sort(roles)
		p.Roles = strings.Join(roles, ",")
		key := schema + "." + table + "." + name
		seen[key] = true
		tablesOf[name] = append(tablesOf[name], schema+"."+table)
		if p.Cmd == "ALL" {
			problems = append(problems, fmt.Sprintf("%s on %s is FOR ALL", name, table))
		}
		if want := expectedMode(restrictive[key]); mode != want {
			problems = append(problems, fmt.Sprintf("%s on %s is %s, want %s", name, table, mode, want))
		}
		if slices.Contains(roles, "public") {
			problems = append(problems, fmt.Sprintf("%s on %s is TO PUBLIC", name, table))
		}
		if want, ok := allow[key]; ok {
			untested = append(untested, key)
			if p != want {
				problems = append(problems, fmt.Sprintf("%s (allow-listed) = %q, want %q", name, p, want))
			}
			continue
		}
		if want, ok := pinned[key]; ok {
			if p != want {
				problem := fmt.Sprintf("%s = %q, want %q", name, p, want)
				if pinnedNarrows[key] != "" && p.Roles == want.Roles && p.Cmd == want.Cmd && testsTenant(p, tenantKey(schema, table)) {
					plain[key] = problem
				} else {
					problems = append(problems, problem)
				}
			}
			continue
		}
		col := tenantKey(schema, table)
		if !testsTenant(p, col) {
			untested = append(untested, key)
			problems = append(problems, fmt.Sprintf("%s on %s %q does not test exactly %s and is not on the allow-list",
				name, table, p, TenantPred(col)))
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	for name, tables := range tablesOf {
		if len(tables) > 1 {
			slices.Sort(tables)
			problems = append(problems, fmt.Sprintf("%s is used by more than one policy, on %s", name, strings.Join(tables, ", ")))
		}
	}
	// A listed policy is missing when its table has policies but not this
	// one. A table with none is not there yet (a run that stops before the
	// migration that creates it, TICK-916) or, under the forced RLS CI-1
	// requires, refuses every role: neither opens a path to tenant rows.
	withPolicies := map[string]bool{}
	for _, tables := range tablesOf {
		for _, tbl := range tables {
			withPolicies[tbl] = true
		}
	}
	for key, problem := range plain {
		if withPolicies[pinnedNarrows[key]] {
			problems = append(problems, problem)
		}
	}
	// An expected RESTRICTIVE policy that is dropped removes the AND it put
	// on its table's PERMISSIVE policies: it is missing like a listed one
	// (security finding 1 on PR #1128).
	expectedRestrictive := make(map[string]Policy, len(restrictive))
	for key, r := range restrictive {
		if r {
			expectedRestrictive[key] = Policy{}
		}
	}
	var missing []string
	for _, m := range []map[string]Policy{allow, pinned, expectedRestrictive} {
		for key := range m {
			parts := strings.SplitN(key, ".", 3)
			table := ""
			if len(parts) == 3 {
				table = parts[0] + "." + parts[1]
			}
			// A policy the migration of another table creates is due once
			// that table has policies.
			if dep, ok := pinnedRequires[key]; ok {
				table = dep
			}
			if !seen[key] && withPolicies[table] {
				missing = append(missing, key)
			}
		}
	}
	for _, key := range missing {
		if fn, ok := pinnedRequiresFunction[key]; ok {
			due, err := functionExists(ctx, q, fn)
			if err != nil {
				return nil, nil, err
			}
			if !due {
				continue
			}
		}
		if grant, ok := pinnedRequiresGrant[key]; ok {
			due, err := grant.held(ctx, q)
			if err != nil {
				return nil, nil, err
			}
			if !due {
				continue
			}
		}
		problems = append(problems, key+" is missing")
	}
	slices.Sort(problems)
	slices.Sort(untested)
	return problems, untested, nil
}

// expectedMode is pg_policies.permissive for a policy that is, or is not,
// expected AS RESTRICTIVE.
func expectedMode(restrictive bool) string {
	if restrictive {
		return "RESTRICTIVE"
	}
	return "PERMISSIVE"
}
