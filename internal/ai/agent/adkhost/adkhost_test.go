package adkhost

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/sdk/testsuite"
	adkmodel "google.golang.org/adk/v2/model"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent/agenttest"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model/fake"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/settings"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

func TestNew(t *testing.T) {
	tools := &agenttest.Tools{}
	whole := agent.Turns{Runs: agent.Runs{Pool: &pgxpool.Pool{}, Models: &settings.Installation{}, Pin: Pin}, Provider: fake.New(t), Tools: tools}
	if _, err := New(whole, tools); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*agent.Turns){
		"no pool":      func(a *agent.Turns) { a.Pool = nil },
		"no models":    func(a *agent.Turns) { a.Models = nil },
		"no provider":  func(a *agent.Turns) { a.Provider = nil },
		"no tools":     func(a *agent.Turns) { a.Tools = nil },
		"another pin":  func(a *agent.Turns) { a.Pin = "gadk0" },
		"no pin given": func(a *agent.Turns) { a.Pin = "" },
	} {
		part := whole
		change(&part)
		if _, err := New(part, tools); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := New(whole, nil); err == nil {
		t.Error("no gate: accepted")
	}
}

// The run comes from the workflow's id alone. An activity of any other
// workflow is denied before it touches anything: this host has no database.
func TestActivitiesOfAnotherWorkflow(t *testing.T) {
	h := &Host{}
	for name, act := range map[string]struct {
		fn   any
		args []any
	}{
		"prepare":   {h.prepare, nil},
		"read":      {h.read, []any{callArgs{}}},
		"propose":   {h.propose, []any{callArgs{}}},
		"apply":     {h.apply, []any{0}},
		"decisions": {h.decisions, nil},
		"expire":    {h.expire, nil},
		"answer":    {h.answer, nil},
		"finish":    {h.finish, []any{agent.Failure("")}},
		"left":      {h.left, nil},
		"model": {func(ctx context.Context) error {
			_, err := stored{h}.ask(ctx, &adkmodel.LLMRequest{})
			return err
		}, nil},
	} {
		var suite testsuite.WorkflowTestSuite
		env := suite.NewTestActivityEnvironment()
		env.RegisterActivity(act.fn)
		if _, err := env.ExecuteActivity(act.fn, act.args...); !workerguard.IsTenantGuard(err) {
			t.Errorf("%s: %v, want a denial", name, err)
		}
	}
}
