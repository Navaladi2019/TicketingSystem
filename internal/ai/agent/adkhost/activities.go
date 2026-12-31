package adkhost

import (
	"context"
	"encoding/json"
	"errors"
	"iter"
	"strconv"

	"go.temporal.io/sdk/activity"
	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/genai"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// runOf is the run that the activity belongs to, from its workflow's id.
func runOf(ctx context.Context) (agent.RunRef, error) {
	run, err := workerguard.AgentRunOf(activity.GetInfo(ctx).WorkflowExecution.ID)
	if err != nil {
		return run, workerguard.NotThisRun()
	}
	return run, nil
}

// callArgs names a tool call of the model.
type callArgs struct {
	No int
	ID string // the model's
}

type callResult struct {
	// Content is JSON for the model.
	Content string
	Failure agent.Failure
}

func (h *Host) prepare(ctx context.Context) (agent.Setup, error) {
	run, err := runOf(ctx)
	if err != nil {
		return agent.Setup{}, err
	}
	return h.Calls.Prepare(ctx, run)
}

func (h *Host) read(ctx context.Context, in callArgs) (callResult, error) {
	run, err := runOf(ctx)
	if err != nil {
		return callResult{}, err
	}
	content, failure, err := h.Calls.Read(ctx, run, in.No, in.ID)
	return callResult{Content: content, Failure: failure}, err
}

func (h *Host) propose(ctx context.Context, in callArgs) (agent.ProposalState, error) {
	run, err := runOf(ctx)
	if err != nil {
		return "", err
	}
	return h.Calls.Propose(ctx, run, in.No, in.ID)
}

func (h *Host) apply(ctx context.Context, no int) (callResult, error) {
	run, err := runOf(ctx)
	if err != nil {
		return callResult{}, err
	}
	content, failure, err := h.Calls.Apply(ctx, run, no)
	return callResult{Content: content, Failure: failure}, err
}

func (h *Host) decisions(ctx context.Context) ([]agent.Suggestion, error) {
	run, err := runOf(ctx)
	if err != nil {
		return nil, err
	}
	return h.Calls.Decisions(ctx, run)
}

func (h *Host) expire(ctx context.Context) ([]agent.Suggestion, error) {
	run, err := runOf(ctx)
	if err != nil {
		return nil, err
	}
	return h.Calls.Expire(ctx, run)
}

func (h *Host) answer(ctx context.Context) (agent.Failure, error) {
	run, err := runOf(ctx)
	if err != nil {
		return "", err
	}
	return h.Calls.Answer(ctx, run)
}

// finish ends the run, and logs why it failed: the rows keep only the path. It
// returns false if something is left to do first.
func (h *Host) finish(ctx context.Context, failure agent.Failure) (bool, error) {
	run, err := runOf(ctx)
	if err != nil {
		return false, err
	}
	exit, err := h.Calls.Finish(ctx, run, failure != "")
	if errors.Is(err, agent.ErrUnfinished) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	activity.GetLogger(ctx).Info("the agent's run has ended", "exit", string(exit), "failure", string(failure))
	return true, nil
}

func (h *Host) left(ctx context.Context) (agent.Left, error) {
	run, err := runOf(ctx)
	if err != nil {
		return agent.Left{}, err
	}
	return h.Calls.Left(ctx, run)
}

// --- the model ----------------------------------------------------------------

// modelName is what ADK calls every model. Which one answers is in agent_run.
const modelName = "nava"

// The labels by which the workflow tells the activity what to ask.
const (
	labelTurn  = "turn"
	labelFinal = "final"
)

// answered stands in ADK's session for a text of the model, which stays in
// agent_turn.
const answered = "answered"

// resultKey holds a tool's result, JSON in a string so that ADK changes nothing.
const resultKey = "result"

func (h *Host) model(context.Context, string) (adkmodel.LLM, error) { return stored{h}, nil }

// stored is ADK's model in the activity. It asks agent.Turns, which builds the
// request from the rows. Of ADK's own request it takes the tools' results only.
type stored struct{ h *Host }

func (stored) Name() string { return modelName }

func (s stored) GenerateContent(ctx context.Context, req *adkmodel.LLMRequest, _ bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		resp, err := s.ask(ctx, req)
		yield(resp, err)
	}
}

func (s stored) ask(ctx context.Context, req *adkmodel.LLMRequest) (*adkmodel.LLMResponse, error) {
	run, err := runOf(ctx)
	if err != nil {
		return nil, err
	}
	if req.Config == nil {
		return nil, errors.New("adkhost: a model call without its turn")
	}
	q := agent.Question{Final: req.Config.Labels[labelFinal] != "", Results: map[string]string{}}
	if q.No, err = strconv.Atoi(req.Config.Labels[labelTurn]); err != nil {
		return nil, errors.New("adkhost: a model call without its turn")
	}
	for _, r := range results(req.Contents) {
		if q.Results[r.ID], err = resultText(r.Response); err != nil {
			return nil, err
		}
	}
	reply, err := s.h.Turns.Ask(ctx, run, q)
	if err != nil {
		return nil, err
	}
	return response(reply), nil
}

func response(r agent.Reply) *adkmodel.LLMResponse {
	if r.Failure != "" {
		return failed(r.Failure)
	}
	content := &genai.Content{Role: genai.RoleModel}
	for _, c := range r.Calls {
		content.Parts = append(content.Parts, &genai.Part{FunctionCall: &genai.FunctionCall{ID: c.ID, Name: c.Name}})
	}
	if len(r.Calls) == 0 {
		content.Parts = []*genai.Part{{Text: answered}}
	}
	return &adkmodel.LLMResponse{Content: content, TurnComplete: true}
}

// failed ends ADK's turn. An error would be retried by the add-on.
func failed(f agent.Failure) *adkmodel.LLMResponse {
	return &adkmodel.LLMResponse{ErrorCode: string(f), TurnComplete: true}
}

// results are the tool results that follow the model's last message.
func results(contents []*genai.Content) (out []*genai.FunctionResponse) {
	for _, c := range contents {
		if c == nil {
			continue
		}
		if c.Role == genai.RoleModel {
			out = nil
		}
		for _, p := range c.Parts {
			if p != nil && p.FunctionResponse != nil {
				out = append(out, p.FunctionResponse)
			}
		}
	}
	return out
}

// resultText is a tool's result as the model gets it. A result that isn't ours
// is ADK's own: the model called a tool that doesn't exist.
func resultText(r map[string]any) (string, error) {
	if s, ok := r[resultKey].(string); ok && len(r) == 1 {
		return s, nil
	}
	raw, err := json.Marshal(r)
	return string(raw), err
}
