package fake

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
)

// maxBody bounds a request body.
const maxBody = 4 << 20

// Report is the state of a Server's script.
type Report struct {
	// Remaining is the number of steps not yet played.
	Remaining int `json:"remaining"`
	// Unexpected says why each refused request was refused.
	Unexpected []string `json:"unexpected"`
}

// Server is the fake over HTTP:
//
//	POST /v1/chat/completions  plays the next step; an unexpected request is a 400
//	PUT  /fake/script          replaces the script and clears the report
//	GET  /fake/report          returns the Report, which a test asserts on
//	GET  /healthz              200
//
// It has no authentication: it is for tests and the local stack only.
type Server struct {
	script script
	mux    *http.ServeMux
}

// NewServer returns a Server that plays steps.
func NewServer(steps ...Step) *Server {
	s := &Server{mux: http.NewServeMux()}
	s.script.load(steps)
	s.mux.HandleFunc("POST /v1/chat/completions", s.chat)
	s.mux.HandleFunc("PUT /fake/script", s.putScript)
	s.mux.HandleFunc("GET /fake/report", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, s.Report()) })
	s.mux.HandleFunc("GET /healthz", func(http.ResponseWriter, *http.Request) {})
	return s
}

// Report returns the script's state.
func (s *Server) Report() Report { return s.script.report() }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	s.mux.ServeHTTP(w, r)
}

// ReadScript reads a script: a JSON array of Step. An unknown field is an
// error.
func ReadScript(r io.Reader) ([]Step, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var steps []Step
	err := dec.Decode(&steps)
	return steps, err
}

func (s *Server) putScript(w http.ResponseWriter, r *http.Request) {
	steps, err := ReadScript(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "script: "+err.Error())
		return
	}
	s.script.load(steps)
	w.WriteHeader(http.StatusNoContent)
}

// The wire types are the fake's own, not the adapter's, so that a mistake in
// one is not repeated in the other.
type (
	chatRequest struct {
		Model          string          `json:"model"`
		MaxTokens      int             `json:"max_tokens"`
		ResponseFormat json.RawMessage `json:"response_format"`
		Messages       []chatMessage   `json:"messages"`
		Tools          []struct {
			Type     string `json:"type"`
			Function struct {
				Name        string          `json:"name"`
				Description string          `json:"description"`
				Parameters  json.RawMessage `json:"parameters"`
			} `json:"function"`
		} `json:"tools"`
	}
	chatMessage struct {
		Role       string     `json:"role"`
		Content    string     `json:"content"` // null reads as ""
		ToolCallID string     `json:"tool_call_id,omitempty"`
		ToolCalls  []chatCall `json:"tool_calls,omitempty"`
	}
	chatCall struct {
		ID           string          `json:"id"`
		Type         string          `json:"type"`
		ExtraContent json.RawMessage `json:"extra_content,omitempty"` // the provider data
		Function     chatFunction    `json:"function"`
	}
	chatFunction struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	}
)

func (s *Server) chat(w http.ResponseWriter, r *http.Request) {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var in chatRequest
	if err := dec.Decode(&in); err != nil {
		s.script.refuse("not a chat completion request: " + err.Error())
		writeError(w, http.StatusBadRequest, "unexpected request")
		return
	}
	req := model.ChatRequest{Model: model.ModelRef{Name: in.Model}}
	for _, m := range in.Messages {
		msg := model.Message{Role: model.Role(m.Role), Text: m.Content, ToolCallID: m.ToolCallID}
		for _, c := range m.ToolCalls {
			if c.ExtraContent != nil && model.ObjectOrNil(c.ExtraContent) == nil {
				s.script.refuse("extra_content is not an object")
				writeError(w, http.StatusBadRequest, "unexpected request")
				return
			}
			msg.ToolCalls = append(msg.ToolCalls, model.ToolCall{
				ID: c.ID, Name: c.Function.Name, Arguments: json.RawMessage(c.Function.Arguments), ProviderData: c.ExtraContent,
			})
		}
		req.Messages = append(req.Messages, msg)
	}
	for _, t := range in.Tools {
		req.Tools = append(req.Tools, model.ToolSpec{Name: t.Function.Name})
	}
	reply, ok := s.script.next(req)
	if !ok {
		writeError(w, http.StatusBadRequest, "unexpected request")
		return
	}
	if status, failed := errorStatus(reply.Error); failed {
		writeError(w, status, "scripted "+string(reply.Error))
		return
	}
	writeJSON(w, http.StatusOK, completion(in.Model, reply))
}

// errorStatus is the HTTP status that stands for code. schema has none: it is
// a 200 whose answer is malformed.
func errorStatus(code model.ErrorCode) (int, bool) {
	switch code {
	case "", model.CodeSchema:
		return 0, false
	case model.CodeTimeout:
		return http.StatusGatewayTimeout, true
	case model.CodeRateLimited:
		return http.StatusTooManyRequests, true
	case model.CodeAuth:
		return http.StatusUnauthorized, true
	case model.CodeBadRequest:
		return http.StatusBadRequest, true
	case model.CodeTooLarge:
		return http.StatusRequestEntityTooLarge, true
	}
	return http.StatusInternalServerError, true
}

func completion(name string, r Reply) any {
	msg := chatMessage{Role: string(model.RoleAssistant), Content: r.Text}
	for _, c := range r.ToolCalls {
		msg.ToolCalls = append(msg.ToolCalls, chatCall{ID: c.ID, Type: "function", ExtraContent: model.ObjectOrNil(c.ProviderData), Function: chatFunction{Name: c.Name, Arguments: string(c.Arguments)}})
	}
	if r.Error == model.CodeSchema {
		msg.ToolCalls = []chatCall{{ID: "malformed", Type: "function", Function: chatFunction{Name: "malformed", Arguments: "{"}}}
	}
	finish := r.Finish
	if finish == "" {
		finish = model.FinishStop
		if len(msg.ToolCalls) > 0 {
			finish = model.FinishToolCalls
		}
	}
	out := map[string]any{
		"id": "chatcmpl-fake", "object": "chat.completion", "created": 0, "model": r.model(name),
		"choices": []any{map[string]any{"index": 0, "message": msg, "finish_reason": finish}},
	}
	if r.SystemFingerprint != "" {
		out["system_fingerprint"] = r.SystemFingerprint
	}
	if r.InputTokens != 0 || r.OutputTokens != 0 {
		out["usage"] = map[string]int64{
			"prompt_tokens": r.InputTokens, "completion_tokens": r.OutputTokens, "total_tokens": r.InputTokens + r.OutputTokens,
		}
	}
	return out
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"message": message}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
