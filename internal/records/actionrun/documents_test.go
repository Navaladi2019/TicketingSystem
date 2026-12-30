package actionrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/entityactions"
	"github.com/Navaladi2019/TicketingSystem/internal/entityactions/actionstore"
)

// The cache holds at most its limit of bytes and drops the document that was
// used the longest ago. A document larger than the limit is not kept.
func TestDocumentsKeepToTheirLimit(t *testing.T) {
	d := newDocuments(nil, 100)
	tenant, definition := uuid.New(), uuid.New()
	key := func(version int) documentKey { return documentKey{tenant, definition, version} }
	docs := map[int]*entityactions.Document{}
	put := func(version, size int) {
		docs[version] = &entityactions.Document{}
		d.put(key(version), docs[version], size)
	}
	want := func(size int, versions ...int) {
		t.Helper()
		if d.size != size || len(d.byKey) != len(versions) || d.order.Len() != len(versions) {
			t.Errorf("%d bytes in %d documents, want %d in %d", d.size, len(d.byKey), size, len(versions))
		}
		for _, v := range versions {
			if e, ok := d.byKey[key(v)]; !ok || cached(e).doc != docs[v] {
				t.Errorf("version %d is not kept", v)
			}
		}
	}
	put(1, 40)
	put(2, 40)
	if d.get(key(1)) != docs[1] {
		t.Error("version 1 is not found")
	}
	put(3, 40) // version 2 was used the longest ago
	want(80, 1, 3)
	put(4, 101)
	want(80, 1, 3)
	d.put(key(3), &entityactions.Document{}, 40) // a second reader of the same version
	want(80, 1, 3)
	put(5, 100)
	want(100, 5)
	if d.get(documentKey{uuid.New(), definition, 5}) != nil {
		t.Error("another tenant gets the document")
	}
}

// oneVersion is a type's store with one version of its actions.
type oneVersion struct {
	doc   string
	reads int // of the document

	noNumber, noDocument error
}

func (o *oneVersion) NewestNumber(context.Context, pgx.Tx, string) (int32, error) {
	return 1, o.noNumber
}

func (o *oneVersion) Get(context.Context, pgx.Tx, string, int32) (*actionstore.Version, error) {
	o.reads++
	if o.noDocument != nil {
		return nil, o.noDocument
	}
	return &actionstore.Version{Version: 1, Document: json.RawMessage(o.doc)}, nil
}

func actionWith(params string) string {
	return `{"format": "nava.actions/v1", "actions": {"a": {"params": {"type": "object", "additionalProperties": false, "properties": {` + params + `}}, "edits": [{"set": {"field": "f", "value": 1}}]}}}`
}

// newest charges a document what it can take in memory, not what it takes as
// stored, and hands out one that is over the limit without keeping it.
func TestDocumentsChargeForMemory(t *testing.T) {
	doc := actionWith("")
	charge := memoryFactor * len(doc)
	if charge <= len(doc) {
		t.Errorf("a document of %d bytes is charged %d", len(doc), charge)
	}
	for _, tc := range []struct {
		limit, size, reads int
	}{{charge, charge, 1}, {charge - 1, 0, 2}} {
		store := &oneVersion{doc: doc}
		d := newDocuments(store, tc.limit)
		tenant, definition := uuid.New(), uuid.New()
		for range 2 {
			if got, n, err := d.newest(t.Context(), nil, tenant, definition, "job"); err != nil || n != 1 || got.Actions["a"] == nil {
				t.Fatalf("limit %d: %v, version %d, %v", tc.limit, got, n, err)
			}
		}
		if d.size != tc.size || store.reads != tc.reads {
			t.Errorf("limit %d: charged %d after %d reads, want %d after %d", tc.limit, d.size, store.reads, tc.size, tc.reads)
		}
	}
}

// A failed read is an error, never "no document", and nothing is kept: the
// next run reads again. A document that is cached doesn't hide that its
// version number couldn't be read.
func TestDocumentsReportAFailedRead(t *testing.T) {
	broken := errors.New("connection lost")
	doc := actionWith("")
	tenant, definition := uuid.New(), uuid.New()
	for name, store := range map[string]*oneVersion{
		"the newest number": {doc: doc, noNumber: broken},
		"the document":      {doc: doc, noDocument: broken},
	} {
		d := newDocuments(store, maxDocumentBytes)
		if got, n, err := d.newest(t.Context(), nil, tenant, definition, "job"); !errors.Is(err, broken) || got != nil || n != 0 {
			t.Errorf("%s fails: %v, version %d, %v", name, got, n, err)
		}
		if d.size != 0 || d.order.Len() != 0 || len(d.byKey) != 0 {
			t.Errorf("%s fails: %d bytes are kept", name, d.size)
		}
		store.noNumber, store.noDocument = nil, nil
		if got, _, err := d.newest(t.Context(), nil, tenant, definition, "job"); err != nil || got == nil {
			t.Errorf("%s, read again: %v, %v", name, got, err)
		}
		store.noNumber = broken
		if got, _, err := d.newest(t.Context(), nil, tenant, definition, "job"); !errors.Is(err, broken) || got != nil {
			t.Errorf("%s, once cached: %v, %v", name, got, err)
		}
	}
}

// A compiled schema keeps the whole path of each schema inside it, so small
// ones under long names take the most memory for what is stored. The library
// also keeps each path percent-encoded, where a space takes three bytes, while
// entityactions.MaxParamsPointers counts one. This is the worst of the shapes
// measured just below that limit (TICK-1646): the factor must stay above it.
func TestMemoryFactorCoversTheWorstShape(t *testing.T) {
	object := func(properties string) string {
		return `{"type":"object","additionalProperties":false,"properties":{` + properties + `}}`
	}
	worst := func(schemas int) []byte {
		leaves := make([]string, schemas)
		for i := range leaves {
			leaves[i] = fmt.Sprintf(`"%x":{"type":"array"}`, i)
		}
		schema := object(strings.Join(leaves, ","))
		for range 4 {
			schema = object(`"` + strings.Repeat(" ", entityactions.MaxName) + `":` + schema)
		}
		return []byte(actionWith(`"p":` + schema))
	}
	const most = 50
	if _, problems := entityactions.Parse(worst(most + 1)); len(problems) != 1 || problems[0].Rule != entityactions.RuleLimitExceeded {
		t.Errorf("one schema more: %v, want one %s: the shape is not the largest allowed", problems, entityactions.RuleLimitExceeded)
	}
	stored := worst(most)
	before := heapInUse()
	doc, problems := entityactions.Parse(stored)
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	times := float64(heapInUse()-before) / float64(len(stored))
	runtime.KeepAlive(doc)
	t.Logf("%d bytes stored take %.0f times as many in memory", len(stored), times)
	if times > memoryFactor {
		t.Errorf("%d bytes stored take %.0f times as many in memory, over the factor %d", len(stored), times, memoryFactor)
	}
	if memoryFactor*entityactions.MaxBytes > maxDocumentBytes {
		t.Errorf("a document of %d bytes is never kept", entityactions.MaxBytes)
	}
}

func heapInUse() int64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}
