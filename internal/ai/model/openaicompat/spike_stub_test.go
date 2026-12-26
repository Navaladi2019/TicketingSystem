//go:build spike

package openaicompat_test

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	stubModel   = "sp1-stub"
	stubContext = 2048
	stubKey     = "sp1-stub-key"
)

// newStub stands in for a real server while the harness is written. It has one
// slot, as a server on a small machine does.
func newStub() http.Handler {
	slot := make(chan struct{}, 1)
	fail := func(w http.ResponseWriter, status int, text string) {
		w.WriteHeader(status)
		_, _ = fmt.Fprintf(w, `{"error":{"message":%q}}`, text)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+stubKey { // as Gemini answers it
			w.WriteHeader(http.StatusBadRequest)
			_, _ = fmt.Fprint(w, `[{"error":{"code":400,"message":"stub: not a valid key"}}]`)
			return
		}
		var in struct {
			Model     string
			MaxTokens int `json:"max_tokens"`
			MaxNew    int `json:"max_completion_tokens"`
			Messages  []struct {
				Role, Content string
				ToolCalls     []struct {
					Extra json.RawMessage `json:"extra_content"`
				} `json:"tool_calls"`
			}
			Tools  []json.RawMessage
			Format *struct {
				JSONSchema struct{ Schema json.RawMessage } `json:"json_schema"`
			} `json:"response_format"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			fail(w, http.StatusBadRequest, "stub: cannot read the request")
			return
		}
		if in.Model != stubModel {
			fail(w, http.StatusNotFound, "stub: no model "+in.Model)
			return
		}
		for _, m := range in.Messages {
			if len(m.ToolCalls) > 0 && m.ToolCalls[0].Extra == nil { // as Gemini has it
				fail(w, http.StatusBadRequest, "stub: a call is missing its thought_signature")
				return
			}
		}
		select {
		case slot <- struct{}{}:
			defer func() { <-slot }()
		case <-r.Context().Done():
			return
		}
		last := in.Messages[len(in.Messages)-1]
		if strings.HasPrefix(last.Content, "Count") {
			select {
			case <-r.Context().Done():
			case <-time.After(30 * time.Second):
			}
			return
		}
		size := 0
		for _, m := range in.Messages {
			size += len(m.Content)
		}
		message, finish := map[string]any{"role": "assistant"}, "stop"
		text := "Paris, as a stub would say it."
		switch {
		case len(in.Tools) > 0 && last.Role == "user":
			text, finish = "", "tool_calls"
			message["tool_calls"] = []any{map[string]any{"id": "call_1", "type": "function", "extra_content": map[string]any{"google": map[string]any{"thought_signature": "sig"}}, "function": map[string]any{"name": "get_ticket", "arguments": `{"key":"INC-4711"}`}}}
		case in.Format != nil && strings.Contains(string(in.Format.JSONSchema.Schema), "priority"):
			text = `{"priority":"P2","category":"hardware"}`
		case in.Format != nil:
			text = `{"title":"Printer on fire","tags":["printer","fire","floor"]}`
		case last.Role == "tool":
			text = last.Content
		case strings.Contains(last.Content, "long"):
			text = strings.Repeat(text, 20)
		}
		tokens := len(text)/4 + 8
		if limit := max(in.MaxTokens, in.MaxNew); limit > 0 && tokens > limit && len(text) > limit {
			text, tokens, finish = text[:limit], limit, "length"
		}
		message["content"] = text
		var body io.Writer = w
		if r.Header.Get("Accept-Encoding") == "gzip" { // as hosted servers do
			w.Header().Set("Content-Encoding", "gzip")
			zip := gzip.NewWriter(w)
			defer func() { _ = zip.Close() }()
			body = zip
		}
		_ = json.NewEncoder(body).Encode(map[string]any{
			"choices": []any{map[string]any{"message": message, "finish_reason": finish}},
			"usage":   map[string]int{"prompt_tokens": min(size/4+1, stubContext), "completion_tokens": tokens, "total_tokens": min(size/4+1, stubContext) + tokens + 21},
		})
	})
	return mux
}
