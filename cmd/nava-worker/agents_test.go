package main

import (
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent/adkhost"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/settings"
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

// The host that the worker builds has everything nava.agent needs: its workflow
// and every activity that the workflow calls.
func TestNewAgentHost(t *testing.T) {
	tel, _ := newTemporal(t)
	h, err := newAgentHost(agent.Runs{Pool: new(pgxpool.Pool), Models: &settings.Installation{}, Pin: adkhost.Pin}, tel)
	if err != nil {
		t.Fatal(err)
	}
	w := &recordingRegistry{}
	h.Register(w)
	for _, name := range []string{
		adkhost.PrepareActivity, adkhost.ReadActivity, adkhost.ProposeActivity, adkhost.ApplyActivity, adkhost.DecisionsActivity,
		adkhost.ExpireActivity, adkhost.AnswerActivity, adkhost.FinishActivity, adkhost.LeftActivity,
	} {
		if !slices.Contains(w.activities, name) {
			t.Errorf("%s isn't registered", name)
		}
	}
}

// The SDK's own limit is 1,000 activities at once, on a pool of 10 connections.
func TestAgentActivitiesAreLimited(t *testing.T) {
	tel, _ := newTemporal(t)
	g, err := workerguard.New(slog.New(slog.DiscardHandler), tel.MeterProvider)
	if err != nil {
		t.Fatal(err)
	}
	if n := agentWorkerOptions(g, nil, nil, nil).MaxConcurrentActivityExecutionSize; n != maxAgentActivities {
		t.Errorf("%d activities of agents at once, want %d", n, maxAgentActivities)
	}
}
