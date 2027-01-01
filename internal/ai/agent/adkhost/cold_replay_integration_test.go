//go:build integration

package adkhost

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/aitest"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model/fake"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// The sizes of the largest agent step, in docs/budgets.md, "Agent loop host".
const (
	maxStepEvents  = 950
	maxStepBytes   = 200 << 10
	maxStepPayload = 600 << 10
)

// The largest agent step (docs/budgets.md, "Agent loop host") replays from an
// empty cache within its budget, and asks no model. By default the step is
// small, which only keeps the test itself working. NAVA_TEST_COLD_REPLAY=full
// makes it 50 turns and 100 tool calls: that run is a measurement, and needs
// the machine for itself.
func TestColdReplayOfTheHost(t *testing.T) {
	const maxReplay = 5 * time.Second
	turns, rounds := 5, 1
	if os.Getenv("NAVA_TEST_COLD_REPLAY") == "full" {
		turns, rounds = 50, 3
	}
	// Two calls in each turn but the last, which answers, and four in the first.
	var script []fake.Step
	n := 0
	for turn := range turns - 1 {
		count := 2
		if turn == 0 {
			count = 4
		}
		var cs []fake.ToolCall
		for range count {
			n++
			cs = append(cs, fake.ToolCall{ID: fmt.Sprint("c", n), Name: "get_subject", Arguments: json.RawMessage(fmt.Sprintf(`{"n":%d}`, n))})
		}
		script = append(script, calls(cs...))
	}
	db := aitest.Migrated(t)
	seed(db)
	r := newRig(t, db, step{}, append(script, says("ok"))...).start()
	r.ended(workerguard.ExitNext, 0)
	hs := r.histories()
	if len(hs) != 1 || n != 2*turns || r.wire.count() != turns {
		t.Fatalf("%d histories, %d tool calls, %d model calls", len(hs), n, r.wire.count())
	}
	events, size := len(hs[0].GetEvents()), proto.Size(hs[0])
	if events > maxStepEvents || size > maxStepBytes {
		t.Errorf("%d events and %d bytes, want at most %d and %d", events, size, maxStepEvents, maxStepBytes)
	}
	for range rounds {
		began := time.Now()
		if err := r.replay(hs[0]); err != nil {
			t.Fatal(err)
		}
		took := time.Since(began)
		t.Logf("%d turns, %d tool calls, %d events, %d bytes: replayed in %s", turns, n, events, size, took.Round(time.Millisecond))
		if took > maxReplay {
			t.Errorf("the replay took %s, want at most %s", took, maxReplay)
		}
	}
	if r.wire.count() != turns {
		t.Error("a replay asked the model")
	}
}
