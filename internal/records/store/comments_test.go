package store_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/records/store"
)

func TestLinkIDsKeepsOnlyLinksWhoseOtherEndIsReadable(t *testing.T) {
	t.Parallel()
	self, a, b, c := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	links := []store.Link{
		{ID: uuid.New(), SourceID: self, TargetID: a}, // outgoing, readable
		{ID: uuid.New(), SourceID: b, TargetID: self}, // incoming, readable
		{ID: uuid.New(), SourceID: self, TargetID: c}, // outgoing, unreadable
	}
	got := store.LinkIDs(links, self, map[uuid.UUID]bool{a: true, b: true})
	want := []uuid.UUID{links[0].ID, links[1].ID}
	if !slices.Equal(got, want) {
		t.Errorf("LinkIDs = %v, want %v", got, want)
	}
	if got := store.LinkIDs(links, self, nil); len(got) != 0 {
		t.Errorf("LinkIDs with nothing readable = %v, want none", got)
	}
}
