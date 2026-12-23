package onboard

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/requestid"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// stateProvisioning is tenants.state of a setup that has not finished.
const stateProvisioning = "provisioning"

var _ AbandonStore = (*PGStore)(nil)

// TryLock takes the lock Lock takes, with a connection slot, and waits for
// neither (ADR-018 D6): ErrNoSlot or ErrLockBusy.
func (s *PGStore) TryLock(ctx context.Context, tenantID uuid.UUID) (TenantLock, error) {
	select {
	case s.sem <- struct{}{}:
	default:
		return nil, ErrNoSlot
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		<-s.sem
		return nil, fmt.Errorf("onboard: try lock: %w", err)
	}
	release := func() { _ = tx.Rollback(context.WithoutCancel(ctx)); <-s.sem }
	var got bool
	if err := tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended($1, 0))", lockKey(tenantID)).Scan(&got); err != nil {
		release()
		return nil, fmt.Errorf("onboard: try lock: %w", err)
	}
	if !got {
		release()
		return nil, ErrLockBusy
	}
	return &pgLock{tx: tx, release: release}, nil
}

// inCancelTx is tenancy.InTenantTx for a tenant id that came from an operator
// route's path (ADR-018 D11): the nil id names no tenant.
func (s *PGStore) inCancelTx(ctx context.Context, tenantID uuid.UUID, fn func(pgx.Tx) error) error {
	if tenantID == uuid.Nil {
		return ErrUnknownTenant
	}
	return tenancy.InTenantTx(ctx, s.pool, tenantID, fn)
}

// AbandonTarget reads the tenant and the domains it still owns, sorted;
// ErrUnknownTenant when there is none.
func (s *PGStore) AbandonTarget(ctx context.Context, tenantID uuid.UUID) (AbandonTarget, error) {
	var t AbandonTarget
	err := s.inCancelTx(ctx, tenantID, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, "SELECT state, created_at FROM tenants WHERE id = $1", tenantID).Scan(&t.State, &t.CreatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUnknownTenant
		}
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "SELECT domain FROM tenant_email_domain WHERE tenant_id = $1", tenantID)
		if err != nil {
			return err
		}
		t.Domains, err = pgx.CollectRows(rows, pgx.RowTo[string])
		slices.Sort(t.Domains)
		return err
	})
	if err != nil {
		return AbandonTarget{}, fmt.Errorf("onboard: read the tenant to cancel: %w", err)
	}
	return t, nil
}

// MarkAbandoned is step 1 of the cancel (ADR-018 D4), one transaction: the
// tenant goes from provisioning to abandoned and its binding is deleted, with
// one state_change entry by the operator. On a tenant that is already
// abandoned it deletes a binding a late setup left, with one update entry, or
// writes nothing. An active or suspended tenant is ErrNotAbandonable.
//
// The transaction must run READ COMMITTED (the server's default, which
// tenancy.InTenantTx keeps), and the UPDATE must come before the DELETE. The
// UPDATE waits for a Bind that holds the row FOR SHARE; the binding that Bind
// then commits is visible to the DELETE only because each statement takes its
// own snapshot. At REPEATABLE READ the DELETE would keep the UPDATE's older
// snapshot and leave the binding.
// TestTick1525CancelDeletesABindingCommittedWhileItWaited pins it.
func (s *PGStore) MarkAbandoned(ctx context.Context, r AbandonRequest) (int64, error) {
	var version int64
	err := s.inCancelTx(ctx, r.TenantID, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, "UPDATE tenants SET state = 'abandoned' WHERE id = $1 AND state = 'provisioning' RETURNING state_version", r.TenantID).Scan(&version)
		marked := err == nil
		if errors.Is(err, pgx.ErrNoRows) {
			var state string
			err = tx.QueryRow(ctx, "SELECT state, state_version FROM tenants WHERE id = $1", r.TenantID).Scan(&state, &version)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrUnknownTenant
			}
			if err == nil && state != stateAbandoned {
				return ErrNotAbandonable
			}
		}
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, "DELETE FROM tenant_identity_binding WHERE tenant_id = $1", r.TenantID)
		switch {
		case err != nil:
			return err
		case marked:
			return appendCancel(ctx, tx, r.TenantID, r.Operator, platform.ActionStateChange,
				platform.TenantDetail{State: stateProvisioning},
				platform.TenantDetail{State: stateAbandoned, ReasonCode: r.ReasonCode, Reference: r.Reference})
		case tag.RowsAffected() > 0:
			// nava_onboard may not read which organization it named, only that
			// it was there; the alias follows from the tenant id.
			return appendCancel(ctx, tx, r.TenantID, r.Operator, platform.ActionUpdate,
				platform.TenantDetail{State: stateAbandoned, IdPAliases: []string{keycloak.TenantIdPAlias(r.TenantID)}},
				platform.TenantDetail{State: stateAbandoned})
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("onboard: mark abandoned: %w", err)
	}
	return version, nil
}

// ReleaseDomains is step 3 of the cancel: it deletes the email domains the
// tenant claimed in Begin and returns them, sorted, with one update entry by
// the operator that lists them; none freed, no entry. The email_domain_release
// policy limits the DELETE to the tenant of the transaction once it is
// abandoned (ADR-018 D9), so a provisioning or live tenant's rows, and another
// tenant's, are no rows.
func (s *PGStore) ReleaseDomains(ctx context.Context, tenantID uuid.UUID, op identity.Operator) ([]string, error) {
	var freed []string
	err := s.inCancelTx(ctx, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "DELETE FROM tenant_email_domain WHERE tenant_id = $1 RETURNING domain", tenantID)
		if err != nil {
			return err
		}
		if freed, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil || len(freed) == 0 {
			return err
		}
		slices.Sort(freed)
		return appendCancel(ctx, tx, tenantID, op, platform.ActionUpdate,
			platform.TenantDetail{State: stateAbandoned},
			platform.TenantDetail{State: stateAbandoned, FreedEmailDomains: freed})
	})
	if err != nil {
		return nil, fmt.Errorf("onboard: release domains: %w", err)
	}
	return freed, nil
}

// appendCancel writes one platform entry of the cancel inside tx. The actor is
// the validated operator, as for a suspend (ADR-018 D8).
func appendCancel(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, op identity.Operator, action platform.Action, before, after platform.TenantDetail) error {
	actor, err := platform.OperatorActor(op)
	if err != nil {
		return err
	}
	_, err = platform.AppendPlatform(ctx, tx, platform.PlatformEntry{
		Actor: actor, Action: action, SubjectType: subjects.PlatformTenant,
		SubjectKey: tenantID.String(), Source: platform.SourceSystem, RequestID: requestid.FromContext(ctx),
		Detail: platform.Change{Before: before, After: after},
	})
	return err
}
