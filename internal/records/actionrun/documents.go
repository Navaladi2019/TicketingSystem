package actionrun

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/entityactions"
)

// maxDocumentBytes is how many bytes of documents one process keeps, counted
// as stored.
const maxDocumentBytes = 64 << 20

// documentKey names one published version, which never changes. The tenant is
// part of it, so two tenants never share an entry.
type documentKey struct {
	tenant, definition uuid.UUID
	version            int
}

type cachedDocument struct {
	key  documentKey
	doc  *entityactions.Document
	size int
}

// documents reads action documents and keeps the parsed ones, the least
// recently used going first. It never keeps which version is the newest.
type documents struct {
	max int

	mu    sync.Mutex
	size  int
	order *list.List // of *cachedDocument, the most recently used first
	byKey map[documentKey]*list.Element
}

func newDocuments(limit int) *documents {
	return &documents{max: limit, order: list.New(), byKey: map[documentKey]*list.Element{}}
}

const (
	newestVersionSQL = `SELECT version FROM entity_action_versions
WHERE tenant_id = $1 AND entity_definition_id = $2 ORDER BY version DESC LIMIT 1`
	documentSQL = `SELECT doc::text FROM entity_action_versions
WHERE tenant_id = $1 AND entity_definition_id = $2 AND version = $3`
)

// newest returns the record type's newest document and its version, or nil
// when it has none. The version is read in tx every time.
func (d *documents) newest(ctx context.Context, tx pgx.Tx, tenant, definition uuid.UUID) (*entityactions.Document, int, error) {
	key := documentKey{tenant: tenant, definition: definition}
	switch err := tx.QueryRow(ctx, newestVersionSQL, tenant, definition).Scan(&key.version); {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, 0, nil
	case err != nil:
		return nil, 0, fmt.Errorf("actionrun: read the actions' version: %w", err)
	}
	if doc := d.get(key); doc != nil {
		return doc, key.version, nil
	}
	var stored string
	if err := tx.QueryRow(ctx, documentSQL, tenant, definition, key.version).Scan(&stored); err != nil {
		return nil, 0, fmt.Errorf("actionrun: read the actions: %w", err)
	}
	// Parse and never Check: a check added later must not stop an action that
	// is already published.
	doc, problems := entityactions.Parse([]byte(stored))
	if len(problems) > 0 {
		return nil, 0, fmt.Errorf("actionrun: version %d of the actions of type %s doesn't parse: %s at %s", key.version, definition, problems[0].Rule, problems[0].Pointer)
	}
	d.put(key, doc, len(stored))
	return doc, key.version, nil
}

func (d *documents) get(key documentKey) *entityactions.Document {
	d.mu.Lock()
	defer d.mu.Unlock()
	e, ok := d.byKey[key]
	if !ok {
		return nil
	}
	d.order.MoveToFront(e)
	return cached(e).doc
}

func (d *documents) put(key documentKey, doc *entityactions.Document, size int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, ok := d.byKey[key]; ok || size > d.max {
		return // another request was faster
	}
	d.byKey[key] = d.order.PushFront(&cachedDocument{key, doc, size})
	for d.size += size; d.size > d.max; {
		last := d.order.Back()
		d.order.Remove(last)
		delete(d.byKey, cached(last).key)
		d.size -= cached(last).size
	}
}

func cached(e *list.Element) *cachedDocument {
	return e.Value.(*cachedDocument) //nolint:forcetypeassert // only put adds to the list
}
