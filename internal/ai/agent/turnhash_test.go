package agent

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/secret"
)

// ADR-012-E6 E6-3, written out by hand: a stored chain can't be corrected later.
func TestTurnHash(t *testing.T) {
	raw := []byte("0123456789abcdef0123456789abcdef")
	key, err := secret.NewValue(raw)
	if err != nil {
		t.Fatal(err)
	}
	m := hmac.New(sha256.New, raw)
	m.Write([]byte("nava.agent_turn.v1\x007\x00" + `{"a":1,"b":"é"}`))
	content, err := ContentHash(key, 7, []byte(`{"b": "\u00e9", "a": 1.0}`))
	if err != nil || hex.EncodeToString(content[:]) != hex.EncodeToString(m.Sum(nil)) {
		t.Fatalf("content hash %x, %v", content, err)
	}
	if other, _ := ContentHash(key, 8, []byte(`{"a":1,"b":"é"}`)); other == content { // E6 test 1
		t.Error("two turns with one content have one hash")
	}
	null, err := ContentHash(key, 0, []byte(`null`))
	if err != nil || null == (Hash{}) {
		t.Errorf("no content: %x, %v", null, err)
	}
	r := TurnRow{Tenant: uuid.MustParse("0192F3A0-0000-7000-8000-00000000000A"), Run: uuid.MustParse("0192f3a0-0000-7000-8000-00000000000b"),
		No: 7, Role: "assistant", ContentHash: content, TokensIn: 10, TokensOut: 2, LatencyMS: 1500, CostMicros: new(int64(42)),
		CreatedAt: time.Date(2026, 12, 31, 23, 0, 0, 5000, time.FixedZone("", 3600))}
	prev := Hash{1}
	for cost, r := range map[string]TurnRow{"42": r, "null": func() TurnRow { r := r; r.CostMicros = nil; return r }()} {
		want := sha256.Sum256(append(prev[:], `{"content_hash":"`+hex.EncodeToString(content[:])+`","cost_micros":`+cost+
			`,"created_at":"2026-12-31T22:00:00.000005Z","latency_ms":1500,"reported":false,"role":"assistant","run_id":"0192f3a0-0000-7000-8000-00000000000b",`+
			`"tenant_id":"0192f3a0-0000-7000-8000-00000000000a","tokens_in":10,"tokens_out":2,"turn_no":7}`...))
		if got, err := r.Hash(prev); err != nil || got != want {
			t.Errorf("cost %s: hash %x, %v; want %x", cost, got, err, want)
		}
	}
}
