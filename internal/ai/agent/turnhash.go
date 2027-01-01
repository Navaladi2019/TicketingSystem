package agent

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/chain"
	"github.com/Navaladi2019/TicketingSystem/internal/secret"
)

// Hash is one hash of the turn log.
type Hash = [sha256.Size]byte

// turnDomain keeps these MACs apart from agent_payload's, which use the same key.
const turnDomain = "nava.agent_turn.v1"

// ContentHash is agent_turn.content_hash of a turn whose content is the JSON
// content (ADR-012-E6 E6-3). It holds the turn number, so that two equal turns
// have different hashes.
func ContentHash(key secret.Value, turnNo int, content []byte) (h Hash, err error) {
	canonical, err := chain.CanonicalJSON(content)
	if err != nil {
		return h, err
	}
	err = key.Expose(func(k []byte) error {
		m := hmac.New(sha256.New, k)
		// A Hash's Write never fails.
		_, _ = m.Write([]byte(turnDomain + "\x00" + strconv.Itoa(turnNo) + "\x00"))
		_, _ = m.Write(canonical)
		m.Sum(h[:0])
		return nil
	})
	return h, err
}

// TurnRow is what the chain covers of an agent_turn row: everything but the
// text. So the chain can be checked without the key, and after the purge.
type TurnRow struct {
	Tenant, Run uuid.UUID
	No          int
	Role        string
	ContentHash Hash
	TokensIn    int64
	TokensOut   int64
	LatencyMS   int64
	CostMicros  *int64 // nil is unknown
	Reported    bool
	CreatedAt   time.Time
}

// Hash is agent_turn.hash of r after a turn whose hash is prev: zeros before
// the first (E6-3). The run view checks the chain with the same function.
func (r TurnRow) Hash(prev Hash) (Hash, error) {
	turn, err := json.Marshal(map[string]any{
		"tenant_id":    r.Tenant.String(),
		"run_id":       r.Run.String(),
		"turn_no":      r.No,
		"role":         r.Role,
		"content_hash": hex.EncodeToString(r.ContentHash[:]),
		"tokens_in":    r.TokensIn,
		"tokens_out":   r.TokensOut,
		"latency_ms":   r.LatencyMS,
		"cost_micros":  r.CostMicros,
		"reported":     r.Reported,
		"created_at":   r.CreatedAt.UTC().Format(chain.TimeLayout),
	})
	if err != nil {
		return Hash{}, err
	}
	if turn, err = chain.CanonicalJSON(turn); err != nil {
		return Hash{}, err
	}
	return sha256.Sum256(append(prev[:], turn...)), nil
}
