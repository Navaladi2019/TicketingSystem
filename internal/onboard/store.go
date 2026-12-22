package onboard

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/requestid"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// PGStore is the Store on PostgreSQL. Its pool must log in as nava_onboard.
// Every statement runs inside tenancy.InTenantTx(tenantID), with the tenant id
// the service derived on the server, so nava_onboard reads and writes only
// that tenant's rows (ADR-001-E3).
type PGStore struct {
	pool *pgxpool.Pool
	// sem bounds concurrent onboardings. It is per process, like the pool it
	// protects: two nava-onboard processes each hold their own pool and their
	// own sem, and the advisory lock is what serialises one tenant across them.
	// Each holds one connection for its lock and takes a second for every
	// statement transaction, so at most MaxConns/2 may run at once; more would
	// each hold a lock connection and wait for a second one that never frees.
	sem      chan struct{}
	bindings BindingReader
}

var _ Store = (*PGStore)(nil)

// appendTenant writes one platform entry for the tenant inside tx, as the
// onboarding system actor (ADR-004-A3 A3-15). Every caller writes it only
// when its guarded statement changed a row (A3-14), so a replay writes none.
func appendTenant(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, action platform.Action, before, after platform.Detail) error {
	_, err := platform.AppendPlatform(ctx, tx, platform.PlatformEntry{
		Actor: platform.Onboarding(), Action: action, SubjectType: subjects.PlatformTenant,
		SubjectKey: tenantID.String(), Source: platform.SourceOnboarding, RequestID: requestid.FromContext(ctx),
		Detail: platform.Change{Before: before, After: after},
	})
	return err
}

// NewPGStore returns a PGStore on pool, which needs at least two connections.
// bindings reads as nava_app (onboard.Registry).
func NewPGStore(pool *pgxpool.Pool, bindings BindingReader) (*PGStore, error) {
	if bindings == nil {
		return nil, errors.New("onboard: a binding reader is required")
	}
	n := int(pool.Config().MaxConns) / 2
	if n < 1 {
		return nil, errors.New("onboard: the nava_onboard pool needs at least 2 connections")
	}
	return &PGStore{pool: pool, sem: make(chan struct{}, n), bindings: bindings}, nil
}

// pgLock is the PGStore's TenantLock: the transaction that holds the advisory
// lock.
type pgLock struct {
	tx      pgx.Tx
	release func()
}

// Held implements TenantLock: a query on the lock's own transaction. A lost
// connection, or a backend that was ended, fails it (ADR-018 D6).
func (l *pgLock) Held(ctx context.Context) error {
	if _, err := l.tx.Exec(ctx, "SELECT 1"); err != nil {
		return fmt.Errorf("onboard: setup lock lost: %w", err)
	}
	return nil
}

// Release implements TenantLock.
func (l *pgLock) Release() { l.release() }

// Lock holds a transaction-scoped advisory lock keyed on the tenant until
// Release. The lock lives in a transaction that stays open, so it is held on
// one backend even behind PgBouncer's transaction mode, and a crashed process
// releases it with its connection.
func (s *PGStore) Lock(ctx context.Context, tenantID uuid.UUID) (TenantLock, error) {
	select {
	case s.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, fmt.Errorf("onboard: lock: %w", ctx.Err())
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		<-s.sem
		return nil, fmt.Errorf("onboard: lock: %w", err)
	}
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", "nava-onboard:"+tenantID.String()); err != nil {
		_ = tx.Rollback(context.WithoutCancel(ctx))
		<-s.sem
		return nil, fmt.Errorf("onboard: lock: %w", err)
	}
	return &pgLock{tx: tx, release: func() { _ = tx.Rollback(context.WithoutCancel(ctx)); <-s.sem }}, nil
}

// Begin implements Store.
func (s *PGStore) Begin(ctx context.Context, tenantID uuid.UUID, hash []byte, domains []string, displayName string) (State, error) {
	var st State
	err := tenancy.InTenantTx(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		var state string
		var stored []byte
		err := tx.QueryRow(ctx, "SELECT state, onboarding_request_hash FROM tenants WHERE id = $1", tenantID).Scan(&state, &stored)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			var name *string // "" is no name: the column stays NULL
			if displayName != "" {
				name = &displayName
			}
			_, err = tx.Exec(ctx,
				"INSERT INTO tenants (id, state, onboarding_request_hash, display_name) VALUES ($1, 'provisioning', $2, $3)", tenantID, hash, name)
			if err != nil {
				return err
			}
			// The claim is the ownership check: the primary key is on domain
			// alone, so a domain another tenant owns fails the whole
			// transaction, the tenants row included, and Keycloak is never
			// called. Two requests for one domain serialise on the key.
			for _, d := range domains {
				if _, err := tx.Exec(ctx, "INSERT INTO tenant_email_domain (tenant_id, domain) VALUES ($1, $2)", tenantID, d); err != nil {
					return err
				}
			}
			return appendTenant(ctx, tx, tenantID, platform.ActionCreate, nil,
				platform.TenantDetail{State: "provisioning", EmailDomains: domains, DisplayName: displayName})
		case err != nil:
			return err
		}
		// ADR-018 D5: a cancelled setup is never resumed by its old key,
		// whatever the body, so the state is checked before the hash.
		if state == stateAbandoned {
			return ErrAbandoned
		}
		if !bytes.Equal(stored, hash) {
			return ErrKeyReuse
		}
		st.Active, st.Suspended = state == identity.TenantStateActive, state == identity.TenantStateSuspended
		return nil
	})
	if err != nil {
		if errors.Is(err, ErrKeyReuse) || errors.Is(err, ErrAbandoned) {
			return State{}, err
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "tenant_email_domain_pkey" {
			return State{}, ErrDomainClaimed
		}
		return State{}, fmt.Errorf("onboard: begin: %w", err)
	}
	return st, nil
}

// BindingReader returns the (issuer, org id) the tenant is already bound to,
// found false when it has no binding row. It reads as nava_app, scoped by
// WHERE tenant_id (not by an RLS policy): nava_onboard has no SELECT on
// tenant_identity_binding, and its grants are the isolation control.
type BindingReader interface {
	Binding(ctx context.Context, tenantID uuid.UUID) (issuer, orgID string, found bool, err error)
}

// stateAbandoned is tenants.state of a cancelled setup (ADR-018 D1).
const stateAbandoned = "abandoned"

// errNoProvisioningRow is what Bind's insert transaction returns, to roll
// back, when its locking read found no provisioning row.
var errNoProvisioningRow = errors.New("onboard: no provisioning row")

// notProvisioning is the error for a tenant found in state: ErrAbandoned for
// a cancelled one, ErrNotProvisioning for any other.
func notProvisioning(state string) error {
	if state == stateAbandoned {
		return ErrAbandoned
	}
	return ErrNotProvisioning
}

// Bind implements Store. The caller holds the per-tenant lock. If the tenant's
// binding row exists, an earlier Bind committed it, so a retry with the same
// (issuer, org id) inserts nothing; a different pair is ErrConflict (the stored
// org was lost outside the platform and this attempt resolved another), and
// the tenant stays provisioning. Otherwise it is a first bind: a plain INSERT
// of the binding as nava_onboard. A unique violation on the (issuer, org id)
// key means the organization is bound to another tenant (ErrConflict). The
// domains were claimed in Begin; the caller reads ownership as a second check.
//
// The insert transaction starts with a locking read of the tenant, FOR SHARE,
// while it is provisioning (ADR-018 D6). A cancel's UPDATE to abandoned then
// waits until the binding commits, and deletes it after; a cancel that
// committed first leaves no provisioning row, and Bind writes nothing. With
// no row it reads the state in a new transaction: abandoned is ErrAbandoned,
// anything else ErrNotProvisioning. The early state check follows the same
// rule.
func (s *PGStore) Bind(ctx context.Context, tenantID uuid.UUID, issuer, orgID, idpAlias string) error {
	// Only a provisioning tenant is bound, whether or not a binding row exists:
	// this refusal comes before the retry decision. nava_onboard reads its own
	// tenant's row in either state (ADR-001-E3).
	var state string
	if err := tenancy.InTenantTx(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT state FROM tenants WHERE id = $1", tenantID).Scan(&state)
	}); err != nil {
		return fmt.Errorf("onboard: bind: %w", err)
	}
	if state != "provisioning" {
		return notProvisioning(state)
	}
	boundIssuer, boundOrg, bound, err := s.bindings.Binding(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("onboard: bind: %w", err)
	}
	if bound {
		if boundIssuer != issuer || boundOrg != orgID {
			return ErrConflict
		}
		return nil
	}
	err = tenancy.InTenantTx(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		var locked string
		err := tx.QueryRow(ctx,
			"SELECT state FROM tenants WHERE id = $1 AND state = 'provisioning' FOR SHARE", tenantID).Scan(&locked)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoProvisioningRow
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			"INSERT INTO tenant_identity_binding (tenant_id, issuer, org_id, idp_aliases) VALUES ($1, $2, $3, $4)",
			tenantID, issuer, orgID, []string{idpAlias}); err != nil {
			return err
		}
		return appendTenant(ctx, tx, tenantID, platform.ActionUpdate,
			platform.TenantDetail{State: "provisioning"},
			platform.TenantDetail{State: "provisioning", Issuer: issuer, OrgID: orgID, IdPAliases: []string{idpAlias}})
	})
	var pgErr *pgconn.PgError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errNoProvisioningRow):
		if err := tenancy.InTenantTx(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT state FROM tenants WHERE id = $1", tenantID).Scan(&state)
		}); err != nil {
			return fmt.Errorf("onboard: bind: %w", err)
		}
		return notProvisioning(state)
	case errors.As(err, &pgErr) && pgErr.Code == "23505":
		return ErrConflict
	default:
		return fmt.Errorf("onboard: bind: %w", err)
	}
}

// ErrAdminGroupMissing is returned by RecordAdminGroup when, after the insert,
// no groups row carries the Keycloak admins group id. That happens when the
// group was deleted and re-created in Keycloak between retries: the insert
// hits the primary key of the stale row and does nothing. Onboarding must
// stop, not activate a tenant without an admin.
var ErrAdminGroupMissing = errors.New("onboard: admins group has no groups row")

// RecordAdminGroup implements Store. The groups insert is ON CONFLICT DO
// NOTHING: if group sync already created the group, under any id, nothing is
// inserted. If no groups row carries the Keycloak id afterwards, it returns
// ErrAdminGroupMissing. Otherwise the tenant_admin_group row is written from
// that row, so it always names the group's real id. A retry inserts nothing.
func (s *PGStore) RecordAdminGroup(ctx context.Context, tenantID uuid.UUID, kcGroupID string) error {
	return s.recordGroup(ctx, tenantID, kcGroupID, AdminGroupID(tenantID), identity.AdminGroupName, "tenant_admin_group")
}

// RecordAuditorGroup implements Store like RecordAdminGroup, for the auditors
// group and tenant_auditor_group. A stale groups row is also
// ErrAdminGroupMissing: the same runbook step clears it.
func (s *PGStore) RecordAuditorGroup(ctx context.Context, tenantID uuid.UUID, kcGroupID string) error {
	return s.recordGroup(ctx, tenantID, kcGroupID, AuditorGroupID(tenantID), identity.AuditorGroupName, "tenant_auditor_group")
}

// recordGroup writes the groups row and the pointer row of table. table is one
// of two constants, never caller input.
func (s *PGStore) recordGroup(ctx context.Context, tenantID uuid.UUID, kcGroupID string, id uuid.UUID, name, table string) error {
	path := identity.TenantGroupPrefix(tenantID) + name
	err := tenancy.InTenantTx(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			"INSERT INTO groups (tenant_id, id, keycloak_group_id, path) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING",
			tenantID, id, kcGroupID, path); err != nil {
			return err
		}
		var groupID uuid.UUID
		err := tx.QueryRow(ctx,
			"SELECT id FROM groups WHERE tenant_id = $1 AND keycloak_group_id = $2 AND deleted_at IS NULL",
			tenantID, kcGroupID).Scan(&groupID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrAdminGroupMissing
		}
		if err != nil {
			return err
		}
		// The row names the group's real id, whoever created it: group sync
		// may have inserted the group first, under an id of its own. The
		// entry is written only when the pointer row was inserted (A3-14):
		// a replay, or a tenant that already has it, writes none. The tag
		// is read, not RETURNING: nava_onboard may select tenant_id only.
		tag, err := tx.Exec(ctx,
			`INSERT INTO `+table+` (tenant_id, group_id)
			 SELECT tenant_id, id FROM groups WHERE tenant_id = $1 AND keycloak_group_id = $2 AND deleted_at IS NULL
			 ON CONFLICT DO NOTHING`, tenantID, kcGroupID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return nil
		}
		after := platform.TenantDetail{AdminGroupID: &groupID}
		if table == "tenant_auditor_group" {
			after = platform.TenantDetail{AuditorGroupID: &groupID}
		}
		return appendTenant(ctx, tx, tenantID, platform.ActionUpdate, platform.TenantDetail{}, after)
	})
	if err != nil {
		if errors.Is(err, ErrAdminGroupMissing) {
			return err
		}
		return fmt.Errorf("onboard: record %s group: %w", name, err)
	}
	return nil
}

// SeedEntityType implements Store through entitytypes.Store.Seed, as
// nava_onboard in the tenant's transaction. The definition and its version go
// in one transaction, so a crash leaves both or neither.
func (s *PGStore) SeedEntityType(ctx context.Context, tenantID uuid.UUID, in entitytypes.SeedInput) (bool, error) {
	var inserted bool
	err := tenancy.InTenantTx(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		var err error
		inserted, err = entitytypes.Store{}.Seed(ctx, tx, tenantID, in)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("onboard: seed entity type: %w", err)
	}
	return inserted, nil
}

// Head and first seal start row (ADR-001-A6.2). nava_onboard has INSERT only,
// so outbox.EnqueueSeal (which locks the head and reads back) is not usable:
// this is the same row, written with a plain INSERT, no RETURNING and no
// conflict clause on the outbox. The column list must equal outbox's
// insertSealSQL (TestSealInsertMatchesOutbox).
const (
	insertHeadSQL = `INSERT INTO audit_chain_head (tenant_id, id, next_seal_outbox_id, next_seal_at)
VALUES ($1, $2, $3, now())
ON CONFLICT DO NOTHING`
	insertSealStartSQL = `INSERT INTO outbox (id, tenant_id, kind, kind_version, dedupe_key, target_key, target_seq,
    causation_id, causation_depth, payload, trace_context)
VALUES ($1, $2, '` + outbox.SealKind + `', 1, $3, $4, $5, $1, 0, '{}', NULL)`
	// seedHeadVersion is audit_chain_head.version's default, the version the
	// first start row is seeded at.
	seedHeadVersion = 1
)

// SeedAuditChain implements Store. The head insert is the idempotency
// record: if the head exists (an earlier run, or migration B), nothing else is
// written, so a retry leaves one head and one live lineage. Both rows are in
// one transaction. The ids are minted here, since there is no RETURNING.
func (s *PGStore) SeedAuditChain(ctx context.Context, tenantID uuid.UUID) error {
	headID, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("onboard: seed audit chain: %w", err)
	}
	sealID, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("onboard: seed audit chain: %w", err)
	}
	err = tenancy.InTenantTx(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, insertHeadSQL, tenantID, headID, sealID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return nil
		}
		_, err = tx.Exec(ctx, insertSealStartSQL, sealID, tenantID,
			outbox.SealDedupeKey(seedHeadVersion), outbox.SealKind+":"+sealID.String(), int64(seedHeadVersion))
		return err
	})
	if err != nil {
		return fmt.Errorf("onboard: seed audit chain: %w", err)
	}
	return nil
}

// ErrNotProvisioning is returned by Activate when it found no provisioning row of the tenant.
var ErrNotProvisioning = errors.New("onboard: tenant is not provisioning")

// ErrNoTenantAdmin is returned by Activate when the tenant is provisioning but
// has no tenant_admin_group row: an active tenant always has an admin.
var ErrNoTenantAdmin = errors.New("onboard: tenant has no admins group row")

// Activate implements Store. The UPDATE changes no row unless the tenant has a
// tenant_admin_group row (TICK-373), so "active implies an admin" holds in the
// data layer whatever order the caller runs its steps in. nava_onboard reads
// that row under tenant_admin_group_select_onboard (own provisioning tenant).
// When nothing changed, a second read of the state tells the two cases apart.
func (s *PGStore) Activate(ctx context.Context, tenantID uuid.UUID) error {
	err := tenancy.InTenantTx(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE tenants SET state = 'active'
			WHERE id = $1 AND state = 'provisioning'
			  AND EXISTS (SELECT 1 FROM tenant_admin_group WHERE tenant_id = $1)`, tenantID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 1 {
			return appendTenant(ctx, tx, tenantID, platform.ActionStateChange,
				platform.TenantDetail{State: "provisioning"}, platform.TenantDetail{State: "active"})
		}
		var state string
		err = tx.QueryRow(ctx, "SELECT state FROM tenants WHERE id = $1", tenantID).Scan(&state)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNotProvisioning
		case err != nil:
			return err
		case state == "provisioning":
			return ErrNoTenantAdmin
		}
		return ErrNotProvisioning
	})
	if err != nil {
		if errors.Is(err, ErrNotProvisioning) || errors.Is(err, ErrNoTenantAdmin) {
			return err
		}
		return fmt.Errorf("onboard: activate: %w", err)
	}
	return nil
}

// ReleaseDomains deletes the email domains the tenant claimed in Begin and
// returns how many it freed. The email_domain_release policy limits the
// DELETE to the tenant of the transaction once it is abandoned (TICK-1522,
// ADR-018 D9), so a provisioning or active tenant's rows, and another
// tenant's, are no rows and the count is 0.
// It is not on Store: whether the abandon operation (AR-036) calls it is that
// operation's design.
func (s *PGStore) ReleaseDomains(ctx context.Context, tenantID uuid.UUID) (int64, error) {
	var n int64
	err := tenancy.InTenantTx(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "DELETE FROM tenant_email_domain WHERE tenant_id = $1", tenantID)
		if err != nil {
			return err
		}
		n = tag.RowsAffected()
		if n == 0 {
			return nil
		}
		// No detail: the create entry already recorded the domains.
		return appendTenant(ctx, tx, tenantID, platform.ActionUpdate, nil, nil)
	})
	if err != nil {
		return 0, fmt.Errorf("onboard: release domains: %w", err)
	}
	return n, nil
}

// RecordInvite implements keycloak.InviteWriter: it writes the tenant's
// pending invite for email, or moves the expiry of one that is still pending.
// A consumed invite stays consumed (the conflict update matches no row), so a
// repeat onboarding cannot re-arm an admin who has already signed in. Runs as
// nava_onboard in InTenantTx, so the row-level policy scopes it to the tenant.
func (s *PGStore) RecordInvite(ctx context.Context, tenantID uuid.UUID, email string, expiresAt time.Time) error {
	err := tenancy.InTenantTx(ctx, s.pool, tenantID, func(tx pgx.Tx) error {
		// SET names expires_at only: nava_onboard has no grant on consumed_at.
		tag, err := tx.Exec(ctx, `INSERT INTO pending_invite (tenant_id, email, expires_at) VALUES ($1, $2, $3)
			ON CONFLICT (tenant_id, email) DO UPDATE SET expires_at = EXCLUDED.expires_at
			WHERE pending_invite.consumed_at IS NULL`, tenantID, email, expiresAt)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return keycloak.ErrInviteConsumed
		}
		return nil
	})
	if errors.Is(err, keycloak.ErrInviteConsumed) {
		return err
	}
	if err != nil {
		return fmt.Errorf("onboard: record invite: %w", err)
	}
	return nil
}
