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

// Record is a stored record as Get returns it. Only the pipeline imports the
// store (D-3-6), so the API reads records through these accessors.
type Record = store.Record

// Get reads a record of the transaction's tenant, or ErrNotFound. It reads
// only; every write goes through Write. A record Write created in tx is
// returned as stored, without a round trip (TICK-648).
func Get(ctx context.Context, tx pgx.Tx, tenantID, id uuid.UUID) (*Record, error) {
	if v, ok := tenancy.Recall(tx, storedKey{id}); ok {
		rec := *v.(*Record) //nolint:forcetypeassert // only writeCreate stores under storedKey
		if rec.TenantID != tenantID {
			return nil, ErrNotFound
		}
		rec.Data = deepCopy(rec.Data)
		return &rec, nil
	}
	rec, err := store.Get(ctx, tx, tenantID, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("pipeline: %w", err)
	}
	return rec, nil
}

// QueueGet queues Get on b, a batch the caller sends in its InTenantTx
// transaction: when it runs, *dst is the record, or nil when the tenant has
// no such record.
func QueueGet(b *pgx.Batch, tenantID, id uuid.UUID, dst **Record) {
	store.QueueGet(b, tenantID, id, dst)
}

// RowWith is what the ACL sees of rec given shares, p's pair-matched shares
// of it (authz.QueueSharesFor).
func RowWith(rec *Record, shares []uuid.UUID) authz.Row {
	return *rowOf(rec, shares)
}

// RowOf is what the ACL sees of rec for p: its fixed columns and p's
// pair-matched shares (authz.SharesFor), read in tx.
func RowOf(ctx context.Context, tx pgx.Tx, p identity.Principal, rec *Record) (authz.Row, error) {
	shares, err := authz.SharesFor(ctx, tx, p, rec.ID)
	if err != nil {
		return authz.Row{}, fmt.Errorf("pipeline: %w", err)
	}
	return *rowOf(rec, shares), nil
}

// DecodeObject decodes a JSON object with numbers kept exact (json.Number),
// the form Write takes in Command.Data.
func DecodeObject(b []byte) (map[string]any, error) { return store.DecodeObject(b) }

// ListQuery is the store's list query, for the read-only list route.
type ListQuery = store.ListQuery

// CountDriver is the store's count driver of a region term.
type CountDriver = store.CountDriver

// DrivenCount is the store's driven count of an all-rows caller (ADR-006-A4).
type DrivenCount = store.DrivenCount

// DrivenShape is the store's kind of driven comparison.
type DrivenShape = store.DrivenShape

// The shapes, as the store names them.
const (
	DrivenEq    = store.DrivenEq
	DrivenIn    = store.DrivenIn
	DrivenRange = store.DrivenRange
)

// ListPage is one page of a list and its total (capped at store.TotalCap).
type ListPage = store.ListPage

// TotalState is how trustworthy a ListPage total is.
type TotalState = store.TotalState

// The states of a list total, the store's.
const (
	TotalExact   = store.TotalExact
	TotalCapped  = store.TotalCapped
	TotalUnknown = store.TotalUnknown
)

// CountPath is the way a list's side count went (ADR-006-A6 A6-7).
type CountPath = store.CountPath

// The side count's paths, the store's.
const (
	CountPathLeg       = store.CountPathLeg
	CountPathFallback  = store.CountPathFallback
	CountPathCancelled = store.CountPathCancelled
)

// List reads one page of the transaction's tenant's records. It reads only.
func List(ctx context.Context, tx pgx.Tx, q ListQuery) (*ListPage, error) {
	page, err := store.List(ctx, tx, q)
	if err != nil {
		return nil, fmt.Errorf("pipeline: %w", err)
	}
	return page, nil
}

// DefinitionID is the id of the tenant's entity type key, or ErrNotFound.
func DefinitionID(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, key string) (uuid.UUID, error) {
	id, err := store.DefinitionID(ctx, tx, tenantID, key)
	if errors.Is(err, store.ErrNotFound) {
		return uuid.Nil, ErrNotFound
	}
	return id, err
}

// TieBreaksOnUpdatedAt reports whether a list sorted by col orders by
// (col, updated_at, id), so its cursor carries the last row's updated_at.
func TieBreaksOnUpdatedAt(col string) bool { return store.TieBreaksOnUpdatedAt(col) }

// PageStatement is the page statement List runs for q, for plan tests and benches.
func PageStatement(q ListQuery) (string, []any, error) { return store.PageStatement(q) }

// CountStatement is the capped count statement List runs for q.
func CountStatement(q ListQuery) string { return store.CountStatement(q) }

// IndexField is a field-index registry row of an entity type.
type IndexField = store.IndexField

// IndexFields reads the field-index registry rows of an entity type, by field
// key, for the list's filter check (ADR-006 D6). It reads only.
func IndexFields(ctx context.Context, tx pgx.Tx, tenantID, definitionID uuid.UUID) (map[string]IndexField, error) {
	m, err := store.IndexFields(ctx, tx, tenantID, definitionID)
	if err != nil {
		return nil, fmt.Errorf("pipeline: %w", err)
	}
	return m, nil
}

// OrderPxListAt is store.OrderPxListAt (ADR-006-A3 P-1).
const OrderPxListAt = store.OrderPxListAt
