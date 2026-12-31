package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/Navaladi2019/TicketingSystem/internal/acl"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/chain"
)

// turnContent is agent_turn.content: one exchange with the model. The turns of
// a run, one after another, are the conversation, so a request is built from
// the rows alone.
type turnContent struct {
	// Messages are the ones that this turn added before the reply.
	Messages []turnMessage `json:"messages"`
	// Reply is null if there was none, or none that we store.
	Reply  *turnMessage       `json:"reply"`
	Finish model.FinishReason `json:"finish,omitempty"`
	// Failure is why the run ends with this turn.
	Failure Failure `json:"failure,omitempty"`
	// Source is written by us, never from the model's text (ADR-012-A4 A4-8).
	Source modelSource `json:"model_source"`
}

type turnMessage struct {
	Role       model.Role `json:"role"`
	Text       string     `json:"text,omitempty"`
	ToolCalls  []turnCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type turnCall struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Arguments    json.RawMessage `json:"arguments"`
	ProviderData json.RawMessage `json:"provider_data,omitempty"`
}

func fromMessage(m model.Message) turnMessage {
	out := turnMessage{Role: m.Role, Text: m.Text, ToolCallID: m.ToolCallID}
	for _, c := range m.ToolCalls {
		out.ToolCalls = append(out.ToolCalls, turnCall(c))
	}
	return out
}

func (m turnMessage) message() model.Message {
	out := model.Message{Role: m.Role, Text: m.Text, ToolCallID: m.ToolCallID}
	for _, c := range m.ToolCalls {
		out.ToolCalls = append(out.ToolCalls, model.ToolCall(c))
	}
	return out
}

// modelSource is which model answered (ADR-012-A4 A4-8, PLAN-013 C7).
type modelSource struct {
	Hash              string  `json:"hash"`
	EnteredBy         string  `json:"entered_by"`
	ResponseModel     *string `json:"response_model"`
	SystemFingerprint *string `json:"system_fingerprint"`
}

// sourceOf describes the model that ref, which was sent, and resp name.
func sourceOf(adapter string, ref model.ModelRef, resp model.ChatResponse) (modelSource, error) {
	s := modelSource{EnteredBy: "tenant", ResponseModel: providerName(resp.Model), SystemFingerprint: providerName(resp.SystemFingerprint)}
	if ref.Origin == model.OriginInstallation {
		s.EnteredBy = "operator"
	}
	raw, err := json.Marshal(map[string]string{
		"adapter": adapter, "base_url": normalURL(ref.BaseURL), "entered_by": s.EnteredBy, "model": ref.Name,
	})
	if err != nil {
		return s, err
	}
	if raw, err = chain.CanonicalJSON(raw); err != nil {
		return s, err
	}
	sum := sha256.Sum256(raw)
	s.Hash = hex.EncodeToString(sum[:])
	return s, nil
}

// maxProviderName is in characters.
const maxProviderName = 200

func providerName(s string) *string {
	if s == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxProviderName || strings.ContainsRune(s, 0) {
		return nil
	}
	return &s
}

// normalURL writes scheme and host in lower case, always the port, and no slash
// at the end of the path.
func normalURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.Scheme, u.Host = strings.ToLower(u.Scheme), strings.ToLower(u.Host)
	if u.Port() == "" {
		port := "443"
		if u.Scheme == "http" {
			port = "80"
		}
		u.Host = strings.TrimSuffix(u.Host, ":") + ":" + port
	}
	return strings.TrimSuffix(u.String(), "/")
}

var errNotStorable = errors.New("agent: jsonb can't hold the answer")

// storable returns c as JSON that jsonb holds without a change of value. It
// refuses \u0000, unpaired surrogates, a key twice and numbers out of range, so
// that the text never reaches PostgreSQL, whose error would quote it.
func (c turnContent) storable() ([]byte, error) {
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, errNotStorable
	}
	if _, err := acl.CanonicalJSON(raw); err != nil {
		return nil, errNotStorable
	}
	if _, err := chain.CanonicalJSON(raw); err != nil {
		return nil, errNotStorable
	}
	return raw, nil
}

// sameCall reports whether a and b ask for the same thing: one tool, and
// arguments that are equal as canonical JSON.
func sameCall(a, b turnCall) bool {
	x, xerr := chain.CanonicalJSON(a.Arguments)
	y, yerr := chain.CanonicalJSON(b.Arguments)
	return xerr == nil && yerr == nil && a.Name == b.Name && string(x) == string(y)
}

// checkCalls returns why the calls of the last of turns may not run.
func checkCalls(turns []turnContent, max int) Failure {
	seen := map[string]bool{}
	var (
		last  turnCall
		equal int
	)
	for _, t := range turns {
		if t.Reply == nil || len(t.Reply.ToolCalls) == 0 {
			equal = 0 // a turn without calls starts the count again
			continue
		}
		for _, c := range t.Reply.ToolCalls {
			if seen[c.ID] { // a result would then answer two calls (SP-0 F6)
				return FailSchema
			}
			seen[c.ID] = true
			if equal > 0 && sameCall(last, c) {
				equal++
			} else {
				last, equal = c, 1
			}
			if equal == 3 {
				return FailRepeatedCall
			}
		}
	}
	if len(seen) > max {
		return FailMaxToolCalls
	}
	return ""
}
