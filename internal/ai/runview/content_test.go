package runview

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
)

// The content is in the form of turnContent in internal/ai/agent.
func TestTurnRead(t *testing.T) {
	var turn Turn
	err := turn.read([]byte(`{
		"messages": [{"role": "system", "text": "Be brief."}, {"role": "tool", "text": "{}", "tool_call_id": "c0"}],
		"reply": {"role": "assistant", "tool_calls": [{"id": "c1", "name": "set", "arguments": {"n": 1.50, "s": "<b>"}, "provider_data": "MARK1"}], "later": "MARK2"},
		"finish": "tool_calls", "failure": "MARK3 from a provider",
		"model_source": {"hash": "MARK4", "entered_by": "MARK5", "response_model": "MARK6", "system_fingerprint": "MARK7"},
		"later": "MARK8"}`))
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(struct {
		M []Message `json:"m"`
		R *Message  `json:"r"`
		F *string   `json:"f"`
		X *string   `json:"x"`
	}{turn.Messages, turn.Reply, turn.Finish, turn.Failure})
	want := `{"m":[{"role":"system","text":"Be brief.","tool_call_id":null,"tool_calls":[]},{"role":"tool","text":"{}","tool_call_id":"c0","tool_calls":[]}],` +
		`"r":{"role":"assistant","text":null,"tool_call_id":null,"tool_calls":[{"id":"c1","name":"set","arguments":{"n":1.50,"s":"\u003cb\u003e"}}]},` +
		`"f":"tool_calls","x":"other"}`
	if err != nil || string(got) != want {
		t.Errorf("%s, %v\nwant %s", got, err, want)
	}

	var purged Turn
	if err := purged.read(nil); err != nil || purged.Messages != nil || purged.Reply != nil || purged.Finish != nil || purged.Failure != nil {
		t.Errorf("a purged turn: %+v, %v", purged, err)
	}
	var failed Turn
	if err := failed.read([]byte(`{"messages": null, "reply": null, "failure": "model_refused", "finish": "MARK9"}`)); err != nil ||
		failed.Messages == nil || failed.Reply != nil || *failed.Failure != "model_refused" || *failed.Finish != "other" {
		t.Errorf("a failed turn: %+v, %v", failed, err)
	}
	if err := failed.read([]byte(`{"messages": "MARK10"}`)); err == nil || strings.Contains(err.Error(), "MARK") {
		t.Errorf("content of another form: %v, want an error that doesn't quote it", err)
	}
}

// ADR-012-E6 test 13, and the numbering.
func TestVerify(t *testing.T) {
	// written is the log of a run of n turns as the agent writes it.
	written := func(n int) ([]link, []byte) {
		var (
			out  []link
			prev agent.Hash
		)
		for i := range n {
			l := link{prev: prev, row: agent.TurnRow{
				Tenant: uuid.UUID{1}, Run: uuid.UUID{2}, No: i, Role: "assistant", ContentHash: agent.Hash{byte(i)},
				TokensIn: 10, TokensOut: 2, LatencyMS: 3, Reported: true, CreatedAt: time.Date(2027, 1, 1, 0, 0, i, 1000, time.UTC),
			}}
			if i > 0 { // the first has an unknown cost
				l.row.CostMicros = new(int64(4))
			}
			var err error
			if l.hash, err = l.row.Hash(prev); err != nil {
				t.Fatal(err)
			}
			prev = l.hash
			out = append(out, l)
		}
		return out, prev[:]
	}
	check := func(what string, links []link, head []byte, want bool) {
		t.Helper()
		if got, err := verify(links, head); err != nil || got != want {
			t.Errorf("%s: %v, %v; want %v", what, got, err, want)
		}
	}
	links, head := written(3)
	check("as written", links, head, true)
	check("no turns and no head", nil, nil, true)
	check("a head without turns", nil, head, false)
	check("turns without a head", links, nil, false)
	check("the last turn is missing", links[:2], head, false)
	check("the first turn is missing", links[1:], head, false)
	check("a turn in the middle is missing", slices.Delete(slices.Clone(links), 1, 2), head, false)
	check("another head", links, make([]byte, 32), false)
	for what, change := range map[string]func(*link){
		"tenant": func(l *link) { l.row.Tenant[0]++ }, "run": func(l *link) { l.row.Run[0]++ }, "number": func(l *link) { l.row.No++ },
		"role": func(l *link) { l.row.Role = "user" }, "content hash": func(l *link) { l.row.ContentHash[0]++ },
		"tokens in": func(l *link) { l.row.TokensIn++ }, "tokens out": func(l *link) { l.row.TokensOut++ }, "latency": func(l *link) { l.row.LatencyMS++ },
		"cost": func(l *link) { l.row.CostMicros = new(int64(0)) }, "reported": func(l *link) { l.row.Reported = false },
		"created at": func(l *link) { l.row.CreatedAt = l.row.CreatedAt.Add(time.Microsecond) },
		"hash":       func(l *link) { l.hash[0]++ }, "previous hash": func(l *link) { l.prev[0]++ },
	} {
		for i := range links {
			changed := slices.Clone(links)
			change(&changed[i])
			check(what+" of a turn changed", changed, head, false)
		}
	}
	// Hashes that fit each other, and numbers that don't start at 0.
	shifted, _ := written(1)
	shifted[0].row.No = 1
	hash, err := shifted[0].row.Hash(agent.Hash{})
	if err != nil {
		t.Fatal(err)
	}
	shifted[0].hash = hash
	check("numbers from 1", shifted, hash[:], false)
}
