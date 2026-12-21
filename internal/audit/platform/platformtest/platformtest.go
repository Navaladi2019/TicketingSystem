// Package platformtest seeds platform_audit_log entries for tests and
// fixtures (ADR-004-A3, TICK-1266). A write to a table under platform: in
// db/audited-tables.yaml (today embedding_client_registry) fails at COMMIT
// with 23514 unless its transaction holds a matching entry; these helpers
// write that entry as nava_onboard, the only role with an INSERT policy, in
// the caller's transaction.
//
// The commit check runs at COMMIT as the committing role and reads the log
// through that role's grants and policies, so the transaction must commit as
// nava_onboard or as a superuser (tests seed as the bootstrap superuser).
//
// This is test support only: production writes go through
// platform.AppendPlatform (internal/audit/platform, TICK-1267), which takes the
// operator identity and a typed detail.
package platformtest

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// Actor is the actor_system of every entry these helpers write.
const Actor = "operator:fixture"

// The entry's action: platform_audit_log_action_check.
const (
	Create      = "create"
	Update      = "update"
	StateChange = "state_change"
	Delete      = "delete"
)

// writerRole is the one role with an INSERT policy on platform_audit_log.
const writerRole = "nava_onboard"

// Beginner starts a transaction: *pgx.Conn and *pgxpool.Pool are both one.
type Beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Append writes one platform_audit_log entry for (subjectType, subjectKey,
// action) in tx, as nava_onboard, and restores tx's previous role. The
// entry's txid and occurred_at are the database defaults, so it covers every
// checked row of that subject the transaction writes, before or after it.
// source is system for embedding_client_registry and onboarding for tenant.
func Append(ctx context.Context, tx pgx.Tx, subjectType subjects.PlatformType, subjectKey, action string) error {
	if !subjectType.Valid() {
		return fmt.Errorf("platformtest: %q is not a platform subject type", subjectType)
	}
	source := "system"
	if subjectType == subjects.PlatformTenant {
		source = "onboarding"
	}
	var prev string
	if err := tx.QueryRow(ctx, "SELECT current_user::text").Scan(&prev); err != nil {
		return fmt.Errorf("platformtest: current role: %w", err)
	}
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+writerRole); err != nil {
		return fmt.Errorf("platformtest: SET ROLE %s: %w", writerRole, err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO platform_audit_log (id, action, subject_type, subject_key, actor_system, source)
		VALUES (gen_random_uuid(), $1, $2, $3, $4, $5)`, action, string(subjectType), subjectKey, Actor, source); err != nil {
		return fmt.Errorf("platformtest: platform entry %s %s %s: %w", action, subjectType, subjectKey, err)
	}
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+pgx.Identifier{prev}.Sanitize()); err != nil {
		return fmt.Errorf("platformtest: restore role %s: %w", prev, err)
	}
	return nil
}

// Exec runs sql in its own transaction on db together with the platform
// entry for (subjectType, subjectKey, action), and commits. It is the
// one-statement form for fixtures that used to run the write on its own.
func Exec(ctx context.Context, db Beginner, subjectType subjects.PlatformType, subjectKey, action, sql string, args ...any) (pgconn.CommandTag, error) {
	tx, err := db.Begin(ctx)
	if err != nil {
		return pgconn.CommandTag{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := Append(ctx, tx, subjectType, subjectKey, action); err != nil {
		return pgconn.CommandTag{}, err
	}
	tag, err := tx.Exec(ctx, sql, args...)
	if err != nil {
		return tag, err
	}
	return tag, tx.Commit(ctx)
}

// Tenant writes the tenant entry (subject tenant, source onboarding) for
// each key in tx, as nava_onboard, and restores tx's previous role. A key is
// the tenant id (a string, uuid.UUID or any fmt.Stringer). The action
// follows A3-15, one rule for every fixture:
//
//   - Create for a tenants INSERT. It also covers the tenant's email-domain
//     INSERTs in the same transaction, and nothing else.
//   - Update for a binding, admin-pointer or auditor-pointer INSERT, always,
//     even in the transaction that creates the tenant (which then holds both
//     a Create and an Update entry); Update also for an email-domain INSERT
//     outside the create transaction, and for a domain release (DELETE).
//   - StateChange for an UPDATE of tenants.state.
//
// Write the entry only when the statement changed a row (A3-14).
//
// It is idempotent inside one transaction: a second call with the same key
// and action writes nothing (platform_audit_log_commit_key), so a fixture
// helper may be called twice in one tx and never writes two identical
// entries. tx must be able to SET ROLE nava_onboard: the bootstrap superuser,
// or a session logged in as nava_onboard.
func Tenant(ctx context.Context, tx pgx.Tx, action string, keys ...any) error {
	if len(keys) == 0 {
		return fmt.Errorf("platformtest: tenant %s entry with no tenant key", action)
	}
	for _, k := range keys {
		if !tenantKey.MatchString(fmt.Sprint(k)) {
			return fmt.Errorf("platformtest: tenant key %q is not a uuid", fmt.Sprint(k))
		}
	}
	// A test that migrates only part of the way (an upgrade or backfill test
	// stopped before 20261204120000_platform_audit_log) has no log and so no
	// commit check to satisfy: the entry is skipped, not an error.
	var prev string
	var present bool
	if err := tx.QueryRow(ctx, "SELECT current_user::text, to_regclass('public.platform_audit_log') IS NOT NULL").Scan(&prev, &present); err != nil {
		return fmt.Errorf("platformtest: current role: %w", err)
	}
	if !present {
		return nil
	}
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+writerRole); err != nil {
		return fmt.Errorf("platformtest: SET ROLE %s: %w", writerRole, err)
	}
	for _, k := range keys {
		key := fmt.Sprint(k)
		if _, err := tx.Exec(ctx, `INSERT INTO platform_audit_log (id, action, subject_type, subject_key, actor_system, source)
			VALUES (gen_random_uuid(), $1, $2, $3, $4, 'onboarding')
			ON CONFLICT ON CONSTRAINT platform_audit_log_commit_key DO NOTHING`,
			action, string(subjects.PlatformTenant), key, Actor); err != nil {
			return fmt.Errorf("platformtest: tenant entry %s %s: %w", action, key, err)
		}
	}
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+pgx.Identifier{prev}.Sanitize()); err != nil {
		return fmt.Errorf("platformtest: restore role %s: %w", prev, err)
	}
	return nil
}

// TenantSQL is Tenant as SQL text, for a fixture that writes through psql
// and has no pgx transaction (docker exec psql in the stack suites). Run it
// as a superuser inside the transaction that writes the rows (psql -1 or an
// explicit BEGIN ... COMMIT). It leaves the session role as RESET ROLE
// finds it. It panics on a key that is not a tenant id, which is a fixture bug.
func TenantSQL(action string, keys ...any) string {
	var b strings.Builder
	b.WriteString("SET LOCAL ROLE " + writerRole + "; ")
	for _, k := range keys {
		key := fmt.Sprint(k)
		if !tenantKey.MatchString(key) {
			panic(fmt.Sprintf("platformtest: tenant key %q is not a uuid", key))
		}
		if !actionWord.MatchString(action) {
			panic(fmt.Sprintf("platformtest: action %q", action))
		}
		fmt.Fprintf(&b, "INSERT INTO platform_audit_log (id, action, subject_type, subject_key, actor_system, source) "+
			"VALUES (gen_random_uuid(), '%s', '%s', '%s', '%s', 'onboarding') "+
			"ON CONFLICT ON CONSTRAINT platform_audit_log_commit_key DO NOTHING; ",
			action, string(subjects.PlatformTenant), key, Actor)
	}
	b.WriteString("RESET ROLE;")
	return b.String()
}

// actionWord keeps TenantSQL's action a plain word (it is interpolated).
var actionWord = regexp.MustCompile(`^[a-z_]+$`)

// tenantKey is the text form of a tenant id: subject_key is id::text.
var tenantKey = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// ExecTenant runs sql in its own transaction on db with the tenant entry for
// key, and commits: the one-statement form for a fixture that writes one
// tenant's rows. sql may hold several statements when it has no args.
func ExecTenant(ctx context.Context, db Beginner, action string, key any, sql string, args ...any) (pgconn.CommandTag, error) {
	return ExecTenants(ctx, db, action, []any{key}, sql, args...)
}

// ExecTenants is ExecTenant for a statement that writes several tenants'
// rows: one entry per key.
func ExecTenants(ctx context.Context, db Beginner, action string, keys []any, sql string, args ...any) (pgconn.CommandTag, error) {
	tx, err := db.Begin(ctx)
	if err != nil {
		return pgconn.CommandTag{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, sql, args...)
	if err != nil {
		return tag, err
	}
	if err := Tenant(ctx, tx, action, keys...); err != nil {
		return tag, err
	}
	return tag, tx.Commit(ctx)
}

// RegisterClient inserts one embedding_client_registry row (state active)
// with its create entry, in its own transaction on db.
func RegisterClient(ctx context.Context, db Beginner, clientID, displayName, kind, createdBy string) error {
	_, err := Exec(ctx, db, subjects.PlatformEmbeddingClientRegistry, clientID, Create,
		`INSERT INTO embedding_client_registry (client_id, display_name, kind, created_by) VALUES ($1, $2, $3, $4)`,
		clientID, displayName, kind, createdBy)
	return err
}

// Entry is one platform_audit_log row as a test reads it back.
type Entry struct {
	Action, ActorSystem, Source, Detail string
}

// Querier is *pgx.Conn or *pgxpool.Pool.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Entries returns the entries for (subjectType, subjectKey), oldest first.
// Read as a role that may SELECT the log (the bootstrap superuser).
func Entries(ctx context.Context, q Querier, subjectType subjects.PlatformType, subjectKey string) ([]Entry, error) {
	rows, err := q.Query(ctx, `SELECT action, actor_system, source, coalesce(detail::text, '') FROM platform_audit_log
		WHERE subject_type = $1 AND subject_key = $2 ORDER BY occurred_at, id`, string(subjectType), subjectKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.Action, &e.ActorSystem, &e.Source, &e.Detail); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Count is the number of entries in the whole log.
func Count(ctx context.Context, q Querier) (int, error) {
	rows, err := q.Query(ctx, `SELECT count(*) FROM platform_audit_log`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var n int
	if rows.Next() {
		if err := rows.Scan(&n); err != nil {
			return 0, err
		}
	}
	return n, rows.Err()
}

// SetTenantState moves tenant to state as the operator's route does (ADR-016
// D3): one UPDATE in a tenant transaction of onboard, a nava_onboard pool,
// with the state_change entry the commit check requires. Unless exactly
// tenant's row changed it fails, and the entry is rolled back with it.
func SetTenantState(ctx context.Context, onboard *pgxpool.Pool, tenant uuid.UUID, state string) error {
	return tenancy.InTenantTx(ctx, onboard, tenant, func(tx pgx.Tx) error {
		if err := Tenant(ctx, tx, StateChange, tenant); err != nil {
			return err
		}
		// platform-entry: entry above (Tenant, the first statement of this tx)
		tag, err := tx.Exec(ctx, "UPDATE tenants SET state = $2 WHERE id = $1", tenant, state)
		if err != nil {
			return err
		}
		if n := tag.RowsAffected(); n != 1 {
			return fmt.Errorf("platformtest: tenant %s to %s changed %d rows, want 1", tenant, state, n)
		}
		return nil
	})
}
