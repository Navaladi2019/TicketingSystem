package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// Calls runs the model's tool calls. The workflow names a call by its number
// and by the model's id. The call itself is read from the stored turn.
type Calls struct {
	Runs
	Gate  Gate
	Tools Executor
}

// Setup is what the workflow needs to know of a run: names and numbers of the
// published agent and step.
type Setup struct {
	// Tools are the names the model may call.
	Tools []string
	// MaxProposals is Spec.MaxProposals.
	MaxProposals int
	// FinalTurn: the agent has an output schema, so its text answer is asked
	// for once more in that format.
	FinalTurn bool
	Failure   Failure
}

// Prepare marks the run as running and stores which actions it may propose.
func (c Calls) Prepare(ctx context.Context, run RunRef) (Setup, error) {
	if err := c.Begin(ctx, run); err != nil {
		return Setup{}, err
	}
	p, err := c.plan(ctx, run)
	if errors.Is(err, errPlan) {
		return Setup{Failure: FailBadDefinition}, nil
	} else if err != nil {
		return Setup{}, err
	}
	offer, err := c.Offer(ctx, run, c.Tools)
	if err != nil {
		return Setup{}, err
	}
	if len(offer.Actions) == 0 {
		return Setup{Failure: FailNoActions}, nil
	}
	tools, err := c.Tools.Tools(ctx, run)
	if err != nil {
		return Setup{}, err
	}
	s := Setup{MaxProposals: p.spec.MaxProposals, FinalTurn: p.spec.OutputSchema != nil}
	for _, t := range tools {
		s.Tools = append(s.Tools, t.Name)
	}
	return s, nil
}

func (r Runs) plan(ctx context.Context, run RunRef) (p plan, err error) {
	err = r.tx(ctx, run.Tenant, func(tx pgx.Tx) error {
		p, err = r.readPlan(ctx, tx, run)
		return err
	})
	return p, err
}

const callSQL = `SELECT c FROM agent_turn t, jsonb_array_elements(t.content #> '{reply,tool_calls}') c
WHERE t.tenant_id = $1 AND t.run_id = $2 AND jsonb_typeof(t.content #> '{reply,tool_calls}') = 'array' AND c ->> 'id' = $3`

// call reads the model's call id as number no.
func (r Runs) call(ctx context.Context, run RunRef, no int, id string) (ToolCall, error) {
	var stored turnCall
	err := r.tx(ctx, run.Tenant, func(tx pgx.Tx) error {
		var raw []byte
		if err := tx.QueryRow(ctx, callSQL, run.Tenant, run.ID, id).Scan(&raw); err != nil {
			return fmt.Errorf("agent: read the call: %w", withoutDetail(err))
		}
		if json.Unmarshal(raw, &stored) != nil {
			return errors.New("agent: a stored call can't be read")
		}
		return nil
	})
	return ToolCall{No: no, Name: stored.Name, Arguments: stored.Arguments}, err
}

// Read runs a tool that only reads, and returns its answer for the model, or a
// Failure if the tool failed. A refused call is an answer too.
func (c Calls) Read(ctx context.Context, run RunRef, no int, id string) (string, Failure, error) {
	call, err := c.call(ctx, run, no, id)
	if err != nil {
		return "", "", err
	}
	if strings.HasPrefix(call.Name, ProposePrefix) {
		return "", "", errors.New("agent: a proposal is no reading call")
	}
	res, err := c.Tools.Call(ctx, run, call)
	if err != nil {
		return "", "", err
	}
	if res.Status != ToolAnswered && res.Status != ToolRefused {
		return "", FailToolFailed, nil
	}
	return string(res.Content), "", nil
}

// ProposalState is what becomes of a proposal.
type ProposalState string

// The states.
const (
	ProposalRefused ProposalState = "refused" // by the gate
	ProposalWaits   ProposalState = "waits"   // for a person
	ProposalRuns    ProposalState = "runs"    // without one
)

// Propose checks a proposal and stores it. The answer is always the stored one,
// and the gate isn't asked again once there is one: what it says may change
// between two attempts, and a person may already see the suggestion.
func (c Calls) Propose(ctx context.Context, run RunRef, no int, id string) (ProposalState, error) {
	if state, err := c.proposal(ctx, run, no); state != "" || err != nil {
		return state, err
	}
	call, err := c.call(ctx, run, no, id)
	if err != nil {
		return "", err
	}
	action, ok := strings.CutPrefix(call.Name, ProposePrefix)
	p, err := c.plan(ctx, run)
	if err != nil {
		return "", err
	}
	verdict := Verdict{Decision: DecisionRefuse, Gate: "not_offered"}
	if ok && slices.Contains(p.offer.Actions, action) {
		if verdict, err = c.Gate.Check(ctx, run, ModelOutput{Proposal: &call}); err != nil {
			return "", err
		}
	}
	target, err := json.Marshal(storedCall{Name: call.Name, Arguments: call.Arguments})
	if err != nil {
		return "", err
	}
	s := Staged{CallNo: no, Action: action, Target: target, Payload: target, Gate: verdict.Gate, Wait: p.step.ApprovalSeconds()}
	switch {
	case verdict.Decision == DecisionSuggest, verdict.Decision == DecisionRun && !p.mayRun():
		_, err = c.Stage(ctx, run, p.stepID, s)
	case verdict.Decision == DecisionRun:
		err = c.store(ctx, run, p.stepID, s, "auto", "staged")
	default:
		err = c.store(ctx, run, p.stepID, s, "needs_approval", "void")
	}
	if err != nil {
		return "", err
	}
	// Another attempt may have stored its answer first.
	state, err := c.proposal(ctx, run, no)
	if err == nil && state == "" {
		err = errors.New("agent: the proposal was not stored")
	}
	return state, err
}

const proposalSQL = `SELECT policy, status FROM agent_action WHERE tenant_id = $1 AND run_id = $2 AND call_no = $3`

// proposal reads what became of the stored proposal no, or "" if there is none.
func (r Runs) proposal(ctx context.Context, run RunRef, no int) (state ProposalState, err error) {
	err = r.tx(ctx, run.Tenant, func(tx pgx.Tx) error {
		if err := Hold(ctx, tx, run); err != nil {
			return err
		}
		var policy, status string
		switch err := tx.QueryRow(ctx, proposalSQL, run.Tenant, run.ID, no).Scan(&policy, &status); {
		case errors.Is(err, pgx.ErrNoRows):
			return nil
		case err != nil:
			return fmt.Errorf("agent: read the action: %w", withoutDetail(err))
		}
		switch {
		case status == "void":
			state = ProposalRefused
		case policy == "auto":
			state = ProposalRuns
		default:
			state = ProposalWaits
		}
		return nil
	})
	return state, err
}

// mayRun reports whether an action of the step may run without a person: not on
// the lowest autonomy, nor if one of the step's actions is missing here (A3).
func (p plan) mayRun() bool { return p.autonomy != def.AutonomySuggest && !p.offer.LeftOut }

// storedCall is agent_action.target.
type storedCall struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

const storeActionSQL = `INSERT INTO agent_action (tenant_id, run_id, call_no, kind, target, policy, gate, idempotency_key, status)
VALUES ($1, $2, $3, $4, $5, $8, NULLIF($6, ''), $7, $9) ON CONFLICT (tenant_id, run_id, call_no) DO NOTHING`

// store keeps a proposal that no person decides on.
func (r Runs) store(ctx context.Context, run RunRef, step uuid.UUID, s Staged, policy, status string) error {
	return r.tx(ctx, run.Tenant, func(tx pgx.Tx) error {
		if err := Hold(ctx, tx, run); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, storeActionSQL, run.Tenant, run.ID, s.CallNo, s.Action, s.Target, s.Gate, WriteKey(run, step, s.CallNo), policy, status); err != nil {
			return fmt.Errorf("agent: store the action: %w", withoutDetail(err))
		}
		return nil
	})
}

const actionSQL = `SELECT target FROM agent_action WHERE tenant_id = $1 AND run_id = $2 AND call_no = $3`

// Apply runs the stored proposal no and returns its result for the model, or a
// Failure if it can't run any more. That it may run is checked by the
// Executor, in the statement that writes.
func (c Calls) Apply(ctx context.Context, run RunRef, no int) (string, Failure, error) {
	var stored storedCall
	if err := c.tx(ctx, run.Tenant, func(tx pgx.Tx) error {
		var raw []byte
		if err := tx.QueryRow(ctx, actionSQL, run.Tenant, run.ID, no).Scan(&raw); err != nil {
			return fmt.Errorf("agent: read the action: %w", withoutDetail(err))
		}
		if json.Unmarshal(raw, &stored) != nil {
			return errors.New("agent: a stored action can't be read")
		}
		return nil
	}); err != nil {
		return "", "", err
	}
	res, err := c.Tools.Call(ctx, run, ToolCall{No: no, Name: stored.Name, Arguments: stored.Arguments})
	if err != nil {
		return "", "", err
	}
	if res.Status != ToolApplied {
		return "", FailActionFailed, nil
	}
	return string(res.Content), "", nil
}

// Answer checks the final answer, that of the last turn.
func (c Calls) Answer(ctx context.Context, run RunRef) (Failure, error) {
	var turns []turnContent
	var p plan
	if err := c.tx(ctx, run.Tenant, func(tx pgx.Tx) error {
		var err error
		if turns, err = readTurns(ctx, tx, run); err != nil {
			return err
		}
		p, err = c.readPlan(ctx, tx, run)
		return err
	}); err != nil {
		return "", err
	}
	if len(turns) == 0 || turns[len(turns)-1].Reply == nil {
		return "", errors.New("agent: the run has no answer")
	}
	text := turns[len(turns)-1].Reply.Text
	answer := json.RawMessage(text)
	if p.spec.OutputSchema == nil {
		var err error
		if answer, err = json.Marshal(text); err != nil {
			return "", err
		}
	}
	v, err := c.Gate.Check(ctx, run, ModelOutput{Answer: answer})
	if err != nil {
		return "", err
	}
	if v.Decision != DecisionRun {
		return FailGateRefused, nil
	}
	return "", nil
}
