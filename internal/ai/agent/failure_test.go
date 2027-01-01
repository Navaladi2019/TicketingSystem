package agent

import (
	"errors"
	"fmt"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/settings"
)

func TestCantStart(t *testing.T) {
	for from, want := range map[error]Failure{
		settings.ErrNotOptedIn:        FailNotOptedIn,
		settings.ErrNoModel:           FailNoModel,
		settings.ErrResidency:         FailNoModel,
		settings.ErrInstallationModel: FailModelGone,
		settings.ErrUnknownRole:       FailBadDefinition,
	} {
		err := cantStart(fmt.Errorf("wrapped: %w", from))
		got, ok := errors.AsType[*CantStart](err)
		if !ok || got.Failure != want || err.Error() != "agent: can't start: "+string(want) {
			t.Errorf("%v became %v, want %s", from, err, want)
		}
	}
	// A fault of ours is retried.
	if fault := errors.New("no connection"); !errors.Is(cantStart(fault), fault) {
		t.Error("a fault was taken for a refusal")
	}
}

// This release's stub lets no agent do anything.
func TestRefuseAll(t *testing.T) {
	var r RefuseAll
	v, err := r.Check(t.Context(), RunRef{}, ModelOutput{Proposal: &ToolCall{}})
	if err != nil || v.Decision != DecisionRefuse || v.Gate == "" {
		t.Errorf("the gate said %+v, %v", v, err)
	}
	actions, leftOut, err := r.Offered(t.Context(), RunRef{})
	if err != nil || len(actions) != 0 || !leftOut {
		t.Errorf("offered %v, %v, %v", actions, leftOut, err)
	}
	if tools, err := r.Tools(t.Context(), RunRef{}); err != nil || len(tools) != 0 {
		t.Errorf("tools %v, %v", tools, err)
	}
	if res, err := r.Call(t.Context(), RunRef{}, ToolCall{}); err != nil || res.Status != ToolFailed {
		t.Errorf("a call came to %+v, %v", res, err)
	}
}

// ADR-012-A4 A4-8: one spelling for each address.
func TestModelAddress(t *testing.T) {
	for raw, want := range map[string]string{
		"HTTP://Models.Example.test/v1/":  "http://models.example.test:80/v1",
		"https://models.example.test":     "https://models.example.test:443",
		"https://models.example.test:/V1": "https://models.example.test:443/V1",
		"http://127.0.0.1:8080/v1":        "http://127.0.0.1:8080/v1",
	} {
		a, err := sourceOf("x", model.ModelRef{BaseURL: raw}, model.ChatResponse{})
		if err != nil {
			t.Fatal(err)
		}
		b, _ := sourceOf("x", model.ModelRef{BaseURL: want}, model.ChatResponse{})
		if normalURL(raw) != want || a.Hash != b.Hash {
			t.Errorf("%s became %s, want %s", raw, normalURL(raw), want)
		}
	}
}
