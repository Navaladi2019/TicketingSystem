package pipeline

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/records/store"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// actionNoWrite is the record_write_keys action of a workflow step that
// finished and changed nothing (ADR-024 D14).
const actionNoWrite = "no_write"

// WayOutNext is the way out of a workflow step whose change was saved; a saved
// change with no stored way out took it too.
const WayOutNext = "next"

// StoredWayOut returns the way out stored for the workflow step that holds
// key, and whether the step has finished: its change was saved, or it changed
// nothing (StoreNoWrite). A saved change with no stored way out took
// WayOutNext. It evaluates and writes nothing. tx must come from
// tenancy.InTenantTx of actor's tenant.
//
// A key that names a create or another record's step is
// *ErrIdempotencyConflict.
func StoredWayOut(ctx context.Context, tx pgx.Tx, actor identity.Principal, recordID uuid.UUID, key string) (string, bool, error) {
	k, err := storedKeyOf(ctx, tx, actor, key)
	if err != nil || k == nil {
		return "", false, err
	}
	if k.RecordID != recordID || (k.Action != OpUpdate.String() && k.Action != actionNoWrite) {
		return "", false, &ErrIdempotencyConflict{}
	}
	if k.WayOut == "" {
		return WayOutNext, true, nil
	}
	return k.WayOut, true, nil
}

// storedKeyOf reads actor's write key row, or nil when there is none.
func storedKeyOf(ctx context.Context, tx pgx.Tx, actor identity.Principal, key string) (*store.WriteKey, error) {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("pipeline: %w", err)
	}
	if actor.TenantID != tenant {
		return nil, authz.ErrForbidden
	}
	k, err := store.WriteKeyByKey(ctx, tx, tenant, optional(actor.PrincipalID), key)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil //nolint:nilnil // no row, as documented
	}
	if err != nil {
		return nil, fmt.Errorf("pipeline: %w", err)
	}
	return k, nil
}

// NoWrite is a workflow step that finished and changed nothing.
type NoWrite struct {
	// Actor is the step's writer, as in the Command that was refused.
	Actor    identity.Principal
	RecordID uuid.UUID
	// Version is the record's version the change was refused at.
	Version        int64
	IdempotencyKey string
	// WayOut is the way out the step took.
	WayOut string
	// AfterLock runs once the record is locked and before the row is inserted,
	// as Command.AfterLock does. Its error is returned as it is.
	AfterLock func(ctx context.Context, tx pgx.Tx) error
}

// noWriteRecordSQL reads what a no_write row says about its record and takes
// the lock the row's foreign key takes anyway. It lets another write to the
// record go ahead: the row says what was refused, at version $3, and a write that
// commits later does not change that. One that committed before leaves no row.
const noWriteRecordSQL = `SELECT entity_definition_id, number, version, schema_version
FROM records WHERE tenant_id = $1 AND id = $2 AND version = $3 FOR KEY SHARE`

// recordExistsSQL tells a record that moved on from none, in a statement after
// noWriteRecordSQL.
const recordExistsSQL = `SELECT EXISTS (SELECT 1 FROM records WHERE tenant_id = $1 AND id = $2)`

// StoreNoWrite claims the step's idempotency key for a step that changed
// nothing, so a repeat finds its way out (StoredWayOut). It writes that one row:
// no audit entry, no event. If the change was tried in tx, the caller has rolled
// it back to a savepoint. A key another attempt holds is a concurrent
// *ErrIdempotencyConflict, and tx is unusable then. A record that is no longer at
// n.Version is ErrVersionConflict, and the step judges the change again; one the
// tenant does not have is ErrNotFound.
func StoreNoWrite(ctx context.Context, tx pgx.Tx, n NoWrite) error {
	if n.IdempotencyKey == "" || n.RecordID == uuid.Nil || n.Version < 1 || n.WayOut == "" || n.AfterLock == nil {
		return fmt.Errorf("%w: a step that changed nothing names its record, version, key, way out and after-lock hook", ErrInvalidCommand)
	}
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return fmt.Errorf("pipeline: %w", err)
	}
	if n.Actor.TenantID != tenant {
		return authz.ErrForbidden
	}
	k := store.WriteKey{TenantID: tenant, IdempotencyKey: n.IdempotencyKey, Action: actionNoWrite, RecordID: n.RecordID,
		ActorPrincipalID: optional(n.Actor.PrincipalID), WayOut: n.WayOut}
	// The record first, then the hook's row: the order every step takes them in.
	err = tx.QueryRow(ctx, noWriteRecordSQL, tenant, n.RecordID, n.Version).Scan(&k.DefinitionID, &k.Number, &k.Version, &k.SchemaVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		var exists bool
		if err := tx.QueryRow(ctx, recordExistsSQL, tenant, n.RecordID).Scan(&exists); err != nil {
			return fmt.Errorf("pipeline: look for record: %w", err)
		}
		if exists {
			return ErrVersionConflict
		}
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("pipeline: read record: %w", err)
	}
	if err := n.AfterLock(ctx, tx); err != nil {
		return err
	}
	if err := store.InsertWriteKey(ctx, tx, &k); err != nil {
		if errors.Is(err, store.ErrDuplicateKey) {
			return &ErrIdempotencyConflict{Concurrent: true}
		}
		return fmt.Errorf("pipeline: %w", err)
	}
	return nil
}
