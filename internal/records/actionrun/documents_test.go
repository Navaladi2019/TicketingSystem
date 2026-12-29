package actionrun

import (
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/entityactions"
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
