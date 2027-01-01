package main

import (
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent/adkhost"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// ADR-012-E4 E4-6: a pin is off only if it is listed, and a pin that this
// release doesn't have stops the start.
func TestADR012E4AgentsOn(t *testing.T) {
	for _, tc := range []struct {
		off     []string
		on, bad bool
	}{
		{off: nil, on: true},
		{off: []string{adkhost.Pin}},
		{off: []string{"gadk1.0.0"}, bad: true},
		{off: []string{adkhost.Pin, "gadk9"}, bad: true},
	} {
		on, err := agentsOn(tc.off)
		if on != tc.on || (err != nil) != tc.bad {
			t.Errorf("%v: on %v, %v", tc.off, on, err)
		}
		if err != nil && !strings.Contains(err.Error(), adkhost.Pin) {
			t.Errorf("%v doesn't name the pin there is", err)
		}
	}
}

// With the pin off nothing of the agent is registered, and the rest is as ever.
func TestADR012E4PinOffRegistersNoAgent(t *testing.T) {
	w, bw := &recordingRegistry{}, &recordingRegistry{}
	registerAll(w, bw, nil, allRegistrations(), true)
	registered := append(w.activities, bw.activities...)
	if len(registered) < 20 {
		t.Errorf("only %d activities are registered", len(registered))
	}
	for _, name := range registered {
		if strings.HasPrefix(name, workerguard.AgentWorkflowType+".") {
			t.Errorf("%s is registered on another worker's queue", name)
		}
	}
}
