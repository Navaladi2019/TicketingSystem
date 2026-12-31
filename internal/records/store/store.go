// Package store is the data access of the record write pipeline (PLAN-003
// D-3-6): the records and record_write_keys statements and the split of a
// record's payload between its fixed columns and data. The audit entry of a
// write is not written here: the pipeline writes it through audit.Append
// (ADR-004 decision 1, P5-13b), and a record's history is read from audit_log
// by internal/audit/read (P5-17). Only internal/records/pipeline
// writes through it; P3-13's static test keeps it that way.
//
// Every function takes the caller's transaction, opened by tenancy.InTenantTx,
// so row-level security scopes each statement to that transaction's tenant.
// Statements that name a row also carry an explicit tenant_id, the tenant the
// pipeline took from the transaction itself, never from client input.
package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

var (
	// ErrNotFound means the transaction's tenant has no such record or entity
	// type.
	ErrNotFound = errors.New("records/store: not found")
	// ErrStale means an update found no row at the expected version.
	ErrStale = errors.New("records/store: stale version")
	// ErrDuplicateKey means another write holds the idempotency key. The
	// statement aborted the caller's transaction.
	ErrDuplicateKey = errors.New("records/store: duplicate idempotency key")
)

// idempotencyIndex is the unique index of record_write_keys (D-5-3): one
// write per tenant, key and principal, NULLS NOT DISTINCT (TICK-626,
// AR-TICK-480-01).
const idempotencyIndex = "record_write_keys_actor_key"

// Record is one records row of a pipeline record. Data never holds a property
// mapped to a fixed column (TICK-360); Payload merges them back.
type Record struct {
	TenantID           uuid.UUID
	ID                 uuid.UUID
	EntityDefinitionID uuid.UUID
	EntityKey          string
	Version            int64
	SchemaVersion      int
	Number             string
	State              string
	RequesterID        *uuid.UUID
	AssigneeID         *uuid.UUID
	AssignmentGroupID  *uuid.UUID
	// OrgUnitID is the requester's primary unit when the record was created
	// (ADR-010 D8): stored, never recomputed. nil = no unit.
	OrgUnitID *uuid.UUID
	// AssignmentGroupRemoved is read, never written: the record's group is
	// tombstoned (ADR-004-E5 D7). The record keeps pointing at it.
	AssignmentGroupRemoved bool
	CreatedBy              *uuid.UUID
	CreatedAt              time.Time
	UpdatedAt              time.Time
	Data                   map[string]any
	CausationOriginID      *uuid.UUID
	CausationDepth         int16
}

// DefinitionID returns the id of the tenant's entity type key, or ErrNotFound.
func DefinitionID(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, key string) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM entity_definitions WHERE tenant_id = $1 AND key = $2`, tenantID, key).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("records/store: read entity type: %w", err)
	}
	return id, nil
}

const recordSelect = `
SELECT r.tenant_id, r.id, r.entity_definition_id, d.key, r.version, r.schema_version, r.number, r.state,
       r.requester_id, r.assignee_id, r.assignment_group_id, r.org_unit_id, r.created_by, r.created_at, r.updated_at,
       r.data, r.causation_origin_id, coalesce(r.causation_depth, 0), coalesce(g.deleted_at IS NOT NULL, false)
FROM records r
JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
LEFT JOIN groups g ON g.tenant_id = r.tenant_id AND g.id = r.assignment_group_id
WHERE r.tenant_id = $1 AND r.id = $2`

// Get returns the record, or ErrNotFound. A PLAN-001 bare row (no entity
// type) is not a pipeline record and reads as ErrNotFound.
func Get(ctx context.Context, tx pgx.Tx, tenantID, id uuid.UUID) (*Record, error) {
	return scan(tx.QueryRow(ctx, recordSelect, tenantID, id))
}

func scan(row pgx.Row) (*Record, error) {
	var (
		r    Record
		data []byte
	)
	err := row.Scan(&r.TenantID, &r.ID, &r.EntityDefinitionID, &r.EntityKey, &r.Version, &r.SchemaVersion, &r.Number, &r.State,
		&r.RequesterID, &r.AssigneeID, &r.AssignmentGroupID, &r.OrgUnitID, &r.CreatedBy, &r.CreatedAt, &r.UpdatedAt,
		&data, &r.CausationOriginID, &r.CausationDepth, &r.AssignmentGroupRemoved)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("records/store: read record: %w", err)
	}
	if r.Data, err = DecodeObject(data); err != nil {
		return nil, fmt.Errorf("records/store: decode data: %w", err)
	}
	return &r, nil
}

// GroupLive reports whether the transaction's tenant has group id and it is
// not tombstoned (ADR-004-E5 D6). It reads groups in the caller's transaction,
// so under its RLS, never from a cache: another tenant's group, live or
// tombstoned, and an id no tenant has all read false and are not told apart.
func GroupLive(ctx context.Context, tx pgx.Tx, tenantID, id uuid.UUID) (bool, error) {
	var live bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM groups WHERE tenant_id = $1 AND id = $2 AND deleted_at IS NULL)`,
		tenantID, id).Scan(&live)
	if err != nil {
		return false, fmt.Errorf("records/store: read group: %w", err)
	}
	return live, nil
}

const externalPrincipalSQL = `SELECT EXISTS (SELECT 1 FROM principals WHERE tenant_id = $1 AND id = $2 AND kind = 'external')`

func scanExternal(row pgx.Row) (external bool, err error) {
	if err := row.Scan(&external); err != nil {
		return false, fmt.Errorf("records/store: read assignee: %w", err)
	}
	return external, nil
}

// RefuseExternalAssignee returns an error when id is an external user of the
// transaction's tenant, who may never be a record's assignee (ADR-017 D8).
// The error is the one records_assignee_fkey gives for an id no user has, so
// no caller can tell an external user's id from an unknown one.
func RefuseExternalAssignee(ctx context.Context, tx pgx.Tx, tenantID, id uuid.UUID) error {
	external, err := scanExternal(tx.QueryRow(ctx, externalPrincipalSQL, tenantID, id))
	if err != nil {
		return err
	}
	if external {
		return externalAssignee()
	}
	return nil
}

func externalAssignee() error {
	return fmt.Errorf("records/store: write record: %w", &pgconn.PgError{
		Severity: "ERROR", Code: "23503", SchemaName: "public", TableName: "records", ConstraintName: "records_assignee_fkey",
		Message: `insert or update on table "records" violates foreign key constraint "records_assignee_fkey"`,
	})
}

// Insert writes a new record at r.Version.
func Insert(ctx context.Context, tx pgx.Tx, r *Record) error {
	data, err := json.Marshal(r.Data)
	if err != nil {
		return fmt.Errorf("records/store: encode data: %w", err)
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO records (tenant_id, id, version, entity_definition_id, schema_version, number, state,
    requester_id, assignee_id, assignment_group_id, created_by, created_at, updated_at, data,
    causation_origin_id, causation_depth, org_unit_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $12, $13, $14, $15, $16)`,
		r.TenantID, r.ID, r.Version, r.EntityDefinitionID, r.SchemaVersion, r.Number, r.State,
		r.RequesterID, r.AssigneeID, r.AssignmentGroupID, r.CreatedBy, r.CreatedAt, jsonParam(data),
		r.CausationOriginID, r.CausationDepth, r.OrgUnitID); err != nil {
		return fmt.Errorf("records/store: insert record: %w", err)
	}
	return nil
}

// Update writes r's mutable columns if the stored version is expected, bumps
// the version by one, and returns the new version. It returns ErrStale when no
// row matched. This UPDATE and UpdateCategory's are the only statements that
// bump a pipeline record's version (D-3-6). The set-once columns (entity_definition_id,
// number, created_by, created_at) are not in it; nava_app has no grant on
// them.
func Update(ctx context.Context, tx pgx.Tx, r *Record, expected int64) (int64, error) {
	return update(ctx, tx, r, expected, updateSet+updateWhere)
}

// Dormant is a record's dormant_data: the values it set aside on leaving a
// category, by category, then field (ADR-015 D5). It is not part of Record.
type Dormant map[string]map[string]any

// UpdateCategory is Update for a write that changes the record's category: it
// also replaces dormant_data. An empty d is stored as NULL.
func UpdateCategory(ctx context.Context, tx pgx.Tx, r *Record, expected int64, d Dormant) (int64, error) {
	var b []byte
	if len(d) > 0 {
		var err error
		if b, err = json.Marshal(d); err != nil {
			return 0, fmt.Errorf("records/store: encode dormant data: %w", err)
		}
	}
	return update(ctx, tx, r, expected, updateSet+", dormant_data = $13"+updateWhere, jsonParam(b))
}

// ReadDormant reads the record's dormant_data at version, without locking the row (the
// version is checked here and again by the update, so a lock adds nothing and
// turns a 412 into a deadlock on two overlapping saves). It
// returns its dormant_data, never nil. It returns ErrStale when the record is
// not at version.
func ReadDormant(ctx context.Context, tx pgx.Tx, tenantID, id uuid.UUID, version int64) (Dormant, error) {
	var raw []byte
	err := tx.QueryRow(ctx, `SELECT dormant_data FROM records WHERE tenant_id = $1 AND id = $2 AND version = $3`,
		tenantID, id, version).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrStale
	}
	if err != nil {
		return nil, fmt.Errorf("records/store: read dormant data: %w", err)
	}
	d := Dormant{}
	if raw == nil {
		return d, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&d); err != nil {
		return nil, fmt.Errorf("records/store: decode dormant data: %w", err)
	}
	return d, nil
}

const (
	updateSet = `
UPDATE records SET schema_version = $3, state = $4, requester_id = $5, assignee_id = $6,
    assignment_group_id = $7, updated_at = $8, data = $9, causation_origin_id = $10,
    causation_depth = $11, version = version + 1`
	updateWhere = `
WHERE tenant_id = $1 AND id = $2 AND version = $12
RETURNING version`
)

// update runs sql, one of the updates above, with r, expected and extra, the
// parameters from $13 on.
func update(ctx context.Context, tx pgx.Tx, r *Record, expected int64, sql string, extra ...any) (int64, error) {
	data, err := json.Marshal(r.Data)
	if err != nil {
		return 0, fmt.Errorf("records/store: encode data: %w", err)
	}
	var v int64
	err = tx.QueryRow(ctx, sql, append([]any{
		r.TenantID, r.ID, r.SchemaVersion, r.State, r.RequesterID, r.AssigneeID,
		r.AssignmentGroupID, r.UpdatedAt, jsonParam(data), r.CausationOriginID, r.CausationDepth, expected}, extra...)...).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrStale
	}
	if err != nil {
		return 0, fmt.Errorf("records/store: update record: %w", err)
	}
	return v, nil
}

// PayloadJSON returns the payload of record id at version, built by
// PostgreSQL from the stored row and returned as jsonb text: data, with every
// property of fixed (property to column, metadata.Compiled.FixedColumns) set
// from its column and an unset uuid column leaving its property out, as
// Payload does. It returns ErrStale when the record is not at version.
//
// These bytes are the input to jsondiff.Diff for the record's audit entry
// (TICK-451 review, binding on P5-13b): the jsonb value as PostgreSQL holds
// it, never the request body or a re-marshalled Go value, so a number keeps
// the literal jsonb prints and diff_sha256 does not depend on how the client
// spelled it.
func PayloadJSON(ctx context.Context, tx pgx.Tx, tenantID, id uuid.UUID, version int64, fixed map[string]string) (json.RawMessage, error) {
	expr, args, err := payloadExpr(fixed, []any{tenantID, id, version})
	if err != nil {
		return nil, err
	}
	var s string
	err = tx.QueryRow(ctx, "SELECT ("+expr+")::text FROM records WHERE tenant_id = $1 AND id = $2 AND version = $3", args...).Scan(&s)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrStale
	}
	if err != nil {
		return nil, fmt.Errorf("records/store: read payload as jsonb: %w", err)
	}
	return json.RawMessage(s), nil
}

// WriteKey is one record_write_keys row (D-5-3): the write that holds an
// idempotency key and the Result a replay returns.
type WriteKey struct {
	TenantID       uuid.UUID
	IdempotencyKey string
	DefinitionID   uuid.UUID
	// Action is "create", "update" or "no_write": a workflow step that finished
	// and changed nothing.
	Action        string
	RecordID      uuid.UUID
	Number        string
	Version       int64
	SchemaVersion int
	// AuditEntryID is a soft pointer to the write's primary audit entry;
	// uuid.Nil, stored as NULL, for a no_write row.
	AuditEntryID uuid.UUID
	// WayOut is the way out the workflow step that made the write took; empty,
	// stored as NULL, for any other write.
	WayOut string
	// ActorPrincipalID is the writer's principal; nil for a system writer
	// with no principal. Each principal has its own key space (TICK-626).
	ActorPrincipalID *uuid.UUID
}

// InsertWriteKey claims k.IdempotencyKey for k.ActorPrincipalID's write, in
// the write's transaction. A key another write by the same principal holds is ErrDuplicateKey, also when that
// write has not committed yet (the insert waits for it); tx is aborted then.
func InsertWriteKey(ctx context.Context, tx pgx.Tx, k *WriteKey) error {
	_, err := tx.Exec(ctx, `
INSERT INTO record_write_keys (tenant_id, idempotency_key, definition_id, action, record_id, number,
    version, schema_version, audit_entry_id, actor_principal_id, way_out)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		k.TenantID, k.IdempotencyKey, k.DefinitionID, k.Action, k.RecordID, k.Number,
		k.Version, k.SchemaVersion, orNull(k.AuditEntryID), k.ActorPrincipalID, orNull(k.WayOut))
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == idempotencyIndex {
		return ErrDuplicateKey
	}
	if err != nil {
		return fmt.Errorf("records/store: insert write key: %w", err)
	}
	return nil
}

// WriteKeyByKey returns the write by actor that holds the idempotency key, or
// ErrNotFound. actor is nil for a system writer with no principal. A key
// another principal of the tenant holds is ErrNotFound: one caller never
// replays another's write, and since the unique index is per principal too,
// the caller's own write under that key succeeds and learns nothing
// (TICK-480, TICK-626). It reads record_write_keys only, never the audit log.
func WriteKeyByKey(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, actor *uuid.UUID, key string) (*WriteKey, error) {
	k, err := scanWriteKey(tx.QueryRow(ctx, writeKeySelect, tenantID, key, actor), tenantID, actor, key)
	if err == nil && k == nil {
		return nil, ErrNotFound
	}
	return k, err
}

// scanWriteKey reads a writeKeySelect row, or nil when there is none.
func scanWriteKey(row pgx.Row, tenantID uuid.UUID, actor *uuid.UUID, key string) (*WriteKey, error) {
	k := WriteKey{TenantID: tenantID, IdempotencyKey: key, ActorPrincipalID: actor}
	var (
		entry  *uuid.UUID
		wayOut *string
	)
	err := row.Scan(&k.DefinitionID, &k.Action, &k.RecordID, &k.Number, &k.Version, &k.SchemaVersion, &entry, &wayOut)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // no row, as documented
	}
	if err != nil {
		return nil, fmt.Errorf("records/store: read write key: %w", err)
	}
	if entry != nil {
		k.AuditEntryID = *entry
	}
	if wayOut != nil {
		k.WayOut = *wayOut
	}
	return &k, nil
}

// orNull is v, or NULL for the zero value.
func orNull[T comparable](v T) *T {
	var zero T
	if v == zero {
		return nil
	}
	return &v
}

const writeKeySelect = `
SELECT definition_id, action, record_id, number, version, schema_version, audit_entry_id, way_out
FROM record_write_keys
WHERE tenant_id = $1 AND idempotency_key = $2 AND actor_principal_id IS NOT DISTINCT FROM $3`

// jsonParam is a jsonb statement argument. Over QueryExecModeExec (nava-core's
// PgBouncer pool) the parameter has no declared type, and pgx sends []byte as
// bytea text, which jsonb refuses; a string is sent as text. nil stays NULL.
func jsonParam(b []byte) any {
	if b == nil {
		return nil
	}
	return string(b)
}

// DecodeObject decodes a JSON object with numbers as json.Number, the form
// metadata.Compiled.Validate takes. An empty input is an empty object.
func DecodeObject(b []byte) (map[string]any, error) {
	out := map[string]any{}
	if len(b) == 0 {
		return out, nil
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

// Payload returns the record's payload: a copy of Data with every property
// mapped to a fixed column set from its column (fixed maps property to
// column, metadata.Compiled.FixedColumns). An unset uuid column leaves its
// property out. The column wins over any stale copy in Data.
func (r *Record) Payload(fixed map[string]string) map[string]any {
	out := maps.Clone(r.Data)
	if out == nil {
		out = map[string]any{}
	}
	for prop, col := range fixed {
		delete(out, prop)
		var id *uuid.UUID
		switch col {
		case metadata.ColumnState:
			out[prop] = r.State
			continue
		case metadata.ColumnRequesterID:
			id = r.RequesterID
		case metadata.ColumnAssigneeID:
			id = r.AssigneeID
		case metadata.ColumnAssignmentGroupID:
			id = r.AssignmentGroupID
		}
		if id != nil {
			out[prop] = id.String()
		}
	}
	return out
}

// Split moves every property mapped to a fixed column out of payload and into
// r's columns, and sets r.Data to the rest; payload is not changed. The state
// property must hold a string and each uuid property, if present, a UUID
// string: the caller has validated payload against the schema, whose
// compiled mapping requires both (metadata.Compile).
func (r *Record) Split(payload map[string]any, fixed map[string]string) error {
	data := maps.Clone(payload)
	if data == nil {
		data = map[string]any{}
	}
	r.RequesterID, r.AssigneeID, r.AssignmentGroupID = nil, nil, nil
	for prop, col := range fixed {
		v, present := data[prop]
		delete(data, prop)
		if col == metadata.ColumnState {
			s, ok := v.(string)
			if !ok {
				return fmt.Errorf("records/store: state property %q is not a string", prop)
			}
			r.State = s
			continue
		}
		if !present || v == nil {
			continue
		}
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("records/store: property %q is not a uuid string", prop)
		}
		id, err := uuid.Parse(s)
		if err != nil {
			return fmt.Errorf("records/store: property %q is not a uuid: %w", prop, err)
		}
		switch col {
		case metadata.ColumnRequesterID:
			r.RequesterID = &id
		case metadata.ColumnAssigneeID:
			r.AssigneeID = &id
		case metadata.ColumnAssignmentGroupID:
			r.AssignmentGroupID = &id
		default:
			return fmt.Errorf("records/store: unknown fixed column %q", col)
		}
	}
	r.Data = data
	return nil
}
