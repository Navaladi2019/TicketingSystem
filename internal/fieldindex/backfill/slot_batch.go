package backfill

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"

	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The transitions' steps (slot.go), each one InTenantTx as nava_worker under
// READ COMMITTED (the InTenantTx default; the records triggers refuse any
// other level, ADR-006-E1 E1-5).
//
// Every step first reads the registry row FOR SHARE and acts only while it is
// in the state the step expects (slotRow.is). The share lock holds a
// concurrent flip of the row (an unflag to removing, the operator's next
// demote) until the step commits.
//
// The sweeps write records outside the write pipeline (I4). That is allowed
// only because px_* is derived from data (D1): each is a column-list UPDATE
// that names px_<s> and px_list_at and nothing else. It does not name data or
// updated_at, so neither records trigger fires, and data, version,
// updated_at and the audit log are untouched (CI-A3-3). Under READ COMMITTED
// an UPDATE that meets a row a writer changed after the statement began
// waits for the writer and computes its SET from the row the writer left, so
// a sweep never writes a value older than data (A3-5 step 3).
//
// The sweeps' SET lists name every px_* column and take the slot as a
// parameter. Only a WHERE or a read splices the slot column, which comes from
// fieldindex's fixed set, never from the row.

const (
	slotRowSQL = `SELECT entity_definition_id, field_key, value_type, state, storage, slot
		FROM record_index_fields WHERE tenant_id = $1 AND id = $2 FOR SHARE`
	// sweepIDsSQL is the keyset step of the promote sweep and the demote
	// rebuild: the records primary key, (tenant_id, id).
	sweepIDsSQL = `SELECT id FROM records
		WHERE tenant_id = $1 AND entity_definition_id = $2 AND id > $3
		ORDER BY id LIMIT $4`
	// coercedSQL is the FROM and WHERE of record_px_slots_sync's value for a
	// field: the coerced scalar, none for an absent, null or array value (an
	// array is never promoted, A3-2). $4 is the field key, $5 its value type.
	coercedSQL = `FROM record_field_coerce(r.data -> $4::text, $5::text) c
		WHERE jsonb_typeof(r.data -> $4::text) NOT IN ('null', 'array')`
	newNumSQL  = `(SELECT c.value_num ` + coercedSQL + `)`
	newTextSQL = `(SELECT c.value_text ` + coercedSQL + `)`
	newTSSQL   = `(SELECT c.value_ts ` + coercedSQL + `)`
	// fillSlotSQL is the promote sweep's UPDATE on the batch's records ($6):
	// slot $3 gets the value the BEFORE trigger derives from data, the other
	// four keep theirs, and px_list_at follows A3-4/P-1 (updated_at when any
	// slot is set after the update, else NULL). Every column is named, never
	// spliced, so the D-3-6 gate (internal/records/arch_test.go) can check
	// that the SET list names derived columns only.
	fillSlotSQL = `UPDATE records r SET
			px_num_1 = CASE WHEN $3::smallint = 1 THEN ` + newNumSQL + ` ELSE r.px_num_1 END,
			px_num_2 = CASE WHEN $3::smallint = 2 THEN ` + newNumSQL + ` ELSE r.px_num_2 END,
			px_text_1 = CASE WHEN $3::smallint = 3 THEN ` + newTextSQL + ` ELSE r.px_text_1 END,
			px_text_2 = CASE WHEN $3::smallint = 4 THEN ` + newTextSQL + ` ELSE r.px_text_2 END,
			px_ts_1 = CASE WHEN $3::smallint = 5 THEN ` + newTSSQL + ` ELSE r.px_ts_1 END,
			px_list_at = CASE WHEN EXISTS (SELECT 1 ` + coercedSQL + ` AND num_nonnulls(c.value_num, c.value_text, c.value_ts) > 0)
				OR ` + otherSlotsSetSQL + ` THEN r.updated_at END
		WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND r.id = ANY($6::uuid[])`
	// otherSlotsSetSQL is "a slot of the record other than $3 is set".
	otherSlotsSetSQL = `(($3::smallint <> 1 AND r.px_num_1 IS NOT NULL) OR ($3::smallint <> 2 AND r.px_num_2 IS NOT NULL)
		OR ($3::smallint <> 3 AND r.px_text_1 IS NOT NULL) OR ($3::smallint <> 4 AND r.px_text_2 IS NOT NULL)
		OR ($3::smallint <> 5 AND r.px_ts_1 IS NOT NULL))`
	// clearSlotSQL is the demote NULL sweep (A3-5 demote step 5): up to $4
	// rows of the type that still hold a value in slot $3 get NULL there,
	// found through the slot's partial index (%s, its column, is spliced
	// into the WHERE only), so no cursor is needed and a retry converges.
	// The SET list names every column, as fillSlotSQL's does.
	clearSlotSQL = `WITH d AS (
			UPDATE records r SET
				px_num_1 = CASE WHEN $3::smallint = 1 THEN NULL ELSE r.px_num_1 END,
				px_num_2 = CASE WHEN $3::smallint = 2 THEN NULL ELSE r.px_num_2 END,
				px_text_1 = CASE WHEN $3::smallint = 3 THEN NULL ELSE r.px_text_1 END,
				px_text_2 = CASE WHEN $3::smallint = 4 THEN NULL ELSE r.px_text_2 END,
				px_ts_1 = CASE WHEN $3::smallint = 5 THEN NULL ELSE r.px_ts_1 END,
				px_list_at = CASE WHEN ` + otherSlotsSetSQL + ` THEN r.updated_at END
			WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND r.%[1]s IS NOT NULL AND r.id IN (
				SELECT id FROM records WHERE tenant_id = $1 AND entity_definition_id = $2 AND %[1]s IS NOT NULL LIMIT $4)
			RETURNING 1)
		SELECT count(*) FROM d`
	// freeSlotSQL is demote step 6: the slot is cleared, freeing it for the
	// next promotion, only once no record of the type holds a value in it,
	// so the next field given the slot never matches a stale value (A3-5,
	// TA re-check fix 3).
	// FieldIndexRemove runs it too, for an unflagged promoted field (A3-5
	// unflag step 5, D-7A3-5): $5 is the state the row must be in, ready after
	// a demotion, removing after an unflag.
	freeSlotSQL = `UPDATE record_index_fields SET slot = NULL, updated_at = now()
		WHERE tenant_id = $1 AND id = $2 AND state = $5 AND storage = 'side' AND slot = $3
		AND NOT EXISTS (SELECT 1 FROM records WHERE tenant_id = $1 AND entity_definition_id = $4 AND %s IS NOT NULL)`
	// The four flips. Each changes the row only from the state before it.
	promoteStorageSQL = `UPDATE record_index_fields SET storage = 'slot', updated_at = now()
		WHERE tenant_id = $1 AND id = $2 AND state = 'promoting' AND storage = 'side' AND slot IS NOT NULL`
	promoteReadySQL = `UPDATE record_index_fields SET state = 'ready', updated_at = now()
		WHERE tenant_id = $1 AND id = $2 AND state = 'promoting' AND storage = 'slot'`
	demoteStorageSQL = `UPDATE record_index_fields SET storage = 'side', updated_at = now()
		WHERE tenant_id = $1 AND id = $2 AND state = 'demoting' AND storage = 'slot'`
	demoteReadySQL = `UPDATE record_index_fields SET state = 'ready', updated_at = now()
		WHERE tenant_id = $1 AND id = $2 AND state = 'demoting' AND storage = 'side'`
	// removeStorageSQL is the unflag's flip (A3-5 unflag step 2, D-7A3-5): a
	// removing field on its slot moves to storage side, so the BEFORE
	// trigger's predicate (storage = 'slot' OR state IN ('promoting',
	// 'demoting')) no longer holds for it and no write fills px_<s> again
	// once the barrier after it has passed.
	removeStorageSQL = `UPDATE record_index_fields SET storage = 'side', updated_at = now()
		WHERE tenant_id = $1 AND id = $2 AND state = 'removing' AND storage = 'slot'`
)

// slotRow is the part of a registry row a transition step reads.
type slotRow struct {
	entityDefinition uuid.UUID
	key              string
	valueType        fieldindex.ValueType
	state            fieldindex.State
	storage          fieldindex.Storage
	slot             *int16
}

// is reports whether the row is in state, on storage ("" for either), and
// holds a slot.
func (r slotRow) is(state fieldindex.State, storage fieldindex.Storage) bool {
	return r.slot != nil && r.state == state && (storage == "" || r.storage == storage)
}

// lockSlotRow reads c's registry row FOR SHARE in tx. ok is false when the
// row is gone.
func lockSlotRow(ctx context.Context, tx pgx.Tx, c child) (slotRow, bool, error) {
	var r slotRow
	var vt, state, storage string
	err := tx.QueryRow(ctx, slotRowSQL, c.tenant, c.field).
		Scan(&r.entityDefinition, &r.key, &vt, &state, &storage, &r.slot)
	if errors.Is(err, pgx.ErrNoRows) {
		return slotRow{}, false, nil
	}
	if err != nil {
		return slotRow{}, false, fmt.Errorf("lock registry row: %w", err)
	}
	r.valueType, r.state, r.storage = fieldindex.ValueType(vt), fieldindex.State(state), fieldindex.Storage(storage)
	return r, true, nil
}

// column returns the row's slot column, from fieldindex's fixed set.
func (r slotRow) column() (string, error) {
	col, ok := fieldindex.SlotColumn(*r.slot)
	if !ok {
		return "", fmt.Errorf("registry row has slot %d", *r.slot)
	}
	return col, nil
}

// nextIDs returns up to size record ids of def after cursor (nil: from the
// start), in id order.
func nextIDs(ctx context.Context, tx pgx.Tx, c child, def uuid.UUID, cursor *uuid.UUID, size int, sql string) ([]uuid.UUID, error) {
	after := uuid.Nil
	if cursor != nil {
		after = *cursor
	}
	rows, err := tx.Query(ctx, sql, c.tenant, def, after, size)
	if err != nil {
		return nil, fmt.Errorf("next records: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("next records: %w", err)
	}
	return ids, nil
}

// cursorAfter is the next cursor after a batch of ids: the last id when the
// batch was full, else nil (the sweep is done).
func cursorAfter(ids []uuid.UUID, size int) *uuid.UUID {
	if len(ids) < size {
		return nil
	}
	last := ids[len(ids)-1]
	return &last
}

// fillSlot is one batch of the promote sweep (A3-5 step 3), while c's row is
// promoting: px_<s> and px_list_at of the next size records of the type
// after cursor are set from data. It returns the next cursor, nil when done
// or when the row is no longer promoting.
func fillSlot(ctx context.Context, pool *pgxpool.Pool, c child, cursor *uuid.UUID, size int) (*uuid.UUID, error) {
	var next *uuid.UUID
	err := tenancy.InTenantTx(ctx, pool, c.tenant, func(tx pgx.Tx) error {
		next = nil
		row, ok, err := lockSlotRow(ctx, tx, c)
		if err != nil || !ok || !row.is(fieldindex.StatePromoting, "") {
			return err
		}
		if _, err := row.column(); err != nil {
			return err
		}
		ids, err := nextIDs(ctx, tx, c, row.entityDefinition, cursor, size, sweepIDsSQL)
		if err != nil || len(ids) == 0 {
			return err
		}
		if _, err := tx.Exec(ctx, fillSlotSQL, c.tenant, row.entityDefinition, *row.slot, row.key, string(row.valueType), ids); err != nil {
			return fmt.Errorf("fill slot: %w", err)
		}
		next = cursorAfter(ids, size)
		return nil
	})
	return next, err
}

// rebuildSide is one batch of the demote rebuild (A3-5 demote step 2, D10),
// while c's row is demoting: the next size records of the type after cursor,
// FOR SHARE, get their side rows of the field deleted and inserted again from
// data, as a backfill batch does (batch.go (b), (c)). It returns the next
// cursor, nil when done or when the row is no longer demoting. Values that do
// not coerce are not counted again: the records trigger counted them when
// they were written.
func rebuildSide(ctx context.Context, pool *pgxpool.Pool, c child, cursor *uuid.UUID, size int) (*uuid.UUID, error) {
	var next *uuid.UUID
	err := tenancy.InTenantTx(ctx, pool, c.tenant, func(tx pgx.Tx) error {
		next = nil
		row, ok, err := lockSlotRow(ctx, tx, c)
		if err != nil || !ok || !row.is(fieldindex.StateDemoting, "") {
			return err
		}
		table, ok := row.valueType.SideTable()
		col, ok2 := valueColumn(row.valueType)
		if !ok || !ok2 {
			return fmt.Errorf("registry row has value type %q", row.valueType)
		}
		ids, err := nextIDs(ctx, tx, c, row.entityDefinition, cursor, size, nextIDsSQL)
		if err != nil || len(ids) == 0 {
			return err
		}
		if _, err := tx.Exec(ctx, fmt.Sprintf(deleteSideSQL, table), c.tenant, c.field, ids); err != nil {
			return fmt.Errorf("delete side rows: %w", err)
		}
		var uncoerced int64
		if err := tx.QueryRow(ctx, fmt.Sprintf(insertSideSQL, table, col), c.tenant, c.field, ids, row.key, string(row.valueType)).Scan(&uncoerced); err != nil {
			return fmt.Errorf("insert side rows: %w", err)
		}
		next = cursorAfter(ids, size)
		return nil
	})
	return next, err
}

// flipSlot runs one of the four flips on c's row.
func flipSlot(ctx context.Context, pool *pgxpool.Pool, c child, sql string) error {
	return tenancy.InTenantTx(ctx, pool, c.tenant, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, sql, c.tenant, c.field)
		return err
	})
}

// purgeSide is one batch of the promote purge (A3-5 step 6, D11 steps 3 and
// 4), while c's row is ready on its slot: up to size of the field's side
// rows deleted. It reports whether it deleted a full batch.
func purgeSide(ctx context.Context, pool *pgxpool.Pool, c child, size int) (bool, error) {
	more := false
	err := tenancy.InTenantTx(ctx, pool, c.tenant, func(tx pgx.Tx) error {
		more = false
		row, ok, err := lockSlotRow(ctx, tx, c)
		if err != nil || !ok || !row.is(fieldindex.StateReady, fieldindex.StorageSlot) {
			return err
		}
		table, ok := row.valueType.SideTable()
		if !ok {
			return fmt.Errorf("registry row has value type %q", row.valueType)
		}
		var n int
		if err := tx.QueryRow(ctx, fmt.Sprintf(removeBatchSQL, table), c.tenant, c.field, size).Scan(&n); err != nil {
			return fmt.Errorf("purge side rows: %w", err)
		}
		more = n >= size
		return nil
	})
	return more, err
}

// clearSlot is one batch of the NULL sweep (A3-5 demote step 5, and unflag
// step 3), while c's row is in state on its side table and still holds the
// slot: up to size records of the type that hold a value in the slot get
// NULL. It reports whether it cleared a full batch.
func clearSlot(ctx context.Context, pool *pgxpool.Pool, c child, state fieldindex.State, size int) (bool, error) {
	more := false
	err := tenancy.InTenantTx(ctx, pool, c.tenant, func(tx pgx.Tx) error {
		more = false
		row, ok, err := lockSlotRow(ctx, tx, c)
		if err != nil || !ok || !row.is(state, fieldindex.StorageSide) {
			return err
		}
		col, err := row.column()
		if err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, fmt.Sprintf(clearSlotSQL, col), c.tenant, row.entityDefinition, *row.slot, size).Scan(&n); err != nil {
			return fmt.Errorf("clear slot: %w", err)
		}
		more = n >= size
		return nil
	})
	return more, err
}

// freeSlot is demote step 6 and unflag steps 4 and 5: c's slot is cleared,
// while the row is in state on its side table, once no record of the type
// holds a value in it (the NOT EXISTS is the assertion, in the same
// statement). It reports whether values are still there (a record the sweep
// has not reached), so the workflow goes back to clearSlot. freed, when set,
// runs in the transaction right after the slot is cleared (test-only).
func freeSlot(ctx context.Context, pool *pgxpool.Pool, c child, state fieldindex.State, freed func(context.Context, pgx.Tx)) (bool, error) {
	left := false
	err := tenancy.InTenantTx(ctx, pool, c.tenant, func(tx pgx.Tx) error {
		left = false
		row, ok, err := lockSlotRow(ctx, tx, c)
		if err != nil || !ok || !row.is(state, fieldindex.StorageSide) {
			return err
		}
		col, err := row.column()
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, fmt.Sprintf(freeSlotSQL, col), c.tenant, c.field, *row.slot, row.entityDefinition, string(state))
		if err != nil {
			return fmt.Errorf("free slot: %w", err)
		}
		left = tag.RowsAffected() == 0
		if !left && freed != nil {
			freed(ctx, tx)
		}
		return nil
	})
	return left, err
}

// removeStorage is unflag step 2: c's row, removing, moves to storage side.
// It reports whether the row still holds a slot, so the removal runs the
// barrier and the NULL sweep before it retires the row. A row that is gone,
// not removing, or holds no slot reports false.
func removeStorage(ctx context.Context, pool *pgxpool.Pool, c child) (bool, error) {
	held := false
	err := tenancy.InTenantTx(ctx, pool, c.tenant, func(tx pgx.Tx) error {
		held = false
		if _, err := tx.Exec(ctx, removeStorageSQL, c.tenant, c.field); err != nil {
			return fmt.Errorf("remove storage: %w", err)
		}
		row, ok, err := lockSlotRow(ctx, tx, c)
		if err != nil || !ok {
			return err
		}
		held = row.is(fieldindex.StateRemoving, fieldindex.StorageSide)
		return nil
	})
	return held, err
}

// slotChildOf parses the calling workflow's id as a wt child's.
func slotChildOf(ctx context.Context, wt string) (child, error) {
	c, err := parseChildID(activity.GetInfo(ctx).WorkflowExecution.ID, wt)
	if err != nil {
		return child{}, temporal.NewNonRetryableApplicationError("field index: "+err.Error(), ErrTypeNoChild, nil)
	}
	return c, nil
}

// pending is Pending with c's field when more is set.
func pending(c child, more bool) Pending {
	if more {
		return Pending{Field: &c.field}
	}
	return Pending{}
}

// PromoteSweep is promote step 3: one batch of the slot sweep after the
// cursor.
func (a *Activities) PromoteSweep(ctx context.Context, in Cursor) (Cursor, error) {
	c, err := slotChildOf(ctx, fieldindex.PromoteWorkflowType)
	if err != nil {
		return Cursor{}, err
	}
	next, err := fillSlot(ctx, a.Pool, c, in.Cursor, a.batchSize())
	if err != nil {
		return Cursor{}, fmt.Errorf("field index promote sweep: %w", err)
	}
	return Cursor{Cursor: next}, nil
}

// PromoteStorage is promote step 4: storage = slot, so filters read the
// slot.
func (a *Activities) PromoteStorage(ctx context.Context) error {
	return a.flip(ctx, fieldindex.PromoteWorkflowType, promoteStorageSQL, "promote storage")
}

// PromoteReady is promote step 5: state = ready, the dual write off.
func (a *Activities) PromoteReady(ctx context.Context) error {
	return a.flip(ctx, fieldindex.PromoteWorkflowType, promoteReadySQL, "promote ready")
}

// PurgeSide is promote step 6: one batch of the field's side rows deleted.
// Its result is Pending with the field while a full batch was deleted.
func (a *Activities) PurgeSide(ctx context.Context) (Pending, error) {
	c, err := slotChildOf(ctx, fieldindex.PromoteWorkflowType)
	if err != nil {
		return Pending{}, err
	}
	more, err := purgeSide(ctx, a.Pool, c, a.batchSize())
	if err != nil {
		return Pending{}, fmt.Errorf("field index purge: %w", err)
	}
	if !more {
		a.logger().InfoContext(ctx, "field index promoted", a.attrs(ctx)...)
	}
	return pending(c, more), nil
}

// DemoteRebuild is demote step 2: one batch of the side-row rebuild after
// the cursor.
func (a *Activities) DemoteRebuild(ctx context.Context, in Cursor) (Cursor, error) {
	c, err := slotChildOf(ctx, fieldindex.DemoteWorkflowType)
	if err != nil {
		return Cursor{}, err
	}
	next, err := rebuildSide(ctx, a.Pool, c, in.Cursor, a.batchSize())
	if err != nil {
		return Cursor{}, fmt.Errorf("field index demote rebuild: %w", err)
	}
	return Cursor{Cursor: next}, nil
}

// DemoteStorage is demote step 3: storage = side, so filters read the side
// table.
func (a *Activities) DemoteStorage(ctx context.Context) error {
	return a.flip(ctx, fieldindex.DemoteWorkflowType, demoteStorageSQL, "demote storage")
}

// DemoteReady is demote step 4: state = ready, the dual write off.
func (a *Activities) DemoteReady(ctx context.Context) error {
	return a.flip(ctx, fieldindex.DemoteWorkflowType, demoteReadySQL, "demote ready")
}

// clearingChildOf parses the calling workflow's id as a demotion's or a
// removal's, the two children that run the NULL sweep (D-7A3-5), and returns
// the state the registry row must be in for it: ready after a demotion,
// removing after an unflag.
func clearingChildOf(ctx context.Context) (child, fieldindex.State, error) {
	id := activity.GetInfo(ctx).WorkflowExecution.ID
	if c, err := parseChildID(id, fieldindex.DemoteWorkflowType); err == nil {
		return c, fieldindex.StateReady, nil
	}
	if c, err := parseChildID(id, fieldindex.RemoveWorkflowType); err == nil {
		return c, fieldindex.StateRemoving, nil
	}
	return child{}, "", temporal.NewNonRetryableApplicationError("field index: "+errNotChildID.Error(), ErrTypeNoChild, nil)
}

// ClearSlot is demote step 5 and unflag step 3: one batch of px_<s> set to
// NULL. Its result is Pending with the field while a full batch was
// cleared.
func (a *Activities) ClearSlot(ctx context.Context) (Pending, error) {
	c, state, err := clearingChildOf(ctx)
	if err != nil {
		return Pending{}, err
	}
	more, err := clearSlot(ctx, a.Pool, c, state, a.batchSize())
	if err != nil {
		return Pending{}, fmt.Errorf("field index clear slot: %w", err)
	}
	return pending(c, more), nil
}

// FreeSlot is demote step 6 and unflag steps 4 and 5: the slot cleared once
// px_<s> is NULL for every record of the type. Its result is Pending with
// the field when a value is still there, so the workflow goes back to
// ClearSlot.
func (a *Activities) FreeSlot(ctx context.Context) (Pending, error) {
	c, state, err := clearingChildOf(ctx)
	if err != nil {
		return Pending{}, err
	}
	left, err := freeSlot(ctx, a.Pool, c, state, a.slotFreed)
	if err != nil {
		return Pending{}, fmt.Errorf("field index free slot: %w", err)
	}
	if !left && state == fieldindex.StateReady {
		a.logger().InfoContext(ctx, "field index demoted", a.attrs(ctx)...)
	}
	return pending(c, left), nil
}

// RemoveStorage is unflag step 2: a removing field on its slot moves to
// storage side. Its result is Pending with the field while the row holds a
// slot, so the removal runs the barrier and the NULL sweep first.
func (a *Activities) RemoveStorage(ctx context.Context) (Pending, error) {
	c, err := slotChildOf(ctx, fieldindex.RemoveWorkflowType)
	if err != nil {
		return Pending{}, err
	}
	held, err := removeStorage(ctx, a.Pool, c)
	if err != nil {
		return Pending{}, fmt.Errorf("field index remove storage: %w", err)
	}
	return pending(c, held), nil
}

func (a *Activities) flip(ctx context.Context, wt, sql, step string) error {
	c, err := slotChildOf(ctx, wt)
	if err != nil {
		return err
	}
	if err := flipSlot(ctx, a.Pool, c, sql); err != nil {
		return fmt.Errorf("field index %s: %w", step, err)
	}
	return nil
}
