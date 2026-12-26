package a2a

import (
	"encoding/json"
	"strings"

	sdk "github.com/a2aproject/a2a-go/v2/a2a"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/external"
)

// snapshot copies what we keep of a task, field by field. The rest holds our
// run token (ADR-012-E2, E2-8), so nothing of the task itself may leave here.
func snapshot(t *sdk.Task) (external.Snapshot, error) {
	st, ok := state(t.Status.State)
	if !ok || t.ID == "" {
		return external.Snapshot{}, external.NewError(external.CodeInvalidResponse)
	}
	s := external.Snapshot{TaskID: string(t.ID), ContextID: t.ContextID, State: st}
	if m := t.Status.Message; m != nil && st == external.StateInputRequired {
		s.QuestionID = m.ID
		var texts []string
		for _, p := range content(m.Parts) {
			if p.Text != "" {
				texts = append(texts, p.Text)
			}
		}
		s.Question = strings.Join(texts, "\n")
	}
	for _, m := range t.History {
		if m != nil {
			s.MessageIDs = append(s.MessageIDs, m.ID)
		}
	}
	for _, a := range t.Artifacts {
		if a != nil {
			s.Artifacts = append(s.Artifacts, external.Artifact{ID: string(a.ID), Name: a.Name, Parts: content(a.Parts)})
		}
	}
	return s, nil
}

// content keeps the text and the data parts. The SDK decodes a number in data
// as a float64, so an integer above 2^53 arrives rounded.
func content(parts sdk.ContentParts) []external.Part {
	var out []external.Part
	for _, p := range parts {
		if p == nil {
			continue
		}
		switch c := p.Content.(type) {
		case sdk.Text:
			out = append(out, external.Part{Text: string(c)})
		case sdk.Data:
			if b, err := json.Marshal(c.Value); err == nil {
				out = append(out, external.Part{Data: b})
			}
		}
	}
	return out
}

// state is false for a state we do not know. Guessing one could make the run
// take an unanswered question for an answered one.
func state(s sdk.TaskState) (external.State, bool) {
	switch s {
	case sdk.TaskStateSubmitted:
		return external.StateSubmitted, true
	case sdk.TaskStateWorking:
		return external.StateWorking, true
	case sdk.TaskStateInputRequired:
		return external.StateInputRequired, true
	case sdk.TaskStateAuthRequired:
		return external.StateAuthRequired, true
	case sdk.TaskStateCompleted:
		return external.StateCompleted, true
	case sdk.TaskStateFailed:
		return external.StateFailed, true
	case sdk.TaskStateCanceled:
		return external.StateCanceled, true
	case sdk.TaskStateRejected:
		return external.StateRejected, true
	}
	return "", false
}
