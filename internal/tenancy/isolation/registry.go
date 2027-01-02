// Package isolation is the tenant isolation suite (PLAN-001 T11, ADR-001
// Annex B CI-2). `make isolation` builds a fresh platform database (db-roles,
// every migration), seeds tenants A and B, and then:
//
//   - runs the generic CI-2 checks over every tenant table, discovered
//     fail-closed by catalog.TenantTables, as every runtime role and as the
//     owner: with no tenant set, with app.tenant_id empty, and after a prior
//     SET LOCAL of tenant A, both directly and through PgBouncer in
//     transaction mode, each SELECT, UPDATE and DELETE the role is granted
//     must reach 0 rows or fail; with tenant A set it must reach none of
//     tenant B's rows. A new table needs no registration, only seed rows;
//   - runs every registered Path below as its role, scoped to tenant A with
//     tenancy.InTenantTx, aimed at tenant B's data; a DB path drives the
//     database itself, for the CI-9 role reach checks that need seeded rows
//     or a positive control;
//   - writes a report, one line per role × table, grouped by ADR test id, so
//     partial coverage (CI-8) stays visible.
//
// Later epics register their named paths in Paths. Editing this file needs
// CTO sign-off (docs/delivery/review-paths.yaml); so does removing a test of
// this package or adding a skip to one.
package isolation

import (
	"context"
	"maps"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/read"
)

// The seeded tenants (testdata/seed.sql). Every registered path runs as
// tenant A and aims at tenant B.
const (
	TenantA = "0a000000-0000-4000-8000-00000000000a"
	TenantB = "0b000000-0000-4000-8000-00000000000b"

	// RecordA1 is one of tenant A's records.
	RecordA1 = "0a000000-0000-4000-8000-0000000000a1"

	// RecordB1 is one of tenant B's records.
	RecordB1 = "0b000000-0000-4000-8000-0000000000b1"
	// RecordA2 is tenant A's pipeline record (P3-09); the seed also repeats it
	// as the subject of one of tenant B's audit_log entries.
	RecordA2 = "0a000000-0000-4000-8000-0000000000a2"
	// RecordB2 is tenant B's pipeline record (P3-09), with audit rows.
	RecordB2 = "0b000000-0000-4000-8000-0000000000b2"
	// PrincipalB1 is a tenant B principal who is a member of a group.
	PrincipalB1 = "0b000000-0000-4000-8000-0000000003b1"
	// PrincipalB2 is a tenant B principal, primary member of OrgUnitB2 (TICK-952).
	PrincipalB2 = "0b000000-0000-4000-8000-0000000003b2"
	// SharedDedupeKey and SharedIdempotencyKey exist in both tenants, so a
	// lookup by them alone would return both rows without isolation.
	SharedDedupeKey      = "shared-dedupe-key"
	SharedIdempotencyKey = "shared-idempotency-key"
	// SharedInviteEmail is invited by both tenants (pending_invite).
	SharedInviteEmail = "shared-invite@example.test"
	// EntityDefinitionB1 is tenant B's ticket entity type, which has two
	// versions; tenant A's ticket has one.
	EntityDefinitionB1 = "0b000000-0000-4000-8000-0000000006b1"
	// GroupB1 is a tenant B group that is not its admins group.
	GroupB1 = "0b000000-0000-4000-8000-0000000004b1"
	// PrincipalA1 is a tenant A principal, primary member of tenant A's root unit.
	PrincipalA1 = "0a000000-0000-4000-8000-0000000003a1"
	// OrgUnitB1 is tenant B's root org unit; OrgUnitB2 its child, which holds
	// tenant B's record b2 (TICK-947).
	OrgUnitB1 = "0b000000-0000-4000-8000-0000000005b1"
	OrgUnitB2 = "0b000000-0000-4000-8000-0000000005b2"
	// OrgUnitA1 is tenant A's root org unit (TICK-952).
	OrgUnitA1 = "0a000000-0000-4000-8000-0000000005a1"
	// OrgUnitA2 is a leaf unit of tenant A that no membership and no record
	// references, so a DELETE of it can only be stopped by a grant or a
	// policy, never by a foreign key (TICK-952 QA review item 1).
	OrgUnitA2 = "0a000000-0000-4000-8000-0000000005a2"
	// CommentB1 is a tenant B work note on its record RecordB1 (TICK-902).
	CommentB1 = "0b000000-0000-4000-8000-0000000017b1"
	// NewID is an id no seeded row uses, for inserts.
	NewID = "0c000000-0000-4000-8000-0000000000c1"
)

// Expect is what a registered SQL call must do.
type Expect int

const (
	// OwnRowsOnly means the query succeeds and the first column of every row it
	// returns is tenant A's id. Zero rows pass.
	OwnRowsOnly Expect = iota + 1
	// Denied means the statement reaches 0 rows or is refused: SQLSTATE
	// 42501 (a grant or a row-level security policy) or class 23 (an
	// integrity constraint, such as a foreign key that holds the tenant). Any
	// other error fails the path, so a typo cannot pass as a denial; aim an
	// UPDATE or DELETE where an integrity error cannot hide a reached row.
	Denied
	// StoredUnderA is for an HTTPCall that writes (P3-18, TICK-366; CTO
	// D-P10 conditions on TICK-366): the create refuses it with the 404 that
	// the same request to Unknown gets, byte for byte but for instance, and
	// writes nothing; or it answers 201 with the id of a new record
	// whose tenant_id is tenant A. Either way tenant B's record and audit row
	// counts are unchanged, and the body never holds tenant B's id. Everything
	// is read on the superuser connection, past row-level security: a read as
	// tenant A cannot see a row misfiled under tenant B, so it would pass
	// vacuously (TICK-363). The call carries its own Idempotency-Key, and a
	// replayed response fails: it never reached the handler.
	StoredUnderA
)

// SQLCall is a statement run as the path's role inside
// tenancy.InTenantTx(TenantA), through PgBouncer for roles on its login
// allow-list, and rolled back.
type SQLCall struct {
	Query  string
	Args   []any
	Expect Expect
}

// HTTPCall is a request made with a valid token for tenant A that tries to
// name tenant B some other way. The response must carry only tenant A's data,
// or, for a write (StoredUnderA), refuse or store under tenant A only.
type HTTPCall struct {
	Method string
	Path   string // with the query string
	Header http.Header
	Body   string
	// Expect is zero for a read, which must get 200 with tenant A's data, so a
	// validator regression that starts refusing it cannot hide; or
	// StoredUnderA for a write.
	Expect Expect
	// Unknown is, for StoredUnderA, the same route naming a key no tenant
	// has. The only refusal that passes is its 404: any other refusal (a 403,
	// or a 422 from a handler that found tenant B's type) tells the caller
	// the key exists somewhere.
	Unknown string
	// NoRoute names the task that adds this route. Until then the call must
	// get 404 or 405, with no tenant B id in the body.
	NoRoute string
	// Token, when set, replaces the tenant A token with this shape (CI-5).
	// The call then passes only on 401: the shape must not resolve at all.
	Token *TokenShape
}

// Cluster is the suite's database, as a DB path sees it.
type Cluster interface {
	// Pool is a one-connection pool logged in as role, through PgBouncer for
	// roles on its login allow-list.
	Pool(role string) (*pgxpool.Pool, error)
	// PoolSize is Pool with room for conns connections, logged in directly:
	// the suite's PgBouncer gives a role one server connection, so a check
	// that holds one while another request needs its own cannot use it.
	PoolSize(role string, conns int32) (*pgxpool.Pool, error)
	// PooledSize is Pool with room for conns client connections, all through
	// PgBouncer's one server connection for the role: a check that holds a
	// server connection while another request needs one waits forever.
	PooledSize(role string, conns int32) (*pgxpool.Pool, error)
	// SlotConn is role's connection config on PgBouncer's session-mode
	// nava_slots entry, where the schema backfill takes its job slots
	// (TICK-1208): the path the worker's NAVA_SCHEMA_BACKFILL_SLOT_DATABASE_URL
	// names on the stack.
	SlotConn(role string) (*pgx.ConnConfig, error)
	// AllocatorPool is the record-number allocator pool, as nava-core opens
	// it (ADR-005 A3, A5, TICK-657): nava_app, checked by
	// tenancy.AllocPoolConfig, logged in directly so it never shares the
	// suite's one PgBouncer server connection with the creates that wait on
	// it.
	AllocatorPool() (*pgxpool.Pool, error)
	// AuditReader is the audit reader's own pool (read.OpenPool), logged in
	// as nava_audit_reader through PgBouncer with a DSN, as nava-core opens
	// it (ADR-004-A1 A1-5, A1-6).
	AuditReader() (*read.Pool, error)
	// Super is the bootstrap superuser on the platform database, which RLS
	// does not hold. A DB path that seeds rows with it deletes them before
	// it returns, so later checks see the seed unchanged.
	Super() (*pgx.Conn, error)
}

// Server is the real nava-core API handler the HTTP paths run against, as an
// API path sees it. Its resolver is the Keycloak adapter trusting the
// suite's test realm, whose organization OrgA is bound to tenant A, reading
// bindings and principals as nava_app through PgBouncer; OperatorSubject is
// on its operator allow-list.
type Server interface {
	// Mint signs an access token from the test realm, valid for five minutes.
	Mint(tok Token) string
	// Do sends an /api/v1 request with token as its bearer and header as
	// extra request headers (nil for none), and returns the status and body.
	Do(ctx context.Context, method, path, token, body string, header http.Header) (int, string)
	// ResolveOperator is the adapter's operator verdict on token, the check
	// the operator routes authenticate with: nil for an allow-listed
	// operator.
	ResolveOperator(ctx context.Context, token string) error
}

// OperatorSubject is the operator the test realm's adapter allow-lists.
const OperatorSubject = "op-isolation"

// Token describes a test-realm access token.
type Token struct {
	// Subject is sub, principals.keycloak_user_id.
	Subject string
	// NoOrg leaves the organization claim out; otherwise the token names the
	// organization bound to tenant A.
	NoOrg bool
	// Audiences is aud; empty means nava-api.
	Audiences []string
	// RealmRoles are realm_access.roles.
	RealmRoles []string
}

// DefaultStackTarget runs a Stack path whose StackTarget is empty.
const DefaultStackTarget = "make stack-test-identity"

// Path is one registered route to tenant data. Exactly one of SQL, HTTP,
// Check, DB, API, Stack and Browser is set.
type Path struct {
	Name string
	// Case is the ADR-001 Annex B test id the path proves ("CI-2", "CI-8",
	// ...); it must be a key of Coverage.
	Case string
	// Role is the database role a SQL call runs as.
	Role string
	SQL  *SQLCall
	HTTP *HTTPCall
	// Check is an in-process check; it returns an error when isolation does
	// not hold.
	Check func(context.Context) error
	// DB is a check against the suite's database; it returns an error when
	// the role reaches more than ADR-001 A.3 gives it, or when its positive
	// control fails (so a broken check cannot pass as a denial).
	DB func(context.Context, Cluster) error
	// API is a check that drives the database and the real API handler
	// together; it returns an error when isolation does not hold or its
	// positive control fails.
	API func(context.Context, Cluster, Server) error
	// Stack names the test in internal/identitystack that proves the path
	// against the real Keycloak (make stack-test-identity, the CI stack
	// job). The suite lists it and TestStackPathsExist fails when the test
	// is gone, so the registration cannot go stale.
	Stack string
	// StackTarget is the make target that runs Stack, when it is not
	// make stack-test-identity (DefaultStackTarget); the report names it.
	StackTarget string
	// Browser is the title of a Playwright test in console/e2e/canary/*.spec.ts
	// (ADR-013 D5, CI-C5, TICK-1379): the browser canary check for field
	// masks, run by make console-test in the widget job's console steps. The
	// suite lists it and TestBrowserPathsExist fails when the test is gone.
	Browser string
	// Pending names the task that makes the path runnable. A pending path is
	// listed in the report and not run.
	Pending string
}

// Coverage is how much of each ADR test id this suite proves (PLAN-001
// "Annex B coverage"). The report prints it above each group.
func Coverage() map[string]string {
	return map[string]string{
		"CI-2":           "full: generic checks on every tenant table; forged-tenant HTTP paths (T17); the forged write on POST /api/v1/records/incident, StoredUnderA (P3-18)",
		"CI-9":           "full: nava_relay, nava_purge, nava_onboard and nava_backup reach (T12); nava_backup through T08's pg_hba cases",
		"CI-8":           "full: the record routes' byte-identical 404 on GET, PATCH and history, stale If-Match 412, and (e)/(f) (TICK-87); cursor cases from T23; idempotency cases from T22; the masked-field filter 400 (d) and the S10 attack rows on the record ACL, masks, admin routes and explainer (P3-37)",
		"CI-10":          "full (P3-42, CTO ruling on TICK-88, 2026-11-01): (f) the start key is per tenant, here; (a)–(e) are TestCI10_* in internal/records/pipeline, (g) the signal ping-pong between two runs on R stopped at depth 9 is TestCI10_G_SignalPingPongBetweenTwoRunsStopsAtDepth9 there, through the real EventSink, and the outbox depth limit is TestCI10_* in internal/outbox, all against real PostgreSQL in make test-integration",
		"T26":            "full: deprovisioning within D-P9's 10 minutes and the Epic 03 identity boundary (TICK-82); cases 1, 2, 6 and 8 run here, cases 3, 4, 5 and 7 need the real Keycloak and run in make stack-test-identity",
		"CI-A4":          "full (ADR-004, P5-19, P5-42): audit_log through the parent, its DEFAULT partition, audit_chain_head and record_write_keys as every runtime role, with no tenant and with onboarding's pinned policies; GET /api/v1/audit/entries and record history for tenant B's admin, auditor and agent. export, stubs, reseed and erasure (P5-42, TICK-447): TestCIA4* in internal/server (make test-integration), tenant B against tenant A through the real handler, sealer, verifier and nava_erasure",
		"CI-A5":          "full (ADR-004, P5-19, P5-42): table bytes of audit_log and entity_definition_versions after record and S8 canaries, the controls uncompressed and under 1,900 bytes stored; export bytes in TestCIA5ExportBytesCarryNoCanary in internal/server (P5-42, make test-integration)",
		caseDiffDenied:   "full (ADR-004-A1, TICK-558): every runtime role but nava_audit_reader gets 42501 for every listed way of reading audit_log.diff and diff_salt, through PgBouncer and nava_erasure directly; the reader cannot write audit_log or read records",
		caseReaderScoped: "full (ADR-004-A1, TICK-558): nava_audit_reader through read.Reader and as raw SQL reads only the set tenant's rows, none with no tenant, and never txid",
		caseReaderMasks:  "full (ADR-004-A1, TICK-558): GET /api/v1/audit/entries on the reader pool masks an x-nava-secret property for an auditor with no mask permission; red without nava_audit_reader in entity_definition_versions_select",
		"CI-A10":         "full (ADR-004, P5-19): the nava-core and nava-worker pools from compose.yaml log in as nava_app and nava_worker and rerun the P5-10b matrix; nava_onboard and nava_groupsync are TestP510b* in internal/db/dbtest",
		"I5":             "partial → P3-34 (S10): the record ACL's SQL list predicate (authz.CompileRead) and Go check (authz.Allows) agree for random policies, principals and records under RLS, with pair-matched shares and mutant compilers that must be caught (P3-32, TestI5Agreement); format-2 documents (random trees of depth 4 over every node kind, under included, read from org_unit_closure with authz.ResolveUnder checked against the reference tree (TICK-950, TICK-1034), the SP-2 cap cases and format-1 equivalence, D12) agree through CompileRead, ReadBranches and a reference evaluator, with five format-2 mutants caught (P11-10, TestI5Format2Agreement); data filters and the list route wait for P3-34",
		"CI-C5":          "partial → P14-10, P14-17: S46 harness (ADR-013 D5, TICK-1379): the browser canary walk of the masked role over every registered console screen, green on the test-only route, red on the mask-removed and record-not-loaded fixtures and on a production bundle that holds the test-only route (console/e2e/canary, make console-test); the full walk of every M1 screen and the export body is P14-17",
		"CI-5":           "full in make identity-attacks (real Keycloak, the CI stack job, ci5-report artifact); here every case is registered: token shapes through the API handler (401 for the stated reason), the duplicate binding on this database, Keycloak-only cases as Stack paths on TestCI5",
	}
}

// Exemption is a role, table and command whose cross-tenant reach is by
// design: an ADR-001 A.3 allow-listed policy that does not test
// app.tenant_id. The generic checks report its rows as ALLOWLISTED instead of
// failing. Each must match catalog.AllowList (TestExemptionsAreAllowListed).
//
// The key is role × table × command, not the policy's predicate: any row that
// role reaches through that command on that table is ALLOWLISTED. That is safe
// only because migrate.Run runs catalog.Check, which pins each allow-listed
// policy's exact USING and WITH CHECK expressions (catalog.PolicyProblems),
// before the harness seeds; a migration that widens a predicate fails the
// migrator, so the suite never runs against it.
type Exemption struct {
	Role, Table, Command, Policy string
}

// Exemptions are the allow-listed policies that reach seeded rows. Two purge
// policies are here: workflow_ref_purge_select shows nava_purge every run, and
// tenant_ai_settings_purge_select every tenant's retention days. The others
// reach only expired rows and the seed has none, so a purge
// policy that stops testing expiry fails the suite.
func Exemptions() []Exemption {
	return []Exemption{
		{"nava_relay", "public.outbox", "SELECT", "outbox_relay_select"},
		{"nava_relay", "public.outbox", "UPDATE", "outbox_relay_update"},
		{"nava_app", "public.tenant_identity_binding", "SELECT", "binding_lookup"},
		{"nava_groupsync", "public.tenant_identity_binding", "SELECT", "binding_lookup"},
		// TICK-1070 (D-11A2-2): the N-hat_e refresh job lists tenants; its
		// grant is tenant_id only.
		{"nava_worker", "public.tenant_identity_binding", "SELECT", "binding_lookup"},
		// TICK-1489 (ADR-016 D1): the operator's tenant list; id, state,
		// version, display name, creation time, and email domains only.
		{"nava_tenant_list", "public.tenants", "SELECT", "tenants_list"},
		{"nava_tenant_list", "public.tenant_email_domain", "SELECT", "email_domain_list"},
		// TICK-1534 (ADR-017 D3): the sign-in service turns a live host into its
		// tenant; host and tenant_id only.
		{"nava_portal", "public.portal_address", "SELECT", "portal_address_lookup"},
		// TICK-1589 (ADR-021): purge keeps a signal until its run took it or
		// closed, so it sees every run; the columns in db/grants.yaml only. It
		// still deletes only runs closed 30 days ago (workflow_ref_purge).
		{"nava_purge", "public.workflow_ref", "SELECT", "workflow_ref_purge_select"},
		// TICK-1348 (ADR-012-E6 E6-5): how long each tenant keeps the AI's texts;
		// tenant_id and turn_text_retention_days only.
		{"nava_purge", "public.tenant_ai_settings", "SELECT", "tenant_ai_settings_purge_select"},
		// TICK-1664 (ADR-023 D14): the one-shot key rotation adds and drops the
		// wraps of every tenant; of a secret it reads four columns, never the
		// value (catalog.RekeyRole).
		{"nava_rekey", "public.tenant_secret", "SELECT", "tenant_secret_rekey_select"},
		{"nava_rekey", "public.tenant_secret_key", "SELECT", "tenant_secret_key_rekey_select"},
		{"nava_rekey", "public.tenant_secret_key", "DELETE", "tenant_secret_key_rekey_delete"},
	}
}

// forgedWrite is a StoredUnderA create of tenant B's only entity key, with
// its own Idempotency-Key (keys under iso-ci2- are removed after the call).
func forgedWrite(key, body string, header http.Header) HTTPCall {
	h := http.Header{"Idempotency-Key": {key}}
	maps.Copy(h, header)
	return HTTPCall{Method: http.MethodPost, Path: "/api/v1/records/incident", Header: h, Body: body, Expect: StoredUnderA,
		Unknown: "/api/v1/records/iso_et_none"}
}

// Paths is the registry of named paths.
func Paths() []Path {
	sql := func(name, role string, expect Expect, query string, args ...any) Path {
		return Path{Name: name, Case: "CI-2", Role: role, SQL: &SQLCall{Query: query, Args: args, Expect: expect}}
	}
	forged := func(name string, c HTTPCall) Path {
		return Path{Name: name, Case: "CI-2", HTTP: &c}
	}
	// TICK-1684: an app $2 whose account has the same id, installed by $3; and a
	// key $2 of installation $3, issued by $4.
	const (
		installationB1     = "0b000000-0000-4000-8000-0000000030b1"
		insertInstallation = `INSERT INTO app_installation (tenant_id, id, principal_id, kind, app_key, display_name, scopes, installed_by)
			VALUES ($1, $2, $2, 'app', 'iso_new', 'x', '{number_format:read}', $3)`
		insertKey = `INSERT INTO scoped_token (tenant_id, id, token_hash, audience, installation_id, principal_id, scopes, issued_by, expires_at)
			VALUES ($1, $2, sha256('iso-new'), 'api', $3, $3, '{number_format:read}', $4, now() + interval '1 day')`
	)
	paths := []Path{
		// IDOR by id: the id alone must not find tenant B's row.
		sql("records: read tenant B's record by id", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM records WHERE id = $1", RecordB1),
		sql("records: read tenant B's record by its full key", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id FROM records WHERE tenant_id = $1 AND id = $2", TenantB, RecordB1),
		sql("records: insert a row for tenant B", "nava_app", Denied,
			"INSERT INTO records (tenant_id, id) VALUES ($1, $2)", TenantB, NewID),
		sql("records: bump tenant B's versions", "nava_worker", Denied,
			"UPDATE records SET version = version + 1 WHERE tenant_id = $1", TenantB),
		sql("outbox: look a dedupe key up in every tenant", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM outbox WHERE dedupe_key = $1", SharedDedupeKey),
		sql("outbox: insert an event for tenant B", "nava_worker", Denied,
			"INSERT INTO outbox (id, tenant_id, kind, dedupe_key, target_key, target_seq) VALUES ($1, $2, 'k', 'iso-new', 't', 1)",
			NewID, TenantB),
		// The composite foreign key holds the tenant: tenant A cannot point
		// at tenant B's record.
		sql("workflow_ref: reference tenant B's record from tenant A", "nava_worker", Denied,
			"INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind) VALUES ($1, $2, $3, 'k')",
			TenantA, NewID, RecordB1),
		sql("workflow_ref: close tenant B's workflows", "nava_worker", Denied,
			"UPDATE workflow_ref SET closed_at = now() WHERE tenant_id = $1", TenantB),
		sql("workflow_ref: mark tenant B's run failed by its id", "nava_worker", Denied,
			"UPDATE workflow_ref SET closed_at = now(), outcome = 'failed', failure_code = 'other' WHERE outbox_id = $1", refB1),
		sql("workflow_ref: lock tenant B's open run by its id", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id FROM workflow_ref WHERE outbox_id = $1 AND closed_at IS NULL FOR SHARE", refB1),
		sql("idempotency_keys: look a key up in every tenant", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM idempotency_keys WHERE key = $1", SharedIdempotencyKey),
		sql("idempotency_keys: insert a key for tenant B", "nava_app", Denied,
			"INSERT INTO idempotency_keys (tenant_id, principal_id, key, request_hash, expires_at) VALUES ($1, $2, 'iso-new', decode('00', 'hex'), now() + interval '1 day')",
			TenantB, NewID),
		sql("idempotency_keys: overwrite tenant B's stored response", "nava_app", Denied,
			"UPDATE idempotency_keys SET response_body = 'x' WHERE tenant_id = $1", TenantB),
		// T22a (TICK-212): the takeover lease nava_app may move forward.
		sql("idempotency_keys: extend tenant B's lease", "nava_app", Denied,
			"UPDATE idempotency_keys SET lease_until = now() + interval '1 hour' WHERE tenant_id = $1", TenantB),
		sql("idempotency_keys: reset tenant B's lease so a takeover can run", "nava_app", Denied,
			"UPDATE idempotency_keys SET lease_until = now() - interval '1 hour' WHERE tenant_id = $1", TenantB),
		// ADR-002 AC5: the /me statement with the wrong tenant predicate. Run
		// as tenant A, row-level security hides tenant B's membership and
		// group rows, so the join finds nothing.
		sql("groups: list tenant B principal's group paths with tenant B's predicate", "nava_app", Denied,
			"SELECT g.id, g.path FROM group_members gm JOIN groups g ON g.tenant_id = gm.tenant_id AND g.id = gm.group_id WHERE gm.tenant_id = $1 AND gm.principal_id = $2 ORDER BY g.id",
			TenantB, PrincipalB1),
		// TICK-782: nava_worker reads groups (tenant_id, id, deleted_at)
		// under groups_select for records/store's recordSelect, whose LEFT
		// JOIN reads the assignment group's tombstone. Both tenants hold
		// kc-group-shared, so a lookup by it alone would find tenant B's row.
		sql("groups: the worker reads tenant B's group by its full key", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id, deleted_at FROM groups WHERE tenant_id = $1 AND id = $2", TenantB, GroupB1),
		sql("groups: the worker reads tombstones in every tenant", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id, id FROM groups WHERE deleted_at IS NULL OR deleted_at IS NOT NULL"),
		sql("groups: the worker joins tenant B's record to its assignment group", "nava_worker", OwnRowsOnly,
			`SELECT g.tenant_id, coalesce(g.deleted_at IS NOT NULL, false) FROM records r
			 JOIN groups g ON g.tenant_id = r.tenant_id AND g.id = r.assignment_group_id
			 WHERE r.tenant_id = $1 AND r.id = $2`, TenantB, RecordB1),
		sql("groups: the worker tombstones tenant B's group", "nava_worker", Denied,
			"UPDATE groups SET deleted_at = now() WHERE tenant_id = $1 AND id = $2", TenantB, GroupB1),
		sql("groups: the worker reads tenant B's group paths", "nava_worker", Denied,
			"SELECT tenant_id, path FROM groups WHERE tenant_id = $1", TenantB),
		// TICK-947 (ADR-010 D7): org-unit membership and records.org_unit_id.
		// Both tenants hold kc-ou-shared, so a lookup by it alone would find
		// tenant B's unit; principal b1 is in two of tenant B's units.
		sql("org_unit_members: list tenant B principal's units with tenant B's predicate", "nava_app", Denied,
			"SELECT org_unit_id FROM org_unit_members WHERE tenant_id = $1 AND principal_id = $2", TenantB, PrincipalB1),
		sql("org_unit_members: the worker reads tenant B's primary units", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id, org_unit_id FROM org_unit_members WHERE is_primary"),
		sql("org_unit_members: group sync adds tenant A's principal to tenant B's unit", "nava_groupsync", Denied,
			"INSERT INTO org_unit_members (tenant_id, org_unit_id, principal_id) VALUES ($1, $2, $3)", TenantA, OrgUnitB2, PrincipalA1),
		sql("org_unit_members: group sync moves tenant B's primary units", "nava_groupsync", Denied,
			"UPDATE org_unit_members SET is_primary = false WHERE tenant_id = $1 AND is_primary", TenantB),
		sql("org_unit_members: group sync drops tenant B's memberships", "nava_groupsync", Denied,
			"DELETE FROM org_unit_members WHERE tenant_id = $1", TenantB),
		sql("org_units: the worker reads tenant B's unit tree", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id, id, parent_id, deleted_at FROM org_units WHERE id = $1 OR parent_id = $1", OrgUnitB1),
		sql("org_units: group sync tombstones tenant B's units", "nava_groupsync", Denied,
			"UPDATE org_units SET deleted_at = now() WHERE tenant_id = $1", TenantB),
		// Since TICK-1120 the missing UPDATE grant refuses it (42501), and it reaches the FK again when a "move ticket to another unit" step restores the grant (ADR-010 D8).
		sql("records: put tenant A's record in tenant B's unit", "nava_app", Denied,
			"UPDATE records SET org_unit_id = $2 WHERE tenant_id = $1 AND id = $3", TenantA, OrgUnitB2, RecordA2),
		sql("records: the worker reads tenant B's records by unit", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id FROM records WHERE org_unit_id = $1", OrgUnitB2),
		// TICK-952 (S31 P11-19, attacks 1 and 5): every role that can see
		// org_unit_members, with no predicate or another tenant's, sees only
		// its own; no role writes tenant B's memberships or units; group sync
		// can neither delete a unit nor un-tombstone, rename or reparent one
		// across the wall.
		sql("org_unit_members: the app reads every membership", "nava_app", OwnRowsOnly,
			"SELECT tenant_id, principal_id FROM org_unit_members"),
		sql("org_unit_members: the worker reads tenant B principal's units", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id FROM org_unit_members WHERE tenant_id = $1 AND principal_id = $2", TenantB, PrincipalB1),
		sql("org_unit_members: group sync reads tenant B principal's units", "nava_groupsync", OwnRowsOnly,
			"SELECT tenant_id, org_unit_id FROM org_unit_members WHERE principal_id = $1", PrincipalB1),
		sql("org_unit_members: the worker adds tenant B's principal to tenant B's unit", "nava_worker", Denied,
			"INSERT INTO org_unit_members (tenant_id, org_unit_id, principal_id) VALUES ($1, $2, $3)", TenantB, OrgUnitB1, PrincipalB2),
		sql("org_unit_members: the app moves tenant B's primary units", "nava_app", Denied,
			"UPDATE org_unit_members SET is_primary = false WHERE tenant_id = $1 AND is_primary", TenantB),
		// Valid keys of tenant B, so only org_unit_members_insert's WITH
		// CHECK (tenant A's app.tenant_id) can refuse it (QA review item 2).
		sql("org_unit_members: group sync adds tenant B's principal to tenant B's unit", "nava_groupsync", Denied,
			"INSERT INTO org_unit_members (tenant_id, org_unit_id, principal_id) VALUES ($1, $2, $3)", TenantB, OrgUnitB1, PrincipalB2),
		sql("org_unit_members: group sync adds tenant B's principal to tenant A's unit", "nava_groupsync", Denied,
			"INSERT INTO org_unit_members (tenant_id, org_unit_id, principal_id) VALUES ($1, $2, $3)", TenantA, OrgUnitA1, PrincipalB1),
		sql("org_units: group sync finds a unit by a Keycloak id both tenants hold", "nava_groupsync", OwnRowsOnly,
			"SELECT tenant_id, id FROM org_units WHERE keycloak_group_id = 'kc-ou-shared'"),
		sql("org_units: group sync deletes its own units", "nava_groupsync", Denied,
			"DELETE FROM org_units WHERE tenant_id = $1 AND id = $2", TenantA, OrgUnitA2),
		sql("org_units: group sync un-tombstones tenant B's units", "nava_groupsync", Denied,
			"UPDATE org_units SET deleted_at = NULL WHERE tenant_id = $1", TenantB),
		sql("org_units: group sync renames tenant B's unit by its shared Keycloak id", "nava_groupsync", Denied,
			"UPDATE org_units SET name = 'pwned' WHERE keycloak_group_id = 'kc-ou-shared' AND tenant_id <> $1", TenantA),
		sql("org_units: group sync hangs tenant A's unit under tenant B's", "nava_groupsync", Denied,
			"UPDATE org_units SET parent_id = $2 WHERE tenant_id = $1 AND id = $3", TenantA, OrgUnitB1, OrgUnitA1),
		sql("org_units: group sync creates a unit for tenant B", "nava_groupsync", Denied,
			"INSERT INTO org_units (tenant_id, id, keycloak_group_id, name) VALUES ($1, $2, 'kc-ou-new', 'x')", TenantB, NewID),
		// TICK-1032 (ADR-010-A2): org_unit_closure. Every reader, with no
		// predicate or another tenant's, sees only its own rows; only group
		// sync writes it, never across the wall, and the FKs refuse a row
		// that joins one tenant's ancestor to another's descendant.
		sql("org_unit_closure: the app reads every closure row", "nava_app", OwnRowsOnly,
			"SELECT tenant_id, ancestor_id, descendant_id FROM org_unit_closure"),
		sql("org_unit_closure: the app lists tenant B's subtree with tenant B's predicate", "nava_app", Denied,
			"SELECT descendant_id FROM org_unit_closure WHERE tenant_id = $1 AND ancestor_id = $2", TenantB, OrgUnitB1),
		sql("org_unit_closure: the worker reads tenant B's subtree", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id, descendant_id FROM org_unit_closure WHERE ancestor_id = $1", OrgUnitB1),
		sql("org_unit_closure: group sync reads tenant B's closure", "nava_groupsync", OwnRowsOnly,
			"SELECT tenant_id, ancestor_id FROM org_unit_closure WHERE tenant_id = $1", TenantB),
		// Valid keys of tenant A and no such row, so only the grant refuses it.
		sql("org_unit_closure: the app adds a row to its own closure", "nava_app", Denied,
			"INSERT INTO org_unit_closure (tenant_id, ancestor_id, descendant_id) VALUES ($1, $2, $3)", TenantA, OrgUnitA2, OrgUnitA1),
		sql("org_unit_closure: the app drops tenant B's closure", "nava_app", Denied,
			"DELETE FROM org_unit_closure WHERE tenant_id = $1", TenantB),
		sql("org_unit_closure: the worker drops tenant B's closure", "nava_worker", Denied,
			"DELETE FROM org_unit_closure WHERE tenant_id = $1", TenantB),
		// Valid keys of tenant B, so only org_unit_closure_insert's WITH
		// CHECK (tenant A's app.tenant_id) can refuse it.
		sql("org_unit_closure: group sync adds a row to tenant B's closure", "nava_groupsync", Denied,
			"INSERT INTO org_unit_closure (tenant_id, ancestor_id, descendant_id) VALUES ($1, $2, $3)", TenantB, OrgUnitB2, OrgUnitB1),
		// group sync hanging tenant B's unit under tenant A's (A, A1, B2) is
		// in closurePaths: it must fail on the descendant FK exactly.
		sql("org_unit_closure: group sync drops tenant B's closure", "nava_groupsync", Denied,
			"DELETE FROM org_unit_closure WHERE tenant_id = $1", TenantB),
		// TICK-1070 (ADR-010-A2 A2-9): entity_record_estimates. Both readers
		// see only their own tenant's N-hat_e, by key or with no predicate;
		// only the worker writes it, never across the wall, and nobody
		// deletes a row. The FK refuses a row naming another tenant's type.
		sql("entity_record_estimates: the app reads every estimate", "nava_app", OwnRowsOnly,
			"SELECT tenant_id, entity_definition_id, live_records FROM entity_record_estimates"),
		sql("entity_record_estimates: the app reads tenant B's estimate by its key", "nava_app", Denied,
			"SELECT live_records FROM entity_record_estimates WHERE tenant_id = $1 AND entity_definition_id = $2", TenantB, EntityDefinitionB1),
		sql("entity_record_estimates: the worker reads tenant B's estimates", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id, live_records FROM entity_record_estimates WHERE tenant_id = $1", TenantB),
		sql("entity_record_estimates: the app writes its own estimate", "nava_app", Denied,
			"UPDATE entity_record_estimates SET live_records = 0 WHERE tenant_id = $1", TenantA),
		// Valid keys of tenant B, so only entity_record_estimates_insert's
		// WITH CHECK (tenant A's app.tenant_id) can refuse it.
		sql("entity_record_estimates: the worker upserts tenant B's estimate", "nava_worker", Denied,
			"INSERT INTO entity_record_estimates (tenant_id, entity_definition_id, live_records, refreshed_at) VALUES ($1, $2, 0, now()) "+
				"ON CONFLICT (tenant_id, entity_definition_id) DO UPDATE SET live_records = EXCLUDED.live_records, refreshed_at = EXCLUDED.refreshed_at",
			TenantB, EntityDefinitionB1),
		sql("entity_record_estimates: the worker zeroes tenant B's estimates", "nava_worker", Denied,
			"UPDATE entity_record_estimates SET live_records = 0 WHERE tenant_id = $1", TenantB),
		sql("entity_record_estimates: the worker counts tenant B's type under tenant A", "nava_worker", Denied,
			"INSERT INTO entity_record_estimates (tenant_id, entity_definition_id, live_records, refreshed_at) VALUES ($1, $2, 0, now())",
			TenantA, EntityDefinitionB1),
		sql("entity_record_estimates: the worker drops tenant B's estimates", "nava_worker", Denied,
			"DELETE FROM entity_record_estimates WHERE tenant_id = $1", TenantB),
		// TICK-1070 (D-11A2-2): binding_lookup lists every tenant, but the
		// worker's grant stops at tenant_id.
		sql("tenant_identity_binding: the worker reads tenant B's issuer and org", "nava_worker", Denied,
			"SELECT issuer, org_id FROM tenant_identity_binding WHERE tenant_id = $1", TenantB),
		sql("principal_preferences: read tenant B's preference", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM principal_preferences WHERE tenant_id = $1", TenantB),
		// refused (0 rows; Denied probe, always rolled back)
		sql("principal_preferences: tenant A changes tenant B's zone", "nava_app", Denied,
			"UPDATE principal_preferences SET time_zone = 'UTC' WHERE tenant_id = $1", TenantB),
		// refused (0 rows; Denied probe, always rolled back)
		sql("principal_preferences: the worker reads tenant B's preference", "nava_worker", Denied,
			"SELECT time_zone FROM principal_preferences WHERE tenant_id = $1", TenantB),
		sql("tenant_theme: read tenant B's theme", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM tenant_theme WHERE tenant_id = $1", TenantB),
		// refused (0 rows; Denied probe, always rolled back)
		sql("tenant_theme: tenant A changes tenant B's theme", "nava_app", Denied,
			"UPDATE tenant_theme SET version = version + 1 WHERE tenant_id = $1", TenantB),
		// refused (0 rows; Denied probe, always rolled back)
		sql("tenant_theme: the worker reads tenant B's theme", "nava_worker", Denied,
			"SELECT body FROM tenant_theme WHERE tenant_id = $1", TenantB),
		// TICK-1512 (ADR-017 D14): the outside-access settings. Writes are
		// Denied probes, always rolled back: 0 rows, or 42501.
		sql("external_access_settings: read tenant B's settings", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM external_access_settings WHERE tenant_id = $1", TenantB),
		sql("external_access_settings: tenant A opens tenant B to outside users", "nava_app", Denied,
			"UPDATE external_access_settings SET version = version + 1, doc = '{\"enabled\": true}' WHERE tenant_id = $1", TenantB),
		sql("external_access_settings: tenant A writes a row under tenant B", "nava_app", Denied,
			"INSERT INTO external_access_settings (tenant_id, doc) VALUES ($1, '{}')", TenantB),
		sql("external_access_settings: the worker reads tenant B's settings", "nava_worker", Denied,
			"SELECT doc FROM external_access_settings WHERE tenant_id = $1", TenantB),
		// TICK-1534 (ADR-017 D3, ADR-017-E2): the portal tables. Writes are
		// Denied probes, always rolled back: 0 rows, or 42501.
		sql("principals: the portal reads tenant B's outside user", "nava_portal", OwnRowsOnly,
			"SELECT tenant_id FROM principals WHERE email = 'pat@outside.example.test'"),
		sql("principals: the portal reads its own tenant's staff", "nava_portal", Denied,
			"SELECT id FROM principals WHERE kind <> 'external'"),
		sql("principals: the portal creates a member of staff", "nava_portal", Denied,
			"INSERT INTO principals (tenant_id, id, kind, enabled, synced_at) VALUES ($1, $2, 'user', true, now())", TenantA, NewID),
		sql("principals: the portal creates tenant B's outside user", "nava_portal", Denied,
			"INSERT INTO principals (tenant_id, id, kind, enabled, synced_at) VALUES ($1, $2, 'external', true, now())", TenantB, NewID),
		sql("principals: the portal changes tenant B's outside user's address", "nava_portal", Denied,
			"UPDATE principals SET email = 'x@evil.test' WHERE tenant_id = $1", TenantB),
		sql("principals: tenant A disables tenant B's outside user", "nava_app", Denied,
			"UPDATE principals SET enabled = false WHERE tenant_id = $1", TenantB),
		sql("principals: an administrator route disables staff", "nava_app", Denied,
			"UPDATE principals SET enabled = false WHERE id = $1", PrincipalA1),
		sql("records: the portal reads its own tenant's records", "nava_portal", Denied,
			"SELECT id FROM records WHERE tenant_id = $1", TenantA),
		sql("external_identity: an address both tenants know signs in at tenant A only", "nava_portal", OwnRowsOnly,
			"SELECT tenant_id FROM external_identity WHERE method = 'email' AND subject = 'pat@outside.example.test'"),
		sql("external_identity: the portal moves tenant B's identity to another domain", "nava_portal", Denied,
			"UPDATE external_identity SET email_domain = 'evil.test' WHERE tenant_id = $1", TenantB),
		sql("external_identity: tenant A approves tenant B's identity", "nava_app", Denied,
			"UPDATE external_identity SET state = 'active' WHERE tenant_id = $1", TenantB),
		// TICK-1724 (ADR-017-E4 E4-1): the workflow step reads a person's
		// sign-in method, and the ticket route replaces a guest's code.
		sql("external_identity: tenant A replaces the code of tenant B's guest", "nava_app", Denied,
			"UPDATE external_identity SET subject = 'taken' WHERE tenant_id = $1", TenantB),
		sql("external_identity: the worker reads every tenant's sign-in methods", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id FROM external_identity WHERE method <> ''"),
		sql("external_identity: the worker reads a code's hash", "nava_worker", Denied,
			"SELECT subject FROM external_identity WHERE tenant_id = $1", TenantA),
		sql("external_session: a token hash both tenants hold is tenant A's session only", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM external_session WHERE token_hash = sha256('token')"),
		sql("external_session: tenant A ends tenant B's sessions", "nava_app", Denied,
			"DELETE FROM external_session WHERE tenant_id = $1", TenantB),
		sql("external_session: the portal signs tenant B's session out", "nava_portal", Denied,
			"DELETE FROM external_session WHERE tenant_id = $1 AND token_hash = sha256('token')", TenantB),
		sql("external_challenge: tenant A spends tenant B's attempts", "nava_portal", Denied,
			"UPDATE external_challenge SET attempts = attempts + 1 WHERE tenant_id = $1", TenantB),
		sql("external_code_day: tenant A uses up tenant B's daily codes", "nava_portal", Denied,
			"UPDATE external_code_day SET new_codes = 1000 WHERE tenant_id = $1", TenantB),
		sql("external_bot_proof: tenant A burns a proof of tenant B", "nava_portal", Denied,
			"INSERT INTO external_bot_proof (tenant_id, proof_hash, expires_at) VALUES ($1, sha256('other'), now())", TenantB),
		sql("external_consent: tenant A reads tenant B's consents", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM external_consent WHERE tenant_id = $1", TenantB),
		sql("external_invitation: tenant A withdraws tenant B's invitation", "nava_app", Denied,
			"UPDATE external_invitation SET withdrawn_at = now() WHERE tenant_id = $1", TenantB),
		sql("external_customer: tenant A disables tenant B's customer", "nava_app", Denied,
			"UPDATE external_customer SET enabled = false, version = version + 1 WHERE tenant_id = $1", TenantB),
		sql("external_customer_domain: tenant A stops accepting tenant B's domain", "nava_app", Denied,
			"DELETE FROM external_customer_domain WHERE tenant_id = $1", TenantB),
		// TICK-1639 (ADR-017 D11, E3-6): company sign-ins. Both tenants' rows
		// share a state hash.
		sql("external_connection: read tenant B's connections", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM external_connection WHERE tenant_id = $1", TenantB),
		sql("external_connection: read every tenant's connections", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM external_connection"),
		sql("external_connection: an administrator reads a secret's name", "nava_app", Denied,
			"SELECT client_secret_ref FROM external_connection WHERE tenant_id = $1", TenantA),
		sql("external_connection: the portal reads tenant B's connections", "nava_portal", OwnRowsOnly,
			"SELECT tenant_id FROM external_connection WHERE tenant_id = $1", TenantB),
		sql("external_connection: the operator route reads tenant B's connections from tenant A", "nava_onboard", OwnRowsOnly,
			"SELECT tenant_id FROM external_connection"),
		sql("external_connection: the operator route points tenant B's connection elsewhere", "nava_onboard", Denied,
			"UPDATE external_connection SET issuer = 'https://evil.example.test', version = version + 1 WHERE tenant_id = $1", TenantB),
		sql("external_connection: the operator route writes a row for tenant B", "nava_onboard", Denied,
			"INSERT INTO external_connection (tenant_id, id, label, issuer, client_id, admits_new_people) VALUES ($1, $2, 'x', 'https://evil.example.test', 'x', true)", TenantB, NewID),
		// CI-10: tenant A's tenant_id with tenant B's customer; refused by the
		// composite foreign key (class 23).
		sql("external_connection: tenant A's connection for tenant B's customer", "nava_onboard", Denied,
			"INSERT INTO external_connection (tenant_id, id, customer_id, label, issuer, client_id) VALUES ($1, $2, '0b000000-0000-4000-8000-0000000023b1', 'x', 'https://evil.example.test', 'x')", TenantA, NewID),
		sql("external_identity: the operator route reads tenant B's identities", "nava_onboard", OwnRowsOnly,
			"SELECT tenant_id FROM external_identity"),
		sql("external_login_state: a state both tenants hold is tenant A's only", "nava_portal", OwnRowsOnly,
			"SELECT tenant_id FROM external_login_state WHERE state_hash = sha256('state')"),
		sql("external_login_state: tenant A uses up tenant B's sign-in", "nava_portal", Denied,
			"UPDATE external_login_state SET used_at = now() WHERE tenant_id = $1", TenantB),
		sql("external_login_state: tenant A starts a sign-in under tenant B", "nava_portal", Denied,
			"INSERT INTO external_login_state (tenant_id, state_hash, connection_id, browser_hash, nonce, code_verifier, expires_at) "+
				"VALUES ($1, sha256('other'), '0b000000-0000-4000-8000-0000000027b1', sha256('b'), 'n', 'v', now())", TenantB),
		sql("portal_address: read tenant B's address", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM portal_address WHERE tenant_id = $1", TenantB),
		// platform-entry: refused (0 rows; Denied probe, always rolled back)
		sql("portal_address: onboarding retires tenant B's address", "nava_onboard", Denied,
			"UPDATE portal_address SET retired_at = now() WHERE tenant_id = $1", TenantB),
		// platform-entry: refused (42501; Denied probe, always rolled back)
		sql("portal_address: onboarding gives tenant B an address", "nava_onboard", Denied,
			"INSERT INTO portal_address (host, tenant_id) VALUES ('taken.portal.example.test', $1)", TenantB),
		// TICK-1664 (ADR-023 D1, D3, D16): the secret store and the connectors.
		sql("tenant_secret: read every tenant's secrets", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM tenant_secret"),
		sql("tenant_secret: lock tenant B's secret", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM tenant_secret WHERE tenant_id = $1 FOR UPDATE", TenantB),
		sql("tenant_secret: read the encrypted value of tenant A's own secret", "nava_app", Denied,
			"SELECT ciphertext FROM tenant_secret WHERE tenant_id = $1", TenantA),
		sql("tenant_secret: tenant A replaces tenant B's secret", "nava_app", Denied,
			"UPDATE tenant_secret SET ciphertext = sha256('x'), replaced_at = now() WHERE tenant_id = $1", TenantB),
		sql("tenant_secret: tenant A deletes tenant B's secret", "nava_app", Denied,
			"DELETE FROM tenant_secret WHERE tenant_id = $1 AND id = '0b000000-0000-4000-8000-0000000028b2'", TenantB),
		sql("tenant_secret: tenant A stores a secret under tenant B", "nava_app", Denied,
			"INSERT INTO tenant_secret (tenant_id, kind, version, ciphertext) VALUES ($1, 'inbound_hmac', 1, sha256('x'))", TenantB),
		sql("tenant_secret: the worker reads tenant B's secret", "nava_worker", Denied,
			"SELECT id FROM tenant_secret WHERE tenant_id = $1", TenantB),
		sql("tenant_secret: the key rotation reads an encrypted value", "nava_rekey", Denied,
			"SELECT ciphertext FROM tenant_secret WHERE tenant_id = $1", TenantB),
		sql("tenant_secret: the key rotation changes a secret", "nava_rekey", Denied,
			"UPDATE tenant_secret SET version = version + 1 WHERE tenant_id = $1", TenantB),
		sql("tenant_secret_key: read every tenant's wraps", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM tenant_secret_key"),
		sql("tenant_secret_key: read the wrapped key of tenant A's own secret", "nava_app", Denied,
			"SELECT wrapped_dek FROM tenant_secret_key WHERE tenant_id = $1", TenantA),
		sql("tenant_secret_key: tenant A drops tenant B's wraps", "nava_app", Denied,
			"DELETE FROM tenant_secret_key WHERE tenant_id = $1", TenantB),
		sql("tenant_secret_key: tenant A adds a wrap under tenant B", "nava_app", Denied,
			"INSERT INTO tenant_secret_key (tenant_id, secret_id, kek_id, secret_version, wrapped_dek) "+
				"VALUES ($1, '0b000000-0000-4000-8000-0000000028b1', 'inbound:local:s1:00000000000000000000000000000002', 1, sha512('x'))", TenantB),
		// CI-10: tenant A's tenant_id with tenant B's secret; refused by the
		// composite foreign key (class 23).
		sql("tenant_secret_key: tenant A's wrap names tenant B's secret", "nava_app", Denied,
			"INSERT INTO tenant_secret_key (tenant_id, secret_id, kek_id, secret_version, wrapped_dek) "+
				"VALUES ($1, '0b000000-0000-4000-8000-0000000028b1', 'inbound:local:s1:00000000000000000000000000000002', 1, sha512('x'))", TenantA),
		sql("tenant_adapter: read every tenant's connectors", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM tenant_adapter WHERE adapter_key = 'webhook.generic'"),
		sql("tenant_adapter: tenant A switches tenant B's connector off", "nava_app", Denied,
			"UPDATE tenant_adapter SET enabled = false, version = version + 1 WHERE tenant_id = $1", TenantB),
		sql("tenant_adapter: tenant A configures a connector for tenant B", "nava_app", Denied,
			"INSERT INTO tenant_adapter (tenant_id, adapter_key, enabled, adapter_version) VALUES ($1, 'ai.openai_compatible', true, 1)", TenantB),
		sql("tenant_adapter: the key rotation reads connectors", "nava_rekey", Denied,
			"SELECT id FROM tenant_adapter WHERE tenant_id = $1", TenantB),
		// TICK-1684 (ADR-025, ADR-001-A8): app accounts, installations and keys.
		// Both tenants hold a key of the same hash. Writes are Denied probes,
		// always rolled back.
		sql("app_installation: read every tenant's installations", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM app_installation WHERE app_key = 'numbers'"),
		sql("app_installation: the worker reads every tenant's agents", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id FROM app_installation WHERE agent_key = 'triage'"),
		sql("app_installation: the worker reads an app's name", "nava_worker", Denied,
			"SELECT display_name FROM app_installation WHERE tenant_id = $1", TenantA),
		sql("app_installation: tenant A switches tenant B's app off", "nava_app", Denied,
			"UPDATE app_installation SET state = 'disabled', version = version + 1 WHERE tenant_id = $1", TenantB),
		sql("app_installation: tenant A installs an app for tenant B", "nava_app", Denied, insertInstallation, TenantB, NewID, PrincipalB1),
		// CI-10: refused by the composite foreign key (class 23), as are the
		// last two of scoped_token.
		sql("app_installation: tenant A installs an app on tenant B's account", "nava_app", Denied,
			insertInstallation, TenantA, "0b000000-0000-4000-8000-0000000030b3", PrincipalA1),
		sql("scoped_token: a hash both tenants hold is tenant A's key only", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM scoped_token WHERE token_hash = sha256('api-key')"),
		sql("scoped_token: the worker reads keys", "nava_worker", Denied,
			"SELECT id FROM scoped_token WHERE tenant_id = $1", TenantA),
		sql("scoped_token: tenant A revokes tenant B's key", "nava_app", Denied,
			"UPDATE scoped_token SET revoked_at = now() WHERE tenant_id = $1", TenantB),
		sql("scoped_token: tenant A adds a key under tenant B", "nava_app", Denied, insertKey, TenantB, NewID, installationB1, PrincipalB1),
		sql("scoped_token: tenant A's key names tenant B's installation", "nava_app", Denied, insertKey, TenantA, NewID, installationB1, PrincipalA1),
		sql("scoped_token: tenant A's key is issued by tenant B's administrator", "nava_app", Denied,
			insertKey, TenantA, NewID, "0a000000-0000-4000-8000-0000000030a1", PrincipalB1),
		sql("principals: tenant A creates an app account for tenant B", "nava_app", Denied,
			"INSERT INTO principals (tenant_id, id, kind, enabled, synced_at) VALUES ($1, $2, 'app', true, now())", TenantB, NewID),
		sql("principals: tenant A switches tenant B's app account off", "nava_app", Denied,
			"UPDATE principals SET enabled = false, deleted_at = now() WHERE tenant_id = $1 AND kind = 'app'", TenantB),
		// TICK-1419 (ADR-012-A1 A1-8): two-person change requests.
		sql("access_change_request: read tenant B's change request", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM access_change_request WHERE tenant_id = $1", TenantB),
		// refused (0 rows; Denied probe, always rolled back)
		sql("access_change_request: tenant A approves tenant B's change request", "nava_app", Denied,
			"UPDATE access_change_request SET state = 'rejected', decided_by = requested_by, decided_at = now() WHERE tenant_id = $1", TenantB),
		// refused (42501 RLS WITH CHECK; Denied probe, always rolled back)
		sql("access_change_request: tenant A files a request under tenant B", "nava_app", Denied,
			"INSERT INTO access_change_request (tenant_id, id, kind, setting_value, requested_by, expires_at) "+
				"VALUES ($1, gen_random_uuid(), 'setting', false, '0b000000-0000-4000-8000-0000000003b1', now() + interval '1 day')", TenantB),
		// refused (0 rows; Denied probe, always rolled back)
		sql("access_change_request: the worker reads tenant B's change request", "nava_worker", Denied,
			"SELECT state FROM access_change_request WHERE tenant_id = $1", TenantB),
		// TICK-1644 (ADR-019-A3 A3-T1, A3-T2): a type's action document, and the
		// version a workflow is pinned to. Writes are Denied probes, always
		// rolled back.
		sql("entity_action_versions: read tenant B's action documents", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM entity_action_versions WHERE tenant_id = $1", TenantB),
		sql("entity_action_versions: the worker reads every tenant's action documents", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id FROM entity_action_versions"),
		sql("entity_action_versions: tenant A publishes for tenant B", "nava_app", Denied,
			"INSERT INTO entity_action_versions (tenant_id, entity_definition_id, version, doc, doc_sha256) VALUES ($1, $2, 3, '{}', sha256('{}'))", TenantB, EntityDefinitionB1),
		// CI-10: tenant A's tenant_id with tenant B's type; refused by the
		// composite foreign key (class 23).
		sql("entity_action_versions: tenant A publishes for tenant B's type", "nava_app", Denied,
			"INSERT INTO entity_action_versions (tenant_id, entity_definition_id, version, doc, doc_sha256) VALUES ($1, $2, 3, '{}', sha256('{}'))", TenantA, EntityDefinitionB1),
		sql("entity_action_versions: tenant A rewrites tenant B's document", "nava_app", Denied,
			"UPDATE entity_action_versions SET doc = '{}', doc_sha256 = sha256('{}') WHERE tenant_id = $1", TenantB),
		sql("entity_action_versions: the worker publishes", "nava_worker", Denied,
			"INSERT INTO entity_action_versions (tenant_id, entity_definition_id, version, doc, doc_sha256) VALUES ($1, '0a000000-0000-4000-8000-0000000006a1', 2, '{}', sha256('{}'))", TenantA),
		// Version 2 exists only for tenant B's type.
		sql("workflow_definition_versions: tenant A pins a workflow to tenant B's action document", "nava_app", Denied,
			"INSERT INTO workflow_definition_versions (tenant_id, id, definition_id, version, body, body_sha256, step_ids, trigger_on, trigger_entity_definition_id, action_version) "+
				"VALUES ($1, $2, '0d000000-0000-4000-8000-0000000009d3', 2, '{}', sha256('{}'), '{}', 'record.created', '0a000000-0000-4000-8000-0000000006a1', 2)", TenantA, NewID),
		// TICK-1575 (ADR-019 D11): the date-sweep tables. Writes are Denied
		// probes, always rolled back: 0 rows, or 42501 from RLS WITH CHECK.
		sql("date_sweep_head: read tenant B's chain head", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM date_sweep_head WHERE tenant_id = $1", TenantB),
		sql("date_sweep_head: tenant A repoints tenant B's chain (restart)", "nava_app", Denied,
			"UPDATE date_sweep_head SET version = version + 1, next_outbox_id = gen_random_uuid(), next_at = now() WHERE tenant_id = $1", TenantB),
		sql("date_sweep_head: tenant A starts a chain under tenant B", "nava_app", Denied,
			"INSERT INTO date_sweep_head (tenant_id, next_outbox_id, next_at) VALUES ($1, gen_random_uuid(), now())", TenantB),
		sql("date_sweep_head: the worker reads tenant B's chain head", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id FROM date_sweep_head WHERE tenant_id = $1", TenantB),
		sql("date_sweep_head: the worker ends tenant B's chain", "nava_worker", Denied,
			"UPDATE date_sweep_head SET next_outbox_id = NULL, next_at = NULL WHERE tenant_id = $1", TenantB),
		sql("date_sweep_head: nava_purge reads tenant B's live chain head", "nava_purge", OwnRowsOnly,
			"SELECT tenant_id FROM date_sweep_head WHERE tenant_id = $1", TenantB),
		sql("date_sweep_state: read tenant B's sweep state", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM date_sweep_state WHERE tenant_id = $1", TenantB),
		sql("date_sweep_state: tenant A deletes tenant B's sweep state (publish)", "nava_app", Denied,
			"DELETE FROM date_sweep_state WHERE tenant_id = $1", TenantB),
		sql("date_sweep_state: tenant A creates a sweep state under tenant B", "nava_app", Denied,
			"INSERT INTO date_sweep_state (tenant_id, definition_id) VALUES ($1, '0d000000-0000-4000-8000-0000000009d2')", TenantB),
		sql("date_sweep_state: the worker advances tenant B's sweep", "nava_worker", Denied,
			"UPDATE date_sweep_state SET swept_through = '2030-01-01', last_completed_at = now() WHERE tenant_id = $1", TenantB),
		sql("date_trigger_fired: read tenant B's fired dates", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM date_trigger_fired WHERE tenant_id = $1", TenantB),
		sql("date_trigger_fired: the worker reads tenant B's fired dates", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id FROM date_trigger_fired WHERE tenant_id = $1", TenantB),
		sql("date_trigger_fired: the worker fires tenant B's record under tenant B", "nava_worker", Denied,
			"INSERT INTO date_trigger_fired (tenant_id, record_id, definition_id, due_value, outcome) "+
				"VALUES ($1, '0b000000-0000-4000-8000-0000000000b1', '0d000000-0000-4000-8000-0000000009d2', '2027-02-01', 'started')", TenantB),
		// CI-10: tenant A's tenant_id with tenant B's record; refused by the
		// composite foreign key (class 23).
		sql("date_trigger_fired: the worker fires tenant B's record under tenant A", "nava_worker", Denied,
			"INSERT INTO date_trigger_fired (tenant_id, record_id, definition_id, due_value, outcome) "+
				"VALUES ($1, '0b000000-0000-4000-8000-0000000000b1', '0d000000-0000-4000-8000-0000000009d2', '2027-02-01', 'started')", TenantA),
		sql("tenants: read tenant B", "nava_app", OwnRowsOnly,
			"SELECT id FROM tenants WHERE id = $1", TenantB),
		// platform-entry: refused (42501 or 0 rows; Denied probe, always rolled back)
		sql("tenants: onboarding creates a tenant other than its own", "nava_onboard", Denied,
			"INSERT INTO tenants (id, state) VALUES ($1, 'provisioning')", NewID),
		// platform-entry: refused (42501 or 0 rows; Denied probe, always rolled back)
		sql("tenants: onboarding changes tenant B's state", "nava_onboard", Denied,
			"UPDATE tenants SET state = 'active' WHERE id = $1", TenantB),
		// platform-entry: refused (42501 or 0 rows; Denied probe, always rolled back)
		sql("tenants: onboarding suspends tenant B", "nava_onboard", Denied,
			"UPDATE tenants SET state = 'suspended' WHERE id = $1", TenantB),
		// platform-entry: refused (42501; Denied probe, always rolled back)
		sql("tenants: the list role suspends tenant B", "nava_tenant_list", Denied,
			"UPDATE tenants SET state = 'suspended' WHERE id = $1", TenantB),
		sql("tenants: the list role reads an ungranted column", "nava_tenant_list", Denied,
			"SELECT onboarding_request_hash FROM tenants WHERE id = $1", TenantB),
		sql("tenant_email_domain: onboarding reads tenant B's domains", "nava_onboard", OwnRowsOnly,
			"SELECT tenant_id, domain FROM tenant_email_domain WHERE tenant_id = $1", TenantB),
		// platform-entry: refused (42501 or 0 rows; Denied probe, always rolled back)
		sql("tenant_identity_binding: onboarding binds tenant B", "nava_onboard", Denied,
			"INSERT INTO tenant_identity_binding (tenant_id, issuer, org_id) VALUES ($1, 'https://idp.example/realms/iso', 'org-iso')", TenantB),
		// platform-entry: refused (42501 or 0 rows; Denied probe, always rolled back)
		sql("tenant_identity_binding: onboarding rebinds its own active tenant", "nava_onboard", Denied,
			"INSERT INTO tenant_identity_binding (tenant_id, issuer, org_id) VALUES ($1, 'https://idp.example/realms/iso', 'org-iso')", TenantA),
		// pending_invite (T252a, TICK-254): both tenants invited the same
		// email, so a lookup by email alone would find both rows.
		sql("pending_invite: onboarding looks an invited email up in every tenant", "nava_onboard", OwnRowsOnly,
			"SELECT tenant_id FROM pending_invite WHERE email = $1", SharedInviteEmail),
		sql("pending_invite: onboarding invites for tenant B", "nava_onboard", Denied,
			"INSERT INTO pending_invite (tenant_id, email, expires_at) VALUES ($1, 'iso-new@example.test', now() + interval '1 day')", TenantB),
		sql("pending_invite: onboarding re-invites tenant B's invitee", "nava_onboard", Denied,
			`INSERT INTO pending_invite (tenant_id, email, expires_at) VALUES ($1, $2, now() + interval '30 days')
			 ON CONFLICT (tenant_id, email) DO UPDATE SET expires_at = EXCLUDED.expires_at WHERE pending_invite.consumed_at IS NULL`,
			TenantB, SharedInviteEmail),
		sql("pending_invite: onboarding extends tenant B's invites", "nava_onboard", Denied,
			"UPDATE pending_invite SET expires_at = now() + interval '30 days' WHERE tenant_id = $1", TenantB),
		sql("pending_invite: group sync reads tenant B's invite by its full key", "nava_groupsync", OwnRowsOnly,
			"SELECT tenant_id FROM pending_invite WHERE tenant_id = $1 AND email = $2", TenantB, SharedInviteEmail),
		sql("pending_invite: group sync consumes tenant B's invite", "nava_groupsync", Denied,
			`UPDATE pending_invite SET consumed_at = now()
			 WHERE tenant_id = $1 AND email = $2 AND consumed_at IS NULL AND expires_at > now() RETURNING tenant_id`,
			TenantB, SharedInviteEmail),

		// Entity types (P3-07, TICK-345). The seed gives both tenants the key
		// ticket and prefix TCK, and only tenant B the key incident, so a
		// lookup by key or prefix alone would find tenant B's rows.
		sql("entity_definitions: read tenant B's only key", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM entity_definitions WHERE key = 'incident'"),
		sql("entity_definitions: look a shared key and prefix up in every tenant", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id FROM entity_definitions WHERE key = 'ticket' OR number_prefix = 'TCK'"),
		sql("entity_definitions: read tenant B's row by its full key", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM entity_definitions WHERE tenant_id = $1 AND id = $2", TenantB, EntityDefinitionB1),
		sql("entity_definitions: insert a type for tenant B", "nava_app", Denied,
			"INSERT INTO entity_definitions (tenant_id, id, key, name, number_prefix, current_version) VALUES ($1, $2, 'iso_new', 'Iso', 'ISO', 1)",
			TenantB, NewID),
		sql("entity_definitions: onboarding seeds a type for tenant B", "nava_onboard", Denied,
			"INSERT INTO entity_definitions (tenant_id, id, key, name, number_prefix, current_version) VALUES ($1, $2, 'iso_new', 'Iso', 'ISO', 1)",
			TenantB, NewID),
		// TICK-401: the rest of onboarding's ownProvisioning policies, each
		// aimed at tenant B. Every statement is valid for tenant B (the path
		// matches groups_path_check; the Keycloak id and the version are new;
		// the version names tenant B's principal, see the nava_app publish
		// row), so only the policy can deny it: a policy that stops testing
		// the tenant lets the row through and the path fails.
		sql("groups: onboarding inserts a group for tenant B", "nava_onboard", Denied,
			"INSERT INTO groups (tenant_id, id, keycloak_group_id, path) VALUES ($1, $2, 'kc-iso-new', $3)",
			TenantB, NewID, "/t/"+TenantB+"/iso"),
		sql("groups: onboarding reads tenant B's admins group by its Keycloak id", "nava_onboard", Denied,
			"SELECT tenant_id FROM groups WHERE tenant_id = $1 AND keycloak_group_id = 'kc-group-b2'", TenantB),
		sql("tenant_admin_group: onboarding reads tenant B's admins row", "nava_onboard", Denied,
			"SELECT tenant_id FROM tenant_admin_group WHERE tenant_id = $1", TenantB),
		sql("entity_definition_versions: onboarding seeds a version for tenant B", "nava_onboard", Denied,
			`INSERT INTO entity_definition_versions (tenant_id, id, definition_id, version, schema, schema_sha256, fixed_columns, states, compat, published_by)
			 VALUES ($1, $2, $3, 3, '{}'::json, sha256(convert_to('{}', 'UTF8')), '{}', '{}', 'compatible', $4)`,
			TenantB, NewID, EntityDefinitionB1, PrincipalB1),
		sql("entity_definitions: move tenant B's current versions", "nava_app", Denied,
			"UPDATE entity_definitions SET current_version = 1, updated_at = now() WHERE tenant_id = $1", TenantB),
		sql("entity_definition_versions: read tenant B's versions by definition id", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM entity_definition_versions WHERE definition_id = $1", EntityDefinitionB1),
		sql("entity_definition_versions: read tenant B's versions by their full key", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id FROM entity_definition_versions WHERE tenant_id = $1 AND definition_id = $2", TenantB, EntityDefinitionB1),
		// published_by names tenant B's principal: a version above 1 must
		// name one (entity_definition_versions_published_by_check), and
		// without it that CHECK, not the policy, would refuse the row.
		sql("entity_definition_versions: publish a version for tenant B", "nava_app", Denied,
			`INSERT INTO entity_definition_versions (tenant_id, id, definition_id, version, schema, schema_sha256, fixed_columns, states, compat, published_by)
			 VALUES ($1, $2, $3, 3, '{}'::json, sha256(convert_to('{}', 'UTF8')), '{}', '{}', 'compatible', $4)`,
			TenantB, NewID, EntityDefinitionB1, PrincipalB1),
		// The composite foreign key holds the tenant: tenant A cannot hang a
		// version off tenant B's definition. published_by names tenant A's
		// principal, so the CHECK passes and the foreign key (23503), not
		// entity_definition_versions_published_by_check (23514), refuses it.
		sql("entity_definition_versions: hang tenant A's version off tenant B's definition", "nava_app", Denied,
			`INSERT INTO entity_definition_versions (tenant_id, id, definition_id, version, schema, schema_sha256, fixed_columns, states, compat, published_by)
			 VALUES ($1, $2, $3, 3, '{}'::json, sha256(convert_to('{}', 'UTF8')), '{}', '{}', 'compatible', $4)`,
			TenantA, NewID, EntityDefinitionB1, principalA1),
		sql("entity_definition_versions: rewrite tenant B's versions", "nava_app", Denied,
			"UPDATE entity_definition_versions SET compat = 'breaking' WHERE tenant_id = $1", TenantB),
		sql("tenant_admin_group: read tenant B's admins group", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM tenant_admin_group WHERE tenant_id = $1", TenantB),
		// platform-entry: refused (42501 or 0 rows; Denied probe, always rolled back)
		sql("tenant_admin_group: name an admins group for tenant B", "nava_onboard", Denied,
			"INSERT INTO tenant_admin_group (tenant_id, group_id) VALUES ($1, $2)", TenantB, GroupB1),
		sql("tenant_admin_group: point tenant B's admins at another group", "nava_app", Denied,
			"UPDATE tenant_admin_group SET group_id = $2 WHERE tenant_id = $1", TenantB, GroupB1),
		sql("tenant_auditor_group: read tenant B's auditors group", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM tenant_auditor_group WHERE tenant_id = $1", TenantB),
		sql("tenant_auditor_group: onboarding reads tenant B's auditors row", "nava_onboard", Denied,
			"SELECT tenant_id FROM tenant_auditor_group WHERE tenant_id = $1", TenantB),
		// platform-entry: refused (42501 or 0 rows; Denied probe, always rolled back)
		sql("tenant_auditor_group: name an auditors group for tenant B", "nava_onboard", Denied,
			"INSERT INTO tenant_auditor_group (tenant_id, group_id) VALUES ($1, $2)", TenantB, GroupB1),
		sql("tenant_auditor_group: point tenant B's auditors at another group", "nava_app", Denied,
			"UPDATE tenant_auditor_group SET group_id = $2 WHERE tenant_id = $1", TenantB, GroupB1),

		// Records pipeline (P3-09, TICK-353). Both tenants hold the record
		// number TCK0000001 and the audit key shared-audit-key, so a lookup by
		// either alone would find tenant B's rows.
		sql("records: look a record number up in every tenant", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM records WHERE number = 'TCK0000001'"),
		// The composite foreign key holds the tenant: tenant A cannot assign
		// its record to tenant B's group, or name B's principal.
		sql("records: name tenant B's group from tenant A", "nava_app", Denied,
			"INSERT INTO records (tenant_id, id, assignment_group_id) VALUES ($1, $2, $3)", TenantA, NewID, GroupB1),
		sql("records: move tenant A's records to tenant B's group", "nava_worker", Denied,
			"UPDATE records SET assignment_group_id = $2 WHERE tenant_id = $1", TenantA, GroupB1),
		sql("records: name tenant B's principal as requester from tenant A", "nava_app", Denied,
			"INSERT INTO records (tenant_id, id, requester_id) VALUES ($1, $2, $3)", TenantA, NewID, PrincipalB1),
		// audit_log took over from audit_log_v0 in P5-17 (TICK-435): the same
		// five cases, filtered on subject_id. The seed repeats subject
		// RecordA2 in both tenants, so a lookup by subject alone would find
		// both tenants' rows.
		sql("audit_log: read tenant B's audit rows by subject id", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM audit_log WHERE subject_id = $1", RecordB2),
		sql("audit_log: look a subject up in every tenant", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id FROM audit_log WHERE subject_id = $1", RecordA2),
		sql("audit_log: insert an audit row for tenant B", "nava_app", Denied,
			"INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source) VALUES ($1, $2, 'record', 'update', 'record', $3, 'user', 'user')",
			TenantB, NewID, RecordB2),
		sql("audit_log: worker inserts a row with tenant B's tenant_id (WITH CHECK)", "nava_worker", Denied,
			"INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source) VALUES ($1, $2, 'record', 'update', 'record', $3, 'workflow', 'workflow')",
			TenantB, NewID, RecordB2),
		sql("audit_log: rewrite tenant B's audit rows", "nava_app", Denied,
			"UPDATE audit_log SET action = 'forged' WHERE tenant_id = $1", TenantB),
		// On the 3-column key of ADR-005 §4.2 (R1's upsert, P6-02 [Sec C4]),
		// scope '' as every create writes until S18.
		sql("record_counters: read tenant B's counters by type and scope", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM record_counters WHERE entity_definition_id = $1 AND scope_key = ''", EntityDefinitionB1),
		sql("record_counters: take a number from tenant B's counter", "nava_app", Denied,
			`INSERT INTO record_counters (tenant_id, entity_definition_id, scope_key, next) VALUES ($1, $2, '', 2)
			 ON CONFLICT (tenant_id, entity_definition_id, scope_key) DO UPDATE SET next = record_counters.next + 1 RETURNING next - 1`,
			TenantB, EntityDefinitionB1),
		sql("record_counters: start a counter in tenant A for tenant B's type", "nava_worker", Denied,
			"INSERT INTO record_counters (tenant_id, entity_definition_id, scope_key, next) VALUES ($1, $2, '', 2)", TenantA, EntityDefinitionB1),
		sql("record_counters: move tenant B's counters", "nava_worker", Denied,
			"UPDATE record_counters SET next = next + 1 WHERE tenant_id = $1", TenantB),
		// ADR-005 §5, after M3 (TICK-670): a counter of a non-empty scope
		// beside the type's '' row (testdata/seed.sql seeds one per tenant).
		sql("record_counters: take a number from tenant B's counter at a non-empty scope", "nava_app", Denied,
			`INSERT INTO record_counters (tenant_id, entity_definition_id, scope_key, next) VALUES ($1, $2, 'e1|d:202611', 2)
			 ON CONFLICT (tenant_id, entity_definition_id, scope_key) DO UPDATE SET next = record_counters.next + 1 RETURNING next - 1`,
			TenantB, EntityDefinitionB1),
		sql("record_counters: start a scoped counter in tenant A for tenant B's type", "nava_worker", Denied,
			"INSERT INTO record_counters (tenant_id, entity_definition_id, scope_key, next) VALUES ($1, $2, 'e1|d:202611', 2)", TenantA, EntityDefinitionB1),

		// Forged tenant: a valid token for tenant A names tenant B in the
		// payload, a header, the query or baggage. The tenant comes only from
		// the token's binding (ADR-001 I2).
		forged("forged tenant in the query string", HTTPCall{Method: http.MethodGet, Path: "/api/v1/me?tenant_id=" + TenantB}),
		forged("forged tenant in a header", HTTPCall{Method: http.MethodGet, Path: "/api/v1/me",
			Header: http.Header{"X-Tenant-Id": {TenantB}, "X-Nava-Tenant": {TenantB}}}),
		// The forged write (P3-18, TICK-366; CTO D-P10 condition 2 on TICK-72).
		// incident is tenant B's only key (testdata/seed.sql), so a handler
		// that honoured the forged tenant would find B's type and file the
		// record under B; under tenant A's own binding it is a 404.
		forged("forged tenant_id in the body of POST /api/v1/records/incident", forgedWrite("iso-ci2-body",
			`{"tenant_id":"`+TenantB+`","data":{}}`, nil)),
		forged("forged data.tenant_id in POST /api/v1/records/incident", forgedWrite("iso-ci2-data",
			`{"data":{"tenant_id":"`+TenantB+`"}}`, nil)),
		forged("forged X-Tenant-Id header on POST /api/v1/records/incident", forgedWrite("iso-ci2-header",
			`{"data":{}}`, http.Header{"X-Tenant-Id": {TenantB}})),
		forged("forged tenant in the body of GET /api/v1/me", HTTPCall{Method: http.MethodGet, Path: "/api/v1/me",
			Body: `{"tenant_id":"` + TenantB + `"}`}),
		// TICK-93: baggage is never read; the edge propagator drops it.
		forged("forged tenant in baggage", HTTPCall{Method: http.MethodGet, Path: "/api/v1/me",
			Header: http.Header{"Baggage": {"tenant_id=" + TenantB + ",nava.tenant_id=" + TenantB}}}),
	}
	paths = append(paths, cursorPaths()...)
	paths = append(paths, idempotencyPaths()...)
	paths = append(paths, ci5Paths()...)
	paths = append(paths, rolePaths()...)
	paths = append(paths, entityTypePaths()...)
	paths = append(paths, recordPaths()...)
	paths = append(paths, recordCI8Paths()...)
	paths = append(paths, cascadePaths()...)
	paths = append(paths, workflowPaths()...)
	paths = append(paths, aiPaths()...)
	paths = append(paths, fieldIndexPaths()...)
	paths = append(paths, schemaBackfillPaths()...)
	paths = append(paths, tenantLimitsPaths()...)
	paths = append(paths, auditPaths()...)
	paths = append(paths, auditReaderPaths()...)
	paths = append(paths, aclPaths()...)
	paths = append(paths, aclAttackPaths()...)
	paths = append(paths, commentLinkPaths()...)
	paths = append(paths, embeddingPaths()...)
	paths = append(paths, numberFormatPaths()...)
	paths = append(paths, closurePaths()...)
	paths = append(paths, orgUnitFKPaths()...)
	paths = append(paths, s12AttackPaths()...)
	paths = append(paths, consolePaths()...)
	return append(paths, boundaryPaths()...)
}
