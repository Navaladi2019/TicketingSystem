// Package promote is the operator's promotion and demotion of a filterable
// field (ADR-006-A3 A3-3, A3-5 step 1; PLAN-007-A3 D-7A3-6; TICK-1218).
//
// One call runs in the caller's transaction, opened by tenancy.InTenantTx for
// the tenant the operator's path names, on the nava_app pool. Row-level
// security limits every read and write to that tenant, so another tenant's
// type or field is not found (404), never told apart from a missing one.
//
// A promotion assigns the lowest free slot of the field's value type on its
// entity type, sets state promoting (dual-write on, A3-4), writes the
// field_index.promote outbox row that starts the T4 workflow, and one config
// audit entry under the tenant_limits subject with the operator as actor and
// the reason in the diff: the D25 governance of a tenant_limits change. A
// demotion sets state demoting on a field that reads from its slot, with a
// field_index.demote row and its audit entry. The slot stays set until the
// demote workflow has cleared px_<s> (A3-5 step 6); only the worker clears it
// (the record_index_fields_slot_guard trigger).
//
// The Idempotency-Key is claimed in the same transaction, in
// idempotency_keys under a principal derived from the operator, so a replay
// answers the stored 202 and writes nothing, and the same key with another
// request is ErrKeyReuse. A refused request rolls back with its claim, so it
// stores nothing.
package promote

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/jsondiff"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/requestid"
)

// Op is what the operator asks for.
type Op string

// The two operations.
const (
	OpPromote Op = "promote"
	OpDemote  Op = "demote"
)

const (
	// MaxReasonBytes bounds the operator's reason, as tenantlimits does.
	MaxReasonBytes = 500
	// maxOperatorBytes bounds the operator subject in actor_system.
	maxOperatorBytes = 255
	// actorPrefix names the operator in the audit entry's actor_system.
	actorPrefix = "operator:"
	// AcceptedStatus is the HTTP status the stored response carries.
	AcceptedStatus = 202
)

// Namespace is the UUIDv5 namespace of the operator principal ids this
// package stores Idempotency-Keys under, and of transition ids. A tenant
// principal is a UUIDv7 minted by the platform, so the two never meet.
var Namespace = uuid.MustParse("3a1d5c0e-8f6b-5b7e-9d2a-6c4f1e0b7a21") //nolint:gochecknoglobals // fixed namespace

var (
	// ErrNotFound is: no such tenant, entity type or registry row in the
	// transaction's tenant.
	ErrNotFound = errors.New("promote: not found")
	// ErrNotFilterable is: the current version does not flag the field.
	ErrNotFilterable = errors.New("promote: field not filterable")
	// ErrBusy is: the field is not in the state the operation starts from.
	ErrBusy = errors.New("promote: field index busy")
	// ErrNotPromotable is: the field is bool or an array (A3-2).
	ErrNotPromotable = errors.New("promote: field not promotable")
	// ErrNoReason is: the reason is empty, too long or not UTF-8.
	ErrNoReason = errors.New("promote: reason required")
	// ErrNoOperator is: no operator subject; the actor never comes from the body.
	ErrNoOperator = errors.New("promote: write needs an operator")
	// ErrKeyReuse is: the Idempotency-Key was used for another request.
	ErrKeyReuse = errors.New("promote: idempotency key reused")
)

// QuotaScope says which A3-3 limit a QuotaError hit.
type QuotaScope string

// The two A3-3 limits.
const (
	// QuotaType: the type has no free slot of the field's value type.
	QuotaType QuotaScope = "type"
	// QuotaTenant: the tenant already has PromotedTenantLimit promoted fields.
	QuotaTenant QuotaScope = "tenant"
)

// QuotaError is index_quota_exceeded (A3-3). Nothing is written.
type QuotaError struct {
	Scope QuotaScope
	Limit int
}

func (e *QuotaError) Error() string {
	return fmt.Sprintf("promote: index_quota_exceeded: at most %d promoted per %s", e.Limit, e.Scope)
}

// Definitions reads the current compiled definition of an entity type in the
// caller's transaction (entitytypes.Store).
type Definitions interface {
	Current(ctx context.Context, tx pgx.Tx, entityKey string) (*metadata.Compiled, int, error)
}

// Request is one operator request. Tenant is the path's tenant and must be
// the transaction's; TypeKey and FieldKey are the path's entity type and
// field keys.
type Request struct {
	Op       Op
	Tenant   uuid.UUID
	TypeKey  string
	FieldKey string
	Reason   string
	Operator string
	// Key and Hash are the Idempotency-Key and the request fingerprint
	// (idempotency.RequestHash, computed by the operator authentication).
	Key  string
	Hash []byte
}

// Field is the registry row after the change: the 202 body.
type Field struct {
	FieldKey  string               `json:"field"`
	ValueType fieldindex.ValueType `json:"value_type"`
	State     fieldindex.State     `json:"state"`
	Storage   fieldindex.Storage   `json:"storage"`
	Slot      *int16               `json:"slot"`
}

// Result is the outcome of Run.
type Result struct {
	Field Field
	// Replayed: the key was already completed; nothing was written.
	Replayed bool
}

type row struct {
	id       uuid.UUID
	defID    uuid.UUID
	vt       fieldindex.ValueType
	state    fieldindex.State
	storage  fieldindex.Storage
	slot     *int16
	reqVer   int
	fieldKey string
}

// Run carries out req in tx: it claims the key, checks the field, and writes
// the registry change, the outbox row and the audit entry, or nothing.
func Run(ctx context.Context, tx pgx.Tx, defs Definitions, req Request) (Result, error) {
	reason := strings.TrimSpace(req.Reason)
	if reason == "" || len(reason) > MaxReasonBytes || !utf8.ValidString(reason) {
		return Result{}, ErrNoReason
	}
	if req.Operator == "" || len(req.Operator) > maxOperatorBytes || !utf8.ValidString(req.Operator) {
		return Result{}, ErrNoOperator
	}
	if req.Op != OpPromote && req.Op != OpDemote {
		return Result{}, fmt.Errorf("promote: unknown operation %q", req.Op)
	}
	if req.Tenant == uuid.Nil || req.Key == "" || len(req.Hash) == 0 {
		return Result{}, errors.New("promote: request has no tenant, key or hash")
	}
	var one int
	err := tx.QueryRow(ctx, `SELECT 1 FROM tenants WHERE id = $1`, req.Tenant).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return Result{}, ErrNotFound
	}
	if err != nil {
		return Result{}, fmt.Errorf("promote: read tenant: %w", err)
	}
	principal := OperatorPrincipal(req.Operator)
	if res, done, err := claim(ctx, tx, req, principal); err != nil || done {
		return res, err
	}
	// One promotion or demotion of the tenant at a time: the slot pick and
	// both quota counts see every earlier commit.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('field_index.promote:' || $1::text, 0))`, req.Tenant); err != nil {
		return Result{}, fmt.Errorf("promote: lock: %w", err)
	}
	r, err := readField(ctx, tx, req)
	if err != nil {
		return Result{}, err
	}
	if err := checkFlagged(ctx, tx, defs, req, r); err != nil {
		return Result{}, err
	}
	before := fieldDoc(r)
	var kind string
	switch req.Op {
	case OpPromote:
		kind = outbox.FieldIndexPromoteKind
		err = promote(ctx, tx, req.Tenant, &r)
	case OpDemote:
		kind = outbox.FieldIndexDemoteKind
		err = demote(ctx, tx, req.Tenant, &r)
	}
	if err != nil {
		return Result{}, err
	}
	transition := uuid.NewSHA1(Namespace, []byte("transition:"+req.Tenant.String()+"\x00"+principal.String()+"\x00"+req.Key))
	if _, err := outbox.EnqueueFieldIndexTransition(ctx, tx, kind, r.id, transition, r.reqVer); err != nil {
		return Result{}, fmt.Errorf("promote: enqueue: %w", err)
	}
	if err := auditChange(ctx, tx, req, r, before, reason); err != nil {
		return Result{}, err
	}
	out := fieldDoc(r)
	if err := complete(ctx, tx, req, principal, out); err != nil {
		return Result{}, err
	}
	return Result{Field: out}, nil
}

// OperatorPrincipal is the principal id an operator's Idempotency-Keys are
// stored under: UUIDv5 of the operator's IdP subject.
func OperatorPrincipal(operator string) uuid.UUID {
	return uuid.NewSHA1(Namespace, []byte("operator:"+operator))
}

const (
	claimSQL = `
INSERT INTO idempotency_keys (tenant_id, principal_id, key, request_hash, expires_at)
VALUES ($1, $2, $3, $4, now() + $5::double precision * interval '1 second')
ON CONFLICT (tenant_id, principal_id, key) DO NOTHING`
	readClaimSQL = `
SELECT request_hash, state, response_body FROM idempotency_keys
WHERE tenant_id = $1 AND principal_id = $2 AND key = $3`
	completeSQL = `
UPDATE idempotency_keys SET state = 'completed', response_status = $4, response_body = $5
WHERE tenant_id = $1 AND principal_id = $2 AND key = $3 AND state = 'in_flight'`
)

// claim inserts the key's in_flight row. A concurrent request with the same
// key waits on the INSERT until the first commits (then it finds the
// completed row) or rolls back (then it inserts). done reports that the
// request was answered from the stored row.
func claim(ctx context.Context, tx pgx.Tx, req Request, principal uuid.UUID) (Result, bool, error) {
	tag, err := tx.Exec(ctx, claimSQL, req.Tenant, principal, req.Key, req.Hash, idempotency.TTL.Seconds())
	if err != nil {
		return Result{}, false, fmt.Errorf("promote: claim key: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return Result{}, false, nil
	}
	var (
		hash  []byte
		state string
		body  []byte
	)
	if err := tx.QueryRow(ctx, readClaimSQL, req.Tenant, principal, req.Key).Scan(&hash, &state, &body); err != nil {
		return Result{}, false, fmt.Errorf("promote: read key: %w", err)
	}
	// A row this route did not complete in its own transaction (in_flight
	// is never committed here) is another route's or a different request.
	if string(hash) != string(req.Hash) || state != "completed" {
		return Result{}, false, ErrKeyReuse
	}
	var f Field
	if err := json.Unmarshal(body, &f); err != nil {
		return Result{}, false, fmt.Errorf("promote: stored response: %w", err)
	}
	return Result{Field: f, Replayed: true}, true, nil
}

func complete(ctx context.Context, tx pgx.Tx, req Request, principal uuid.UUID, f Field) error {
	body, err := json.Marshal(f)
	if err != nil {
		return fmt.Errorf("promote: encode response: %w", err)
	}
	tag, err := tx.Exec(ctx, completeSQL, req.Tenant, principal, req.Key, AcceptedStatus, body)
	if err != nil {
		return fmt.Errorf("promote: complete key: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return errors.New("promote: complete key: claim row missing")
	}
	return nil
}

// readFieldSQL locks the field's registry row. The tenant is named as well as
// RLS scoping it.
const readFieldSQL = `
SELECT f.id, f.entity_definition_id, f.value_type, f.state, f.storage, f.slot, f.requested_version, f.field_key
FROM record_index_fields f
JOIN entity_definitions d ON d.tenant_id = f.tenant_id AND d.id = f.entity_definition_id
WHERE f.tenant_id = $1 AND d.key = $2 AND f.field_key = $3
FOR UPDATE OF f`

// readField returns the locked registry row, or a zero row (id uuid.Nil)
// when there is none.
func readField(ctx context.Context, tx pgx.Tx, req Request) (row, error) {
	var r row
	err := tx.QueryRow(ctx, readFieldSQL, req.Tenant, req.TypeKey, req.FieldKey).
		Scan(&r.id, &r.defID, &r.vt, &r.state, &r.storage, &r.slot, &r.reqVer, &r.fieldKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return row{}, nil
	}
	if err != nil {
		return row{}, fmt.Errorf("promote: read registry: %w", err)
	}
	return r, nil
}

// checkFlagged reads the type's current definition. An unknown type, or a
// field it does not have, is ErrNotFound. A field it has but does not flag,
// or a flagged one with no registry row or a row being removed, is
// ErrNotFilterable. A promotion of a bool or array field is
// ErrNotPromotable.
func checkFlagged(ctx context.Context, tx pgx.Tx, defs Definitions, req Request, r row) error {
	def, _, err := defs.Current(ctx, tx, req.TypeKey)
	if errors.Is(err, entitytypes.ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("promote: read definition: %w", err)
	}
	if _, ok := def.PropertyTypes()[req.FieldKey]; !ok {
		return ErrNotFound
	}
	flagged := def.Filterable()
	idx := slices.IndexFunc(flagged, func(f metadata.FilterableField) bool { return f.Key == req.FieldKey })
	if idx < 0 || r.id == uuid.Nil || r.state == fieldindex.StateRemoving {
		return ErrNotFilterable
	}
	if req.Op == OpPromote && (flagged[idx].Array || len(r.vt.Slots()) == 0) {
		return ErrNotPromotable
	}
	return nil
}

// promote assigns the lowest free slot of r's value type on r's type and
// sets state promoting (A3-5 step 1). The field must be ready, on its side
// table, with no slot; the tenant must have fewer than
// fieldindex.PromotedTenantLimit promoted fields and the type a free slot of
// the field's value type.
func promote(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, r *row) error {
	if r.state != fieldindex.StateReady || r.storage != fieldindex.StorageSide || r.slot != nil {
		return ErrBusy
	}
	var promoted int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM record_index_fields WHERE tenant_id = $1 AND slot IS NOT NULL`, tenant).Scan(&promoted); err != nil {
		return fmt.Errorf("promote: count promoted fields: %w", err)
	}
	if promoted >= fieldindex.PromotedTenantLimit {
		return &QuotaError{Scope: QuotaTenant, Limit: fieldindex.PromotedTenantLimit}
	}
	slots := r.vt.Slots()
	var slot int16
	err := tx.QueryRow(ctx, `
SELECT s FROM unnest($3::smallint[]) AS s
WHERE NOT EXISTS (SELECT 1 FROM record_index_fields
                  WHERE tenant_id = $1 AND entity_definition_id = $2 AND slot = s)
ORDER BY s LIMIT 1`, tenant, r.defID, slots).Scan(&slot)
	if errors.Is(err, pgx.ErrNoRows) {
		return &QuotaError{Scope: QuotaType, Limit: len(slots)}
	}
	if err != nil {
		return fmt.Errorf("promote: pick slot: %w", err)
	}
	// readField holds the row FOR UPDATE and the state was checked above, so
	// the row cannot have changed: no state predicate, no zero-row case.
	if _, err := tx.Exec(ctx, `
UPDATE record_index_fields SET slot = $3, state = 'promoting', updated_at = now()
WHERE tenant_id = $1 AND id = $2`, tenant, r.id, slot); err != nil {
		return fmt.Errorf("promote: assign slot: %w", err)
	}
	r.slot, r.state = &slot, fieldindex.StatePromoting
	return nil
}

// demote sets state demoting on a ready field that reads from its slot
// (A3-5 demote step 1). The slot stays until the workflow clears it.
func demote(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, r *row) error {
	if r.state != fieldindex.StateReady || r.storage != fieldindex.StorageSlot {
		return ErrBusy
	}
	// The row is locked FOR UPDATE by readField: it cannot have changed since
	// the check above.
	if _, err := tx.Exec(ctx, `
UPDATE record_index_fields SET state = 'demoting', updated_at = now()
WHERE tenant_id = $1 AND id = $2`, tenant, r.id); err != nil {
		return fmt.Errorf("promote: demote: %w", err)
	}
	r.state = fieldindex.StateDemoting
	return nil
}

func fieldDoc(r row) Field {
	return Field{FieldKey: r.fieldKey, ValueType: r.vt, State: r.state, Storage: r.storage, Slot: r.slot}
}

// auditDoc is one side of the audit diff: the registry row, and on the
// after side the operation and the reason.
type auditDoc struct {
	FieldID    uuid.UUID `json:"field_id"`
	EntityType string    `json:"entity_type"`
	Field
	Operation Op     `json:"operation,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// auditChange writes the config update entry of the change under the
// tenant_limits subject (D25 governance, like a limit raise): the diff is
// the registry row before to the row after plus the operation and the
// reason; content_sha256 (R3) hashes the after document. The actor is the
// operator, actor_system operator:<subject>, source system.
func auditChange(ctx context.Context, tx pgx.Tx, req Request, r row, before Field, reason string) error {
	b, err := json.Marshal(auditDoc{FieldID: r.id, EntityType: req.TypeKey, Field: before})
	if err != nil {
		return fmt.Errorf("promote: encode: %w", err)
	}
	a, err := json.Marshal(auditDoc{FieldID: r.id, EntityType: req.TypeKey, Field: fieldDoc(r), Operation: req.Op, Reason: reason})
	if err != nil {
		return fmt.Errorf("promote: encode: %w", err)
	}
	diff, err := jsondiff.Diff(b, a)
	if err != nil {
		return fmt.Errorf("promote: diff: %w", err)
	}
	sum := sha256.Sum256(a)
	who := actorPrefix + req.Operator
	def := r.defID
	e := audit.Entry{
		Domain:             audit.DomainConfig,
		Action:             audit.ActionUpdate,
		SubjectType:        audit.SubjectTenantLimits,
		SubjectID:          req.Tenant,
		EntityDefinitionID: &def,
		Actor:              audit.Actor{System: &who},
		Source:             audit.SourceSystem,
		ContentSHA256:      &sum,
		Diff:               diff,
	}
	if id := requestid.FromContext(ctx); id != "" {
		e.RequestID = &id
	}
	if _, err := audit.Append(ctx, tx, e); err != nil {
		return fmt.Errorf("promote: audit: %w", err)
	}
	return nil
}

// getFieldSQL reads the registry row without locking it.
const getFieldSQL = `
SELECT f.field_key, f.value_type, f.state, f.storage, f.slot
FROM record_index_fields f
JOIN entity_definitions d ON d.tenant_id = f.tenant_id AND d.id = f.entity_definition_id
WHERE f.tenant_id = $1 AND d.key = $2 AND f.field_key = $3`

// Get reads the registry row of a field in tx's tenant (the same shape as the
// 202 body), so an operator can see a promotion reach ready. An unknown
// tenant, type or field, or a row deleted by an unflag, is ErrNotFound. It
// never reads a px_* value.
func Get(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, typeKey, fieldKey string) (Field, error) {
	var one int
	err := tx.QueryRow(ctx, `SELECT 1 FROM tenants WHERE id = $1`, tenant).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return Field{}, ErrNotFound
	}
	if err != nil {
		return Field{}, fmt.Errorf("promote: read tenant: %w", err)
	}
	var f Field
	err = tx.QueryRow(ctx, getFieldSQL, tenant, typeKey, fieldKey).Scan(&f.FieldKey, &f.ValueType, &f.State, &f.Storage, &f.Slot)
	if errors.Is(err, pgx.ErrNoRows) {
		return Field{}, ErrNotFound
	}
	if err != nil {
		return Field{}, fmt.Errorf("promote: read registry: %w", err)
	}
	return f, nil
}
