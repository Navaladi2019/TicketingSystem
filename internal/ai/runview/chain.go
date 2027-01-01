package runview

import (
	"bytes"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
)

// link is one turn as its hash chain stores it.
type link struct {
	row        agent.TurnRow
	prev, hash agent.Hash
}

// verify reports whether the turns, in order, are the ones the agent wrote
// (ADR-012-E6 E6-3): numbered from 0 without a gap, each with the hash of the
// one before it and its own, and the last one's is head. It can't check a text
// against its content hash: only nava_worker reads the key (E6-6,
// AR-TICK-1348-02).
func verify(links []link, head []byte) (bool, error) {
	if len(links) == 0 {
		return head == nil, nil
	}
	var prev agent.Hash
	for i, l := range links {
		hash, err := l.row.Hash(prev)
		if err != nil {
			return false, err
		}
		if l.row.No != i || l.prev != prev || l.hash != hash {
			return false, nil
		}
		prev = hash
	}
	return bytes.Equal(prev[:], head), nil
}
