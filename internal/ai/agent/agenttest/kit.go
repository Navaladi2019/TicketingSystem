package agenttest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// The tools of Kit.
const (
	// KitRead answers with the ticket's title.
	KitRead = "kit_read"
	// KitAction is the one action that Kit offers.
	KitAction = "kit_change"
)

// Kit is the Gate and Executor of the S38 acceptance kit, on a real database.
// Every proposal needs a person. Its action adds a row to s38_effect, a table of
// the kit without a unique key, so that an action that ran twice would show.
type Kit struct {
	Pool *pgxpool.Pool

	failed sync.Map // the runs whose reading call has failed once
}

var (
	_ agent.Gate     = (*Kit)(nil)
	_ agent.Executor = (*Kit)(nil)
)

// Check asks a person about every proposal and accepts every answer.
func (*Kit) Check(_ context.Context, _ agent.RunRef, out agent.ModelOutput) (agent.Verdict, error) {
	if out.Proposal != nil {
		return agent.Verdict{Decision: agent.DecisionSuggest, Gate: "suggest_only"}, nil
	}
	return agent.Verdict{Decision: agent.DecisionRun}, nil
}

// Offered is KitAction.
func (*Kit) Offered(context.Context, agent.RunRef) ([]string, bool, error) {
	return []string{KitAction}, false, nil
}

// Tools are KitRead and the proposal of KitAction.
func (*Kit) Tools(context.Context, agent.RunRef) ([]model.ToolSpec, error) {
	object := json.RawMessage(`{"type":"object"}`)
	return []model.ToolSpec{
		{Name: KitRead, Description: "Read the ticket.", Parameters: object},
		{Name: agent.ProposePrefix + KitAction, Description: "Propose the test change.", Parameters: object},
	}, nil
}

// kitArguments is what the script of the fake model tells KitRead to do.
type kitArguments struct {
	// WaitSeconds is how long the call takes, so that the kit can kill the worker
	// meanwhile.
	WaitSeconds int `json:"wait_seconds"`
	// FailFirst: the first attempt is a fault of ours whose text has the title.
	FailFirst bool `json:"fail_first"`
}

const (
	kitTitleSQL = `SELECT r.data->>'title' FROM agent_run a JOIN records r ON r.tenant_id = a.tenant_id AND r.id = a.subject_record_id
WHERE a.tenant_id = $1 AND a.id = $2`

	// The write checks the decision itself, as agent.Executor asks.
	kitApplySQL = `WITH applied AS (
    UPDATE agent_action a SET status = 'applied' WHERE a.tenant_id = $1 AND a.run_id = $2 AND a.call_no = $3 AND a.status = 'staged'
    AND EXISTS (SELECT 1 FROM ai_suggestion s WHERE s.tenant_id = a.tenant_id AND s.run_id = a.run_id AND s.call_no = a.call_no AND s.status = 'accepted')
    RETURNING a.tenant_id, a.run_id, a.call_no)
INSERT INTO s38_effect (tenant_id, run_id, call_no) SELECT tenant_id, run_id, call_no FROM applied`

	kitAppliedSQL = `SELECT EXISTS (SELECT 1 FROM agent_action WHERE tenant_id = $1 AND run_id = $2 AND call_no = $3 AND status = 'applied')`
)

// Call runs KitRead, or the proposal of KitAction once it is accepted.
func (k *Kit) Call(ctx context.Context, run agent.RunRef, call agent.ToolCall) (agent.ToolResult, error) {
	switch {
	case call.Name == KitRead:
		return k.read(ctx, run, call)
	case call.Name == agent.ProposePrefix+KitAction:
		return k.change(ctx, run, call)
	case strings.HasPrefix(call.Name, agent.ProposePrefix):
		return agent.ToolResult{Status: agent.ToolFailed}, nil
	}
	return agent.ToolResult{Status: agent.ToolRefused, Content: json.RawMessage(`{"error":"unknown_tool"}`)}, nil
}

func (k *Kit) read(ctx context.Context, run agent.RunRef, call agent.ToolCall) (agent.ToolResult, error) {
	var args kitArguments
	if json.Unmarshal(call.Arguments, &args) != nil {
		return agent.ToolResult{Status: agent.ToolRefused, Content: json.RawMessage(`{"error":"bad_arguments"}`)}, nil
	}
	var title string
	if err := workerguard.InTenantTx(ctx, k.Pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, kitTitleSQL, run.Tenant, run.ID).Scan(&title)
	}); err != nil {
		return agent.ToolResult{}, err
	}
	if args.FailFirst {
		if _, again := k.failed.LoadOrStore(run.ID, true); !again {
			return agent.ToolResult{}, errors.New("the ticket " + title + " can't be read")
		}
	}
	select {
	case <-ctx.Done():
		return agent.ToolResult{}, ctx.Err()
	case <-time.After(time.Duration(args.WaitSeconds) * time.Second):
	}
	content, err := json.Marshal(map[string]string{"title": title})
	return agent.ToolResult{Status: agent.ToolAnswered, Content: content}, err
}

func (k *Kit) change(ctx context.Context, run agent.RunRef, call agent.ToolCall) (agent.ToolResult, error) {
	applied := false
	if err := workerguard.InTenantTx(ctx, k.Pool, func(tx pgx.Tx) error {
		if err := agent.Hold(ctx, tx, run); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, kitApplySQL, run.Tenant, run.ID, call.No); err != nil {
			return fmt.Errorf("agenttest: make the change: %w", err)
		}
		return tx.QueryRow(ctx, kitAppliedSQL, run.Tenant, run.ID, call.No).Scan(&applied)
	}); err != nil {
		return agent.ToolResult{}, err
	}
	if !applied {
		return agent.ToolResult{Status: agent.ToolFailed}, nil
	}
	return agent.ToolResult{Status: agent.ToolApplied, Content: json.RawMessage(`{"status":"applied"}`)}, nil
}
