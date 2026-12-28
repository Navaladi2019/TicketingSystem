package store

// Batched forms of the store's statements (TICK-648). Each Queue function
// adds one statement to a pgx.Batch the caller sends in its tenancy.InTenantTx
// transaction, whose BEGIN already set the tenant, and fills its destination
// when the batch's results are read (pgx.BatchResults.Close). A not-found
// result is a zero destination, never a batch error; any other failure fails
// the batch, wrapped as the unbatched function wraps it.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/records/numbering"
)

// queueExec queues sql as a statement whose failure is wrap(err). pgx's own
// Exec callback is not called on a failure, so the item reads its result
// itself.
func queueExec(b *pgx.Batch, wrap func(error) error, sql string, args ...any) {
	qq := b.Queue(sql, args...)
	qq.Fn = func(br pgx.BatchResults) error {
		if _, err := br.Exec(); err != nil {
			return wrap(err)
		}
		return nil
	}
}

// QueueDefinitionID queues DefinitionID: *dst is the id of the tenant's
// entity type key, or uuid.Nil when it has none.
func QueueDefinitionID(b *pgx.Batch, tenantID uuid.UUID, key string, dst *uuid.UUID) {
	b.Queue(`SELECT id FROM entity_definitions WHERE tenant_id = $1 AND key = $2`, tenantID, key).
		QueryRow(func(row pgx.Row) error {
			err := row.Scan(dst)
			if errors.Is(err, pgx.ErrNoRows) {
				*dst = uuid.Nil
				return nil
			}
			if err != nil {
				return fmt.Errorf("records/store: read entity type: %w", err)
			}
			return nil
		})
}

// QueueDefinitionIDAndFlag is QueueDefinitionID with one more column in the
// same statement: *flag is the boolean SQL expression flagSQL evaluated on
// the tenant's entity type row, aliased e (false when it has none). flagSQL
// must be a constant of the caller's package, never built from input
// (pipeline.CreateTriggerQueuer); it lets a check ride on this read without
// a statement of its own (TICK-711).
func QueueDefinitionIDAndFlag(b *pgx.Batch, tenantID uuid.UUID, key, flagSQL string, dst *uuid.UUID, flag *bool) {
	b.Queue(`SELECT e.id, (`+flagSQL+`) FROM entity_definitions e WHERE e.tenant_id = $1 AND e.key = $2`, tenantID, key).
		QueryRow(func(row pgx.Row) error {
			err := row.Scan(dst, flag)
			if errors.Is(err, pgx.ErrNoRows) {
				*dst, *flag = uuid.Nil, false
				return nil
			}
			if err != nil {
				return fmt.Errorf("records/store: read entity type: %w", err)
			}
			return nil
		})
}

// QueueDefinitionIDAndUnit is QueueDefinitionIDAndFlag (QueueDefinitionID
// when flagSQL is "", *flag then untouched) with the primary org unit of
// principal (ADR-010 D8) in the same statement: *unit is it, nil when the
// principal has none or the tenant has no such entity type. A create's write
// check needs the record's unit before anything else is read (TICK-950); this
// reads it without a statement of its own.
func QueueDefinitionIDAndUnit(b *pgx.Batch, tenantID uuid.UUID, key, flagSQL string, principal uuid.UUID, dst *uuid.UUID, flag *bool, unit **uuid.UUID) {
	if flagSQL == "" {
		flagSQL = "false"
	}
	b.Queue(`SELECT e.id, (`+flagSQL+`), (SELECT m.org_unit_id FROM org_unit_members m WHERE m.tenant_id = $1 AND m.principal_id = $3 AND m.is_primary)
		FROM entity_definitions e WHERE e.tenant_id = $1 AND e.key = $2`, tenantID, key, principal).
		QueryRow(func(row pgx.Row) error {
			var f bool
			err := row.Scan(dst, &f, unit)
			if errors.Is(err, pgx.ErrNoRows) {
				*dst, *unit = uuid.Nil, nil
				f = false
				err = nil
			}
			if err != nil {
				return fmt.Errorf("records/store: read entity type: %w", err)
			}
			if flag != nil {
				*flag = f
			}
			return nil
		})
}

// QueueGet queues Get: *dst is the record, or nil when the tenant has no
// such pipeline record.
func QueueGet(b *pgx.Batch, tenantID, id uuid.UUID, dst **Record) {
	b.Queue(recordSelect, tenantID, id).QueryRow(func(row pgx.Row) error {
		r, err := scan(row)
		if errors.Is(err, ErrNotFound) {
			*dst = nil
			return nil
		}
		*dst = r
		return err
	})
}

// PrimaryUnit is principal's primary org unit in the tenant, read in the
// caller's transaction (under its RLS); nil when it has none.
func PrimaryUnit(ctx context.Context, tx pgx.Tx, tenantID, principal uuid.UUID) (*uuid.UUID, error) {
	var unit *uuid.UUID
	if err := tx.QueryRow(ctx, primaryUnitSQL, tenantID, principal).Scan(&unit); err != nil {
		return nil, fmt.Errorf("records/store: read primary unit: %w", err)
	}
	return unit, nil
}

// primaryUnitSQL always returns one row: the unit, or NULL.
const primaryUnitSQL = `SELECT (SELECT m.org_unit_id FROM org_unit_members m WHERE m.tenant_id = $1 AND m.principal_id = $2 AND m.is_primary)`

// QueueGroupLive queues GroupLive: *dst reports whether the tenant has group
// id, not tombstoned.
func QueueGroupLive(b *pgx.Batch, tenantID, id uuid.UUID, dst *bool) {
	b.Queue(`SELECT EXISTS (SELECT 1 FROM groups WHERE tenant_id = $1 AND id = $2 AND deleted_at IS NULL)`, tenantID, id).
		QueryRow(func(row pgx.Row) error {
			if err := row.Scan(dst); err != nil {
				return fmt.Errorf("records/store: read group: %w", err)
			}
			return nil
		})
}

// QueueRefuseExternalAssignee queues RefuseExternalAssignee: *dst is the
// refusal, or nil.
func QueueRefuseExternalAssignee(b *pgx.Batch, tenantID, id uuid.UUID, dst *error) {
	b.Queue(externalPrincipalSQL, tenantID, id).QueryRow(func(row pgx.Row) error {
		external, err := scanExternal(row)
		if external {
			*dst = externalAssignee()
		}
		return err
	})
}

// QueueWriteKeyByKey queues WriteKeyByKey: *dst is the write by actor that
// holds key, or nil when there is none.
func QueueWriteKeyByKey(b *pgx.Batch, tenantID uuid.UUID, actor *uuid.UUID, key string, dst **WriteKey) {
	b.Queue(writeKeySelect, tenantID, key, actor).QueryRow(func(row pgx.Row) error {
		k := WriteKey{TenantID: tenantID, IdempotencyKey: key, ActorPrincipalID: actor}
		err := row.Scan(&k.DefinitionID, &k.Action, &k.RecordID, &k.Number, &k.Version, &k.SchemaVersion, &k.AuditEntryID)
		if errors.Is(err, pgx.ErrNoRows) {
			*dst = nil
			return nil
		}
		if err != nil {
			return fmt.Errorf("records/store: read write key: %w", err)
		}
		*dst = &k
		return nil
	})
}

// QueueLockUnique queues LockUnique.
func QueueLockUnique(b *pgx.Batch, tenantID, entityDefinitionID uuid.UUID, field, canonical string) {
	queueExec(b, func(err error) error { return fmt.Errorf("records/store: lock unique value: %w", err) },
		lockUniqueSQL, tenantID, entityDefinitionID, field, canonical)
}

// QueueUniqueTaken queues UniqueTaken: *dst reports whether another record
// holds value in field. Queue it after the value's QueueLockUnique in the
// same batch: PostgreSQL runs a batch's statements in order, and at READ
// COMMITTED the check's snapshot is taken after the lock was granted.
func QueueUniqueTaken(b *pgx.Batch, tenantID, entityDefinitionID, except uuid.UUID,
	field string, value any, fixed map[string]string, dst *bool) error {
	sql, args, err := uniqueTakenSQL(tenantID, entityDefinitionID, except, field, value, fixed)
	if err != nil {
		return err
	}
	b.Queue(sql, args...).QueryRow(func(row pgx.Row) error {
		if err := row.Scan(dst); err != nil {
			return fmt.Errorf("records/store: check unique value: %w", err)
		}
		return nil
	})
	return nil
}

// QueuePayloadPreview queues the payload PayloadJSON would return for r once
// inserted: the same expression, over r's values as bind parameters instead
// of the stored row, so *dst holds PostgreSQL's own jsonb text of them.
// QueueInsertRecord returns the stored row's payload, which the pipeline
// compares with this one, so an audit diff built from the preview is the
// stored row's.
//
// The same statement reads the org unit r gets (ADR-010 D8): the primary unit
// of r.RequesterID in r.TenantID, in the caller's transaction and so under
// its RLS, NULL with no requester or no primary unit. It sets r.OrgUnitID
// when the batch runs, from the very row the payload was built from, so the
// INSERT that follows stores the unit the audit entry names, in no extra
// round trip. With unitResolved the caller has already set r.OrgUnitID (the
// pipeline resolves it before the write check, TICK-950), and the statement
// keeps that value instead of reading it again, so the unit stored is the
// unit the check saw.
func QueuePayloadPreview(b *pgx.Batch, r *Record, fixed map[string]string, unitResolved bool, dst *json.RawMessage) error {
	data, err := json.Marshal(r.Data)
	if err != nil {
		return fmt.Errorf("records/store: encode data: %w", err)
	}
	expr, args, err := payloadExpr(fixed, []any{jsonParam(data), r.State, r.RequesterID, r.AssigneeID, r.AssignmentGroupID, r.TenantID, unitResolved, r.OrgUnitID})
	if err != nil {
		return err
	}
	b.Queue("SELECT ("+expr+")::text, org_unit_id FROM (SELECT $1::jsonb AS data, $2::text AS state, $3::uuid AS requester_id, "+
		"$4::uuid AS assignee_id, $5::uuid AS assignment_group_id, "+
		"CASE WHEN $7::boolean THEN $8::uuid ELSE (SELECT m.org_unit_id FROM org_unit_members m WHERE m.tenant_id = $6::uuid AND m.principal_id = $3::uuid AND m.is_primary) END AS org_unit_id) AS records", args...).
		QueryRow(func(row pgx.Row) error {
			var s string
			if err := row.Scan(&s, &r.OrgUnitID); err != nil {
				return fmt.Errorf("records/store: preview payload as jsonb: %w", err)
			}
			*dst = json.RawMessage(s)
			return nil
		})
	return nil
}

// payloadExpr is PayloadJSON's expression: the jsonb payload of a records
// row (columns data, state, requester_id, assignee_id,
// assignment_group_id and org_unit_id) under fixed. args are the statement's first
// arguments; the expression's own follow them, and the returned args hold
// both.
func payloadExpr(fixed map[string]string, args []any) (string, []any, error) {
	props := slices.Sorted(maps.Keys(fixed))
	args = append(args, props)
	var expr strings.Builder
	fmt.Fprintf(&expr, "(data - $%d::text[])", len(args))
	for _, prop := range props {
		col := fixed[prop]
		switch col {
		case metadata.ColumnState, metadata.ColumnRequesterID, metadata.ColumnAssigneeID, metadata.ColumnAssignmentGroupID:
		default:
			return "", nil, fmt.Errorf("records/store: unknown fixed column %q", col)
		}
		args = append(args, prop)
		n := len(args)
		// col is one of the four constants above, never input.
		if col == metadata.ColumnState {
			fmt.Fprintf(&expr, " || jsonb_build_object($%d::text, %s)", n, col)
			continue
		}
		fmt.Fprintf(&expr, " || CASE WHEN %s IS NULL THEN '{}'::jsonb ELSE jsonb_build_object($%d::text, %s) END", col, n, col)
	}
	// org_unit_id is a fixed column no property maps to (ADR-010 D8): it is
	// in the payload, so the audit entry carries it, when the record has one.
	fmt.Fprintf(&expr, " || CASE WHEN %[1]s IS NULL THEN '{}'::jsonb ELSE jsonb_build_object('%[1]s', %[1]s) END", metadata.ColumnOrgUnitID)
	return expr.String(), args, nil
}

// Inserted is what QueueInsertRecord reads back when the batch runs.
type Inserted struct {
	// Number is the number the INSERT stored.
	Number string
	// Payload is the stored row's payload, as PayloadJSON returns it.
	Payload json.RawMessage
	// CreatedAt and UpdatedAt are the stored timestamps, at PostgreSQL's
	// precision.
	CreatedAt, UpdatedAt time.Time
}

// QueueInsertRecord queues the INSERT of a new record r, with the number
// r.Number the caller took with NextNumber in a transaction of its own
// (D-3-9 as amended 2026-11-10). When the batch runs, *dst holds the stored
// number, the stored timestamps and the stored payload under fixed.
func QueueInsertRecord(b *pgx.Batch, r *Record, fixed map[string]string, dst *Inserted) error {
	data, err := json.Marshal(r.Data)
	if err != nil {
		return fmt.Errorf("records/store: encode data: %w", err)
	}
	expr, args, err := payloadExpr(fixed, []any{
		r.TenantID, r.ID, r.Version, r.EntityDefinitionID, r.SchemaVersion, r.Number, r.State,
		r.RequesterID, r.AssigneeID, r.AssignmentGroupID, r.CreatedBy, r.CreatedAt, jsonParam(data),
		r.CausationOriginID, r.CausationDepth, r.OrgUnitID,
	})
	if err != nil {
		return err
	}
	stampCol, stampVal, args := spikeStamp(r, args)
	b.Queue(`
INSERT INTO records (tenant_id, id, version, entity_definition_id, schema_version, number, state,
    requester_id, assignee_id, assignment_group_id, created_by, created_at, updated_at, data,
    causation_origin_id, causation_depth, org_unit_id`+stampCol+`)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $12, $13, $14, $15, $16`+stampVal+`)
RETURNING number, created_at, updated_at, (`+expr+`)::text`, args...).QueryRow(func(row pgx.Row) error {
		var payload string
		if err := row.Scan(&dst.Number, &dst.CreatedAt, &dst.UpdatedAt, &payload); err != nil {
			return fmt.Errorf("records/store: insert record: %w", err)
		}
		dst.Payload = json.RawMessage(payload)
		return nil
	})
	return nil
}

// ErrStoredRowDiffers means an INSERT queued with QueueInsertRecordAsExpected
// stored a row whose number, timestamps or payload are not the ones the
// caller built its response from. The statement fails, so the batch's
// COMMIT never runs.
var ErrStoredRowDiffers = errors.New("records/store: the stored record is not the one the response was built from")

// pgDivisionByZero is SQLSTATE 22012, which QueueInsertRecordAsExpected's
// assertion raises.
const pgDivisionByZero = "22012"

// QueueInsertRecordAsExpected queues the INSERT of a new record r, with the
// number r.Number already taken (as QueueInsertRecord), for a batch whose
// results the caller cannot act on before it commits: the batch that commits
// a create (TICK-692). Nothing is read back. The statement itself fails,
// with ErrStoredRowDiffers, unless the stored row has r.Number, r.CreatedAt
// as created_at and updated_at, and payload (PayloadJSON's text under fixed,
// the payload preview) byte for byte: what the caller built its response and
// audit entry from is then what was stored, or nothing commits.
func QueueInsertRecordAsExpected(b *pgx.Batch, r *Record, fixed map[string]string, payload json.RawMessage) error {
	data, err := json.Marshal(r.Data)
	if err != nil {
		return fmt.Errorf("records/store: encode data: %w", err)
	}
	expr, args, err := payloadExpr(fixed, []any{
		r.TenantID, r.ID, r.Version, r.EntityDefinitionID, r.SchemaVersion, r.Number, r.State,
		r.RequesterID, r.AssigneeID, r.AssignmentGroupID, r.CreatedBy, r.CreatedAt, jsonParam(data),
		r.CausationOriginID, r.CausationDepth, r.OrgUnitID,
	})
	if err != nil {
		return err
	}
	stampCol, stampVal, args := spikeStamp(r, args)
	args = append(args, string(payload))
	// A data-modifying CTE always runs to completion; the division fails the
	// statement, and with it the INSERT, when the stored row is not the
	// expected one.
	queueExec(b, insertAsExpectedError, `
WITH ins AS (
INSERT INTO records (tenant_id, id, version, entity_definition_id, schema_version, number, state,
    requester_id, assignee_id, assignment_group_id, created_by, created_at, updated_at, data,
    causation_origin_id, causation_depth, org_unit_id`+stampCol+`)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $12, $13, $14, $15, $16`+stampVal+`)
RETURNING number, created_at, updated_at, (`+expr+`)::text AS payload)
SELECT 1 / count(*)::int FROM ins
 WHERE number = $6::text AND created_at = $12::timestamptz AND updated_at = $12::timestamptz
   AND payload = $`+fmt.Sprint(len(args))+`::text`, args...)
	return nil
}

func insertAsExpectedError(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == pgDivisionByZero {
		return ErrStoredRowDiffers
	}
	return fmt.Errorf("records/store: insert record: %w", err)
}

// QueueInsertWriteKey queues InsertWriteKey for a record the same batch
// inserted before it: k.Number is ignored and the stored number is the
// record's. A key another write by the same principal holds fails the batch
// with ErrDuplicateKey.
func QueueInsertWriteKey(b *pgx.Batch, k *WriteKey) {
	queueExec(b, writeKeyError, `
INSERT INTO record_write_keys (tenant_id, idempotency_key, definition_id, action, record_id, number,
    version, schema_version, audit_entry_id, actor_principal_id)
VALUES ($1, $2, $3, $4, $5, (SELECT number FROM records WHERE tenant_id = $1 AND id = $5), $6, $7, $8, $9)`,
		k.TenantID, k.IdempotencyKey, k.DefinitionID, k.Action, k.RecordID,
		k.Version, k.SchemaVersion, k.AuditEntryID, k.ActorPrincipalID)
}

// writeKeyError maps a failed write-key insert as InsertWriteKey does.
func writeKeyError(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == idempotencyIndex {
		return ErrDuplicateKey
	}
	return fmt.Errorf("records/store: insert write key: %w", err)
}

// Numbered is what QueueInsertNumbered reads back when the batch runs.
type Numbered struct {
	// N is the counter value the create took.
	N int64
	// ScopeKey is the key of the counter row the upsert took N from, as
	// PostgreSQL computed it.
	ScopeKey string
	// Number is the number the INSERT stored, built by PostgreSQL from N.
	Number string
	// Payload is the stored row's payload, as PayloadJSON returns it.
	Payload json.RawMessage
	// CreatedAt and UpdatedAt are the stored timestamps, at PostgreSQL's
	// precision: the transaction's now(), the instant the number's date
	// parts were read at (ADR-005 A7).
	CreatedAt, UpdatedAt time.Time
}

// QueueInsertNumbered queues a `gapless` type's numbering and insert (ADR-005
// L1, D-3-9; the TICK-648 layout), the first statements of the create's
// write batch: the record_counters upsert of the type's counter in format's
// scope, which locks the counter row until the transaction ends, then the
// INSERT of r, whose number PostgreSQL renders from the counter value the
// upsert left, as format.SQL under prefix. r.Number and r.CreatedAt are
// ignored: the record is created at the transaction's now(), and both
// statements compute the scope key and the date parts from that same now()
// in the numbering time zone (ADR-005 A7), so the number's date and
// created_at agree. When the batch runs, *dst holds the value, the scope
// key, the number, the stored timestamps and the stored payload under
// fixed. A rollback after this gives the number back (no gap). It upserts
// the same row as QueueAllocate, the `gaps` path, so a type whose mode
// changes carries on from its counter and no number is used twice (ADR-005
// §2.1.1).
//
// Under overflow refuse a value past the width renders no number, and the
// INSERT fails on records.number's NOT NULL; dst.N then tells the caller the
// space is exhausted (numbering.Compiled.Fits). A tenant time zone changed
// between the two statements is the same failure, with a value that fits.
func QueueInsertNumbered(b *pgx.Batch, r *Record, prefix string, format numbering.Compiled, fixed map[string]string, dst *Numbered) error {
	data, err := json.Marshal(r.Data)
	if err != nil {
		return fmt.Errorf("records/store: encode data: %w", err)
	}
	scope, err := format.Scope()
	if err != nil {
		return fmt.Errorf("records/store: %w", err)
	}
	base := []any{
		r.TenantID, r.ID, r.Version, r.EntityDefinitionID, r.SchemaVersion, r.State,
		r.RequesterID, r.AssigneeID, r.AssignmentGroupID, r.CreatedBy, jsonParam(data),
		r.CausationOriginID, r.CausationDepth, prefix, scope.KeyPrefix + scope.KeySuffix,
	}
	// The counter row, read back by its key: $15 for a scope with no date
	// part, else the key's prefix completed with the date part of local, the
	// transaction's now() in the numbering time zone, exactly as the upsert
	// computed it, then the key's field part.
	key, local := "$15::text", ""
	if scope.Dated() {
		base[len(base)-1] = scope.KeyPrefix
		base = append(base, scope.TimeZone, scope.Patterns, scope.KeySuffix)
		local = `(now() AT TIME ZONE coalesce(nullif($16::text, ''), (SELECT t.time_zone FROM tenants t WHERE t.id = $1)))`
		key = `$15::text || (SELECT string_agg(to_char(` + local + `, p.f), '' ORDER BY p.i) FROM unnest($17::text[]) WITH ORDINALITY AS p(f, i)) || $18::text`
	}
	// The number, rendered from the counter value the upsert left. The
	// format's literal text is bound as parameters after base, never pasted
	// into the statement.
	render, base, err := format.SQL("$14::text", "(c.next - 1)", local, base)
	if err != nil {
		return fmt.Errorf("records/store: %w", err)
	}
	numberSQL := "(SELECT " + render + ` FROM record_counters c
    WHERE c.tenant_id = $1 AND c.entity_definition_id = $4 AND c.scope_key = ` + key + `)`
	upsert, upsertArgs := upsertSQL(r.TenantID, r.EntityDefinitionID, scope)
	b.Queue(upsert, upsertArgs...).QueryRow(func(row pgx.Row) error {
		if err := row.Scan(&dst.N, &dst.ScopeKey); err != nil {
			return fmt.Errorf("records/store: take record number: %w", err)
		}
		return nil
	})
	base = append(base, r.OrgUnitID)
	orgUnit := fmt.Sprintf("$%d::uuid", len(base))
	expr, args, err := payloadExpr(fixed, base)
	if err != nil {
		return err
	}
	b.Queue(`
INSERT INTO records (tenant_id, id, version, entity_definition_id, schema_version, number, state,
    requester_id, assignee_id, assignment_group_id, created_by, created_at, updated_at, data,
    causation_origin_id, causation_depth, org_unit_id)
VALUES ($1, $2, $3, $4, $5, `+numberSQL+`, $6, $7, $8, $9, $10, now(), now(), $11, $12, $13, `+orgUnit+`)
RETURNING number, created_at, updated_at, (`+expr+`)::text`, args...).QueryRow(func(row pgx.Row) error {
		var payload string
		if err := row.Scan(&dst.Number, &dst.CreatedAt, &dst.UpdatedAt, &payload); err != nil {
			return fmt.Errorf("records/store: insert record: %w", err)
		}
		dst.Payload = json.RawMessage(payload)
		return nil
	})
	return nil
}

// spikeStamp adds shared_customer_id to an INSERT of r, as the last argument,
// when r has a stamp (RFC-059, spike).
func spikeStamp(r *Record, args []any) (col, val string, out []any) {
	if r.SharedCustomerID == nil {
		return "", "", args
	}
	args = append(args, r.SharedCustomerID)
	return ", shared_customer_id", fmt.Sprintf(", $%d::uuid", len(args)), args
}
