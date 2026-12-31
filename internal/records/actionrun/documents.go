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
	"github.com/Navaladi2019/TicketingSystem/internal/entityactions/actionstore"
)

// maxDocumentBytes is how much memory the parsed documents of one process may
// take, all tenants together (ADR-019-A3).
const maxDocumentBytes = 64 << 20

// memoryFactor is what a parsed document is taken to need in memory for each
// byte stored. The worst shape that entityactions.MaxParamsPointers allows took
// 87 times (TestMemoryFactorCoversTheWorstShape); ordinary ones take 5 to 40.
// So the cache holds 524,288 stored bytes, two documents of the largest size.
const memoryFactor = 128

// documentKey names one published version, which never changes. The tenant is
// part of it, so two tenants never share an entry.
type documentKey struct {
	tenant, definition uuid.UUID
	version            int
}

type cachedDocument struct {
	key  documentKey
	doc  *entityactions.Document
	size int // charged
}

// versions reads the published versions; actionstore.Store is one.
type versions interface {
	NewestNumber(ctx context.Context, tx pgx.Tx, entityKey string) (int32, error)
	Get(ctx context.Context, tx pgx.Tx, entityKey string, n int32) (*actionstore.Version, error)
}

// documents reads action documents and keeps the parsed ones, the least
// recently used going first. It never keeps which version is the newest.
type documents struct {
	versions versions
	max      int

	mu    sync.Mutex
	size  int
	order *list.List // of *cachedDocument, the most recently used first
	byKey map[documentKey]*list.Element
}

func newDocuments(v versions, limit int) *documents {
	return &documents{versions: v, max: limit, order: list.New(), byKey: map[documentKey]*list.Element{}}
}

// newest returns the newest document of the tenant's record type and its
// version, or nil when it has none. definition is the id of the type with
// this key. The version is read in tx every time.
func (d *documents) newest(ctx context.Context, tx pgx.Tx, tenant, definition uuid.UUID, entityKey string) (*entityactions.Document, int, error) {
	n, err := d.versions.NewestNumber(ctx, tx, entityKey)
	if errors.Is(err, actionstore.ErrNotFound) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, fmt.Errorf("actionrun: %w", err)
	}
	key := documentKey{tenant, definition, int(n)}
	if doc := d.get(key); doc != nil {
		return doc, key.version, nil
	}
	stored, err := d.versions.Get(ctx, tx, entityKey, n)
	if err != nil {
		return nil, 0, fmt.Errorf("actionrun: %w", err)
	}
	// Parse and never Check: a check added later must not stop an action that
	// is already published.
	doc, problems := entityactions.Parse(stored.Document)
	if len(problems) > 0 {
		return nil, 0, fmt.Errorf("actionrun: version %d of the actions of type %s doesn't parse: %s at %s", n, definition, problems[0].Rule, problems[0].Pointer)
	}
	d.put(key, doc, memoryFactor*len(stored.Document))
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
