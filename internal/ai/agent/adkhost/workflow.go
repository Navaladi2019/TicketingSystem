package adkhost

import (
	"context"
	"fmt"
	"iter"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.temporal.io/googleadk"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
	adkagent "google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	adkmodel "google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/toolutils"
	"google.golang.org/genai"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// ADK's names of the one session in a workflow.
const appName, userName, sessionName = "nava", "agent", "run"

// The shortest and the longest timer of a wait (ADR-012-E5 E5-1).
const minTimer, maxTimer = time.Second, 30 * 24 * time.Hour

const (
	// blobTime is one read or write of agent_payload, during which nothing
	// heartbeats (SP-0 F10).
	blobTime = 5 * time.Second
	// callTime is the longest model call (RFC-030 D6).
	callTime = 120 * time.Second
)

// carry goes from one run of the workflow to the next.
type carry struct {
	Session *googleadk.SessionSnapshot
	// Turns and Calls are how many there were: the next one's number.
	Turns, Calls int
	Setup        agent.Setup
	Waiting      waiting
	// Settling: ADK is done, and only finish is left.
	Settling bool
}

// waiting is the proposal that a person decides on.
type waiting struct {
	CallNo    int
	ConfirmID string // of ADK's confirmation
}

// Agent is the workflow nava.agent.
func (h *Host) Agent(ctx workflow.Context, in workerguard.AgentInput, from *carry) (*workerguard.AgentResult, error) {
	run, err := workerguard.AgentRunOf(workflow.GetInfo(ctx).WorkflowExecution.ID)
	if err != nil || run.ID != in.RunID {
		return nil, workerguard.NotThisRun()
	}
	l := &loop{h: h, in: in, ctx: workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 10*time.Second + 2*blobTime,
		RetryPolicy:         &temporal.RetryPolicy{InitialInterval: time.Second, BackoffCoefficient: 2, MaximumInterval: time.Minute, MaximumAttempts: 10},
	})}
	again, err := l.run(from)
	if err != nil {
		// Never its text: it could quote the model.
		workflow.GetLogger(ctx).Error("the agent's loop broke", "error_type", fmt.Sprintf("%T", err))
		l.failure = agent.FailUnavailable
	}
	if again == nil {
		// The only way out. If it keeps failing, the workflow fails and the
		// hourly check closes the rows.
		again, err = l.finish()
	}
	switch {
	case err != nil:
		return nil, err
	case again != nil:
		// Built and returned in one step (ADR-012-E6 E6-7).
		return nil, workflow.NewContinueAsNewError(ctx, workerguard.AgentWorkflowType, in, again)
	}
	return &workerguard.AgentResult{RunID: in.RunID}, nil
}

// loop is one run of the workflow. ADK calls it back from turnModel and callTool.
type loop struct {
	h      *Host
	in     workerguard.AgentInput
	ctx    workflow.Context
	adk    context.Context //nolint:containedctx // ADK's view of ctx, for the life of the workflow
	runner *runner.Runner
	svc    session.Service

	setup        agent.Setup
	turns, calls int
	// waiting is set while a person decides, and while ADK takes the decision up.
	waiting *waiting
	final   bool // the last request, for the answer in the output schema
	answer  bool // the model answered instead of calling a tool
	failure agent.Failure
}

// run does the agent's work. It returns what the next run of the workflow starts
// with, or nil if only finish is left, also after an error.
func (l *loop) run(from *carry) (*carry, error) {
	if from == nil {
		if l.failure = l.do(PrepareActivity, &l.setup); l.failure == "" {
			l.failure = l.setup.Failure
		}
	} else {
		l.setup, l.turns, l.calls, l.waiting = from.Setup, from.Turns, from.Calls, &from.Waiting
	}
	if l.failure != "" || from != nil && from.Settling {
		return nil, nil
	}
	if err := l.start(from); err != nil {
		return nil, err
	}
	msg := genai.NewContentFromText("start", genai.RoleUser)
	for l.failure == "" {
		if l.waiting != nil {
			status, again := l.wait()
			if again {
				snap, err := googleadk.ExportSession(l.adk, l.svc, appName, userName, sessionName)
				if err != nil {
					return nil, err
				}
				return &carry{Session: snap, Turns: l.turns, Calls: l.calls, Setup: l.setup, Waiting: *l.waiting}, nil
			}
			if l.failure != "" || status == agent.SuggestionTimedOut {
				break
			}
			msg = googleadk.ConfirmationResponse(googleadk.ConfirmationDecision{
				FunctionCallID: l.waiting.ConfirmID, Confirmed: status == agent.SuggestionAccepted,
			})
		}
		if err := l.drive(msg); err != nil {
			return nil, err
		}
		if l.waiting == nil {
			break
		}
	}
	if l.failure == "" && l.answer {
		if l.setup.FinalTurn {
			l.final = true
			if err := l.drive(genai.NewContentFromText("final", genai.RoleUser)); err != nil {
				return nil, err
			}
		}
		if l.failure == "" {
			var refused agent.Failure
			if l.failure = l.do(AnswerActivity, &refused); l.failure == "" {
				l.failure = refused
			}
		}
	}
	return nil, nil
}

// do runs an activity. One that fails for good ends the agent's run.
func (l *loop) do(name string, out any, args ...any) agent.Failure {
	if err := workflow.ExecuteActivity(l.ctx, name, args...).Get(l.ctx, out); err != nil {
		return agent.FailUnavailable
	}
	return ""
}

// start makes ADK's runner, with the session of the run before if there is one.
// One runner for each googleadk.NewContext, and no plugin or callback that
// answers for the model: ADK's ids would change on a replay (SP-3 F2).
func (l *loop) start(from *carry) error {
	var opts []googleadk.ContextOption
	if !l.h.parallelTools {
		// The calls of one reply run in its order (ADR-012-A3 P6).
		opts = append(opts, googleadk.WithSequentialToolFanout())
	}
	l.adk = googleadk.NewContext(l.ctx, opts...)
	tools := make([]tool.Tool, len(l.setup.Tools))
	for i, name := range l.setup.Tools {
		tools[i] = callTool{l: l, name: name}
	}
	root, err := llmagent.New(llmagent.Config{Name: "agent", Model: turnModel{l: l, next: googleadk.NewModel(modelName,
		googleadk.WithModelActivityOptions(workflow.ActivityOptions{
			StartToCloseTimeout: callTime + 2*blobTime, HeartbeatTimeout: 15 * time.Second,
			RetryPolicy: &temporal.RetryPolicy{InitialInterval: time.Second, BackoffCoefficient: 2, MaximumInterval: time.Minute, MaximumAttempts: 3},
		}))}, Tools: tools})
	if err != nil {
		return err
	}
	l.svc = session.InMemoryService()
	// Compaction stays off: it could drop the events that proposals counts.
	if l.runner, err = runner.New(runner.Config{AppName: appName, Agent: root, SessionService: l.svc, AutoCreateSession: true}); err != nil {
		return err
	}
	if from != nil {
		_, err = googleadk.ImportSession(l.adk, l.svc, from.Session)
	}
	return err
}

// drive lets ADK run until it stops: at an answer, at a proposal that waits, or
// where a tool says that nothing may follow.
func (l *loop) drive(msg *genai.Content) error {
	taken := l.waiting
	l.answer = false
	var events []*session.Event
	for ev, err := range l.runner.Run(l.adk, userName, sessionName, msg, adkagent.RunConfig{}) {
		if err != nil {
			return err
		}
		events = append(events, ev)
	}
	if l.waiting == taken {
		l.waiting = nil // the decision was taken up and no new proposal came
	}
	if l.waiting == nil || l.failure != "" {
		return nil
	}
	asked := googleadk.PendingConfirmations(events)
	if len(asked) != 1 { // never go on as if nobody had to decide
		l.failure = agent.FailUnavailable
		return nil
	}
	l.waiting.ConfirmID = asked[0].FunctionCallID
	return nil
}

// wait returns the decision on the waiting proposal, read from its row. A
// signal and the timer only wake: a run that continues as new loses neither.
// again says that the workflow must continue as new first.
func (l *loop) wait() (status agent.SuggestionStatus, again bool) {
	wake := workflow.GetSignalChannel(l.ctx, workerguard.AgentWakeSignal)
	read := DecisionsActivity
	for {
		// One read answers every signal that has come so far.
		var d outbox.Delivery
		for wake.ReceiveAsync(&d) {
		}
		// Once the timer has fired, expire first: the next run would wait again
		// before it does, and the person's time is over.
		if info := workflow.GetInfo(l.ctx); read != ExpireActivity && (info.GetCurrentHistoryLength() >= l.h.maxHistory || info.GetContinueAsNewSuggested()) {
			return "", true
		}
		var all []agent.Suggestion
		if l.failure = l.do(read, &all); l.failure != "" {
			return "", false
		}
		i := slices.IndexFunc(all, func(s agent.Suggestion) bool { return s.CallNo == l.waiting.CallNo })
		if i < 0 {
			l.failure = agent.FailUnavailable
			return "", false
		}
		if all[i].Status != agent.SuggestionPending {
			return all[i].Status, false
		}
		left := all[i].ExpiresAt.Sub(workflow.Now(l.ctx))
		if left <= 0 && read == DecisionsActivity {
			read = ExpireActivity
			continue
		}
		// Expired here and not yet in the database, whose clock is behind: the
		// shortest timer keeps this from being a tight loop.
		tctx, cancel := workflow.WithCancel(l.ctx)
		timer := workflow.NewTimer(tctx, min(max(left, minTimer), maxTimer))
		read = DecisionsActivity
		workflow.NewSelector(l.ctx).
			AddReceive(wake, func(c workflow.ReceiveChannel, _ bool) {
				var d outbox.Delivery
				c.Receive(l.ctx, &d)
			}).
			AddFuture(timer, func(workflow.Future) { read = ExpireActivity }).
			Select(l.ctx)
		cancel()
	}
}

// finish ends the run in the database, whatever ADK did or left out. If a
// suggestion is still open it waits for the decision, and an action that may
// run and hasn't is run first. It returns what the next run of the workflow
// starts with if that wait needs one.
func (l *loop) finish() (*carry, error) {
	ran := map[int]bool{}
	for {
		var done bool
		if err := workflow.ExecuteActivity(l.ctx, FinishActivity, l.failure).Get(l.ctx, &done); err != nil {
			return nil, err
		}
		if done {
			return nil, nil
		}
		var left agent.Left
		if l.failure = l.do(LeftActivity, &left); l.failure != "" || !left.Found {
			continue // failed, or decided meanwhile
		}
		if left.Waits {
			l.waiting = &waiting{CallNo: left.CallNo}
			if _, again := l.wait(); again {
				return &carry{Turns: l.turns, Calls: l.calls, Setup: l.setup, Waiting: *l.waiting, Settling: true}, nil
			}
			continue
		}
		if ran[left.CallNo] { // it reports success and changes nothing
			l.failure = agent.FailActionFailed
			continue
		}
		ran[left.CallNo] = true
		var res callResult
		if l.failure = l.do(ApplyActivity, &res, left.CallNo); l.failure == "" {
			l.failure = res.Failure
		}
	}
}

// --- what ADK calls -----------------------------------------------------------

// turnModel numbers the model's turns. ADK's request goes no further: the
// activity gets the turn's number and the tools' results.
type turnModel struct {
	l    *loop
	next adkmodel.LLM
}

func (turnModel) Name() string { return modelName }

func (m turnModel) GenerateContent(ctx context.Context, req *adkmodel.LLMRequest, stream bool) iter.Seq2[*adkmodel.LLMResponse, error] {
	return func(yield func(*adkmodel.LLMResponse, error) bool) {
		labels := map[string]string{labelTurn: strconv.Itoa(m.l.turns)}
		if m.l.final {
			labels[labelFinal] = "true"
		}
		m.l.turns++
		ask := &adkmodel.LLMRequest{Model: modelName, Config: &genai.GenerateContentConfig{Labels: labels}}
		if rs := results(req.Contents); len(rs) > 0 {
			c := &genai.Content{Role: genai.RoleUser}
			for _, r := range rs {
				c.Parts = append(c.Parts, &genai.Part{FunctionResponse: r})
			}
			ask.Contents = []*genai.Content{c}
		}
		for resp, err := range m.next.GenerateContent(ctx, ask, stream) {
			if err != nil {
				resp = failed(agent.FailModelUnavailable)
			}
			m.l.failure = agent.Failure(resp.ErrorCode)
			m.l.answer = resp.Content != nil && !slices.ContainsFunc(resp.Content.Parts, func(p *genai.Part) bool { return p.FunctionCall != nil })
			if !yield(resp, nil) {
				return
			}
		}
	}
}

// callTool is every tool of the agent. The activity reads the arguments from
// the stored turn.
type callTool struct {
	l    *loop
	name string
}

func (t callTool) Name() string      { return t.name }
func (callTool) Description() string { return "" }
func (callTool) IsLongRunning() bool { return false }

// Declaration is for ADK alone. The model gets agent.Executor's.
func (t callTool) Declaration() *genai.FunctionDeclaration {
	return &genai.FunctionDeclaration{Name: t.name}
}

// ProcessRequest registers this type. If it registered another, ADK would run
// that one, and nobody would be asked (SP-0).
func (t callTool) ProcessRequest(_ adkagent.Context, req *adkmodel.LLMRequest) error {
	return toolutils.PackTool(req, t)
}

// The results that the host gives itself.
const (
	resultRejected   = `{"status":"rejected"}`
	resultOneAtATime = `{"status":"one_at_a_time"}`
	resultEnded      = `{"status":"ended"}`
)

// Run answers one call. It never returns an error to ADK but the one that asks
// for a confirmation: the model would get the text of any other.
func (t callTool) Run(ctx adkagent.Context, _ any) (map[string]any, error) {
	l := t.l
	if l.failure != "" { // an earlier call of the reply has ended the run
		ctx.Actions().SkipSummarization = true
		return map[string]any{resultKey: resultEnded}, nil
	}
	content, asks := t.call(ctx)
	if asks {
		if err := ctx.RequestConfirmation("", nil); err != nil {
			return nil, err
		}
		ctx.Actions().SkipSummarization = true
		return nil, tool.ErrConfirmationRequired
	}
	if l.failure != "" {
		ctx.Actions().SkipSummarization = true
		content = resultEnded
	}
	return map[string]any{resultKey: content}, nil
}

// call runs the call and returns its result, or asks: a person must decide.
func (t callTool) call(ctx adkagent.Context) (content string, asks bool) {
	l := t.l
	if c := ctx.ToolConfirmation(); c != nil {
		t.lastProposal(ctx)
		if !c.Confirmed {
			return resultRejected, false
		}
		return t.apply(ctx, l.waiting.CallNo), false
	}
	args := callArgs{No: l.calls, ID: ctx.FunctionCallID()}
	l.calls++
	if !strings.HasPrefix(t.name, agent.ProposePrefix) {
		var res callResult
		if l.failure = t.do(ctx, ReadActivity, &res, args); l.failure == "" {
			l.failure = res.Failure
		}
		return res.Content, false
	}
	if !l.first(args.ID) {
		return resultOneAtATime, false
	}
	var state agent.ProposalState
	if l.failure = t.do(ctx, ProposeActivity, &state, args); l.failure != "" {
		return "", false
	}
	switch state {
	case agent.ProposalWaits:
		l.waiting = &waiting{CallNo: args.No}
		return "", true
	case agent.ProposalRuns:
		t.lastProposal(ctx)
		return t.apply(ctx, args.No), false
	case agent.ProposalRefused:
	}
	l.failure = agent.FailGateRefused
	return "", false
}

func (t callTool) apply(ctx context.Context, no int) string {
	var res callResult
	if t.l.failure = t.do(ctx, ApplyActivity, &res, no); t.l.failure == "" {
		t.l.failure = res.Failure
	}
	return res.Content
}

// do is loop.do on the coroutine that ADK runs the call on.
func (t callTool) do(ctx context.Context, name string, out any, args ...any) agent.Failure {
	wctx, ok := googleadk.WorkflowContext(ctx)
	if !ok || workflow.ExecuteActivity(wctx, name, args...).Get(wctx, out) != nil {
		return agent.FailUnavailable
	}
	return ""
}

// lastProposal ends the run after this call if the agent may propose nothing
// more: the model isn't asked again (ADR-012-A3 P5).
func (t callTool) lastProposal(ctx adkagent.Context) {
	if len(t.l.proposals()) >= t.l.setup.MaxProposals {
		ctx.Actions().SkipSummarization = true
	}
}

// first reports whether the call is the first proposal of its reply. Any other
// isn't stored and doesn't count (ADR-012-A3 P6).
func (l *loop) first(id string) bool {
	for _, reply := range l.proposals() {
		if slices.Contains(reply, id) {
			return reply[0] == id
		}
	}
	return false
}

// proposals are the ids of the proposing calls, reply by reply. They come from
// the session's events, never from a variable of the workflow.
func (l *loop) proposals() (out [][]string) {
	got, err := l.svc.Get(l.adk, &session.GetRequest{AppName: appName, UserID: userName, SessionID: sessionName})
	if err != nil {
		return nil // no call is the first then, so nothing is proposed
	}
	for ev := range got.Session.Events().All() {
		if ev.Content == nil {
			continue
		}
		var ids []string
		for _, p := range ev.Content.Parts {
			if p != nil && p.FunctionCall != nil && strings.HasPrefix(p.FunctionCall.Name, agent.ProposePrefix) && slices.Contains(l.setup.Tools, p.FunctionCall.Name) {
				ids = append(ids, p.FunctionCall.ID)
			}
		}
		if ids != nil {
			out = append(out, ids)
		}
	}
	return out
}
