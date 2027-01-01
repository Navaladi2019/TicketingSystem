package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/trace"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/claimcheck"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/settings"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// Turns asks the model. Each exchange is one row of the turn log, and every
// limit of the step is checked here against the rows, so it holds however often
// the workflow continues as new.
type Turns struct {
	Runs
	Provider model.Provider
	Tools    Executor
}

// Question is what the workflow asks. It holds no text of the model's.
type Question struct {
	// No is agent_turn.turn_no, from 0.
	No int
	// Results answer the calls of the turn before, by the model's call id.
	Results map[string]string
	// Final asks for the answer in the agent's output schema, without tools.
	Final bool
}

// Reply is what the workflow learns: ids, names and enums.
type Reply struct {
	// Calls are in the model's order. None means that it answered.
	Calls   []CallRef
	Failure Failure
}

// CallRef names a tool call of the model. Its arguments stay in agent_turn.
type CallRef struct{ ID, Name string }

// The fixed messages of the host.
const (
	startMessage = "Do your task now."
	finalMessage = "Give your final answer now, in the required format."
)

// recordTimeout is for storing a turn whose activity has ended meanwhile: what
// the call cost must be counted.
const recordTimeout = 5 * time.Second

// Ask sends turn q.No and stores it, or returns the stored one. An error is
// worth another attempt. Everything that isn't is a Reply with a Failure.
func (t Turns) Ask(ctx context.Context, run RunRef, q Question) (Reply, error) {
	var tools []model.ToolSpec
	if !q.Final {
		var err error
		// Outside a transaction: it reads the database itself.
		if tools, err = t.Tools.Tools(ctx, run); err != nil {
			return Reply{}, err
		}
	}
	a := asking{t: t, run: run, q: q}
	if err := t.tx(ctx, run.Tenant, func(tx pgx.Tx) error { return a.prepare(ctx, tx, tools) }); err != nil {
		return Reply{}, err
	}
	if a.reply != nil {
		return *a.reply, nil
	}
	began := time.Now()
	resp, callErr := t.Provider.Chat(ctx, a.req)
	a.latency = time.Since(began)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	if err := t.tx(ctx, run.Tenant, func(tx pgx.Tx) error { return a.record(ctx, tx, resp, callErr) }); err != nil {
		return Reply{}, err
	}
	switch {
	case a.closed:
		return Reply{}, workerguard.RunClosed()
	case a.reply == nil:
		return Reply{}, callErr
	}
	return *a.reply, nil
}

// asking is one attempt of one turn.
type asking struct {
	t   Turns
	run RunRef
	q   Question

	plan    plan
	turns   []turnContent // the stored ones
	added   []turnMessage
	req     model.ChatRequest
	latency time.Duration

	reply  *Reply // set when it is known
	closed bool   // the run ended during the call
}

// usage is agent_run.usage.
type usage struct {
	Attempts     int   `json:"attempts"`
	InputTokens  int64 `json:"input_tokens"`
	OutputTokens int64 `json:"output_tokens"`
	// Limit is what counts towards max_cost: the cost, or the most that an
	// attempt can have cost whose answer we never saw.
	Limit int64 `json:"limit_micros"`
	// Open is the most that the attempt under way can cost. It is still there
	// if that attempt's worker died.
	Open *int64 `json:"open_micros,omitempty"`
	// Unpriced: at least one attempt had no price, so the sum is unknown.
	Unpriced bool `json:"unpriced,omitempty"`
}

// plan is what a run works by, read again for every turn.
type plan struct {
	spec     Spec
	step     *def.Step
	adapter  string
	model    model.ModelRef
	gone     bool // the operator removed or moved the model
	usage    usage
	cost     *int64
	head     []byte
	offer    Offer
	stepID   uuid.UUID
	autonomy def.Autonomy
	config   uuid.UUID // the row of ai_model_config, with its version
	version  int
	// What the customer allows now, and where the run's own model is.
	optIn             bool
	residency, region string
}

// notAllowed is why the customer's settings forbid a call at this moment
// (ADR-012-E8), or "".
func (p *plan) notAllowed() Failure {
	switch {
	case !p.optIn:
		return FailNotOptedIn
	case p.residency != "" && p.residency != p.region:
		return FailNoModel
	}
	return ""
}

const (
	planSQL = `SELECT r.step_id, r.autonomy, r.usage, r.cost_micros, r.chain_head, coalesce(r.offered_actions, '{}'), coalesce(r.actions_left_out, false),
    v.spec, d.body::text, d.step_ids,
    m.id, m.version, m.adapter, m.base_url, m.model, m.installation_model, m.region, m.price_input_micros, m.price_output_micros,
    coalesce(s.opt_in, false), coalesce(s.residency, '')
FROM agent_run r
JOIN agent_version v ON v.tenant_id = r.tenant_id AND v.agent_key = r.agent_key AND v.version = r.agent_version
JOIN ai_model_config m ON m.tenant_id = r.tenant_id AND m.id = r.model_config_id AND m.version = r.model_config_version
LEFT JOIN workflow_definition_versions d ON d.tenant_id = r.tenant_id AND d.id = r.definition_version_id
LEFT JOIN tenant_ai_settings s ON s.tenant_id = r.tenant_id
WHERE r.tenant_id = $1 AND r.id = $2`

	turnsSQL = `SELECT content FROM agent_turn WHERE tenant_id = $1 AND run_id = $2 ORDER BY turn_no`

	saveUsageSQL = `UPDATE agent_run SET usage = $3, cost_micros = $4 WHERE tenant_id = $1 AND id = $2`

	insertTurnSQL = `INSERT INTO agent_turn (tenant_id, run_id, turn_no, role, content, content_hash, prev_hash, hash,
    tokens_in, tokens_out, latency_ms, cost_micros, reported, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, false, $13)`

	saveHeadSQL = `UPDATE agent_run SET chain_head = $3 WHERE tenant_id = $1 AND id = $2`
)

// errPlan: the run's definition, spec or model can't be used. Publish checks
// all three, so it isn't the customer's fault.
var errPlan = errors.New("agent: the run's definition can't be used")

// readPlan reads the plan of run. The caller holds the run's row if it changes
// the usage. Whether a call is allowed now is for the caller to check: a reply
// that was on its way is still stored and used.
func (r Runs) readPlan(ctx context.Context, tx pgx.Tx, run RunRef) (plan, error) {
	var (
		p                                 plan
		use, spec                         []byte
		autonomy                          string
		body, baseURL, name, inst, region *string
		ids                               map[string]uuid.UUID
		priceIn, priceOut                 *int64
	)
	switch err := tx.QueryRow(ctx, planSQL, run.Tenant, run.ID).Scan(&p.stepID, &autonomy, &use, &p.cost, &p.head, &p.offer.Actions, &p.offer.LeftOut,
		&spec, &body, &ids, &p.config, &p.version, &p.adapter, &baseURL, &name, &inst, &region, &priceIn, &priceOut, &p.optIn, &p.residency); {
	case errors.Is(err, pgx.ErrNoRows):
		return plan{}, workerguard.NoRow()
	case err != nil:
		return plan{}, fmt.Errorf("agent: read the run's plan: %w", withoutDetail(err))
	}
	p.autonomy, p.region = def.Autonomy(autonomy), deref(region)
	if err := json.Unmarshal(use, &p.usage); err != nil {
		return plan{}, errors.New("agent: the run's usage can't be read")
	}
	var err error
	if p.spec, err = ParseSpec(spec); err != nil || body == nil {
		return plan{}, errPlan
	}
	d, err := def.Parse([]byte(*body))
	if err != nil {
		return plan{}, errPlan
	}
	for i := range d.Steps {
		if s := &d.Steps[i]; ids[s.Key] == p.stepID && s.Type.AI() {
			p.step = s
		}
	}
	if p.step == nil {
		return plan{}, errPlan
	}
	if inst != nil {
		if p.model, err = r.Models.Model(*inst, p.region); errors.Is(err, settings.ErrInstallationModel) {
			p.gone = true
		} else if err != nil {
			return plan{}, err
		}
		return p, nil
	}
	p.model = model.ModelRef{Origin: model.OriginTenant, BaseURL: deref(baseURL), Name: deref(name)}
	if priceIn != nil && priceOut != nil {
		p.model.Price = &model.Price{Input: *priceIn, Output: *priceOut}
	}
	return p, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (a *asking) fail(f Failure) { a.reply = &Reply{Failure: f} }

// prepare builds the request and reserves what it can cost, or sets the reply.
func (a *asking) prepare(ctx context.Context, tx pgx.Tx, tools []model.ToolSpec) error {
	if err := lockRun(ctx, tx, a.run); err != nil {
		return err
	}
	var err error
	if a.turns, err = readTurns(ctx, tx, a.run); err != nil {
		return err
	}
	if a.q.No < len(a.turns) {
		a.reply = a.turns[a.q.No].reply()
		return nil
	}
	if a.q.No > len(a.turns) {
		return errors.New("agent: a turn is missing")
	}
	if a.plan, err = a.t.readPlan(ctx, tx, a.run); errors.Is(err, errPlan) {
		a.fail(FailBadDefinition)
		return nil
	} else if err != nil {
		return err
	}
	// On the activity's span, which the tracing interceptor started.
	trace.SpanFromContext(ctx).SetAttributes(
		telemetry.ModelConfigIDKey.String(a.plan.config.String()), telemetry.ModelConfigVersionKey.Int(a.plan.version))
	u := &a.plan.usage
	if u.Open != nil { // the attempt before died, and may have cost all of it
		u.Attempts++
		u.Limit += *u.Open
		u.Open = nil
		a.plan.unknownCost()
	}
	if f := a.build(tools); f != "" {
		a.fail(f)
	} else if p := a.req.Model.Price; p != nil {
		u.Open = new(p.Cost(int64(a.req.EstimateInputTokens()), int64(a.req.MaxOutputTokens)))
	} else {
		u.Open = new(int64)
	}
	return a.saveUsage(ctx, tx)
}

// unknownCost: what the run cost can't be said any more.
func (p *plan) unknownCost() { p.usage.Unpriced, p.cost = true, nil }

func (a *asking) saveUsage(ctx context.Context, tx pgx.Tx) error {
	raw, err := json.Marshal(a.plan.usage)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, saveUsageSQL, a.run.Tenant, a.run.ID, json.RawMessage(raw), a.plan.cost); err != nil {
		return fmt.Errorf("agent: store the usage: %w", err)
	}
	return nil
}

// build makes the request, and checks every limit that can be checked before it
// is sent.
func (a *asking) build(tools []model.ToolSpec) Failure {
	p, limits := &a.plan, a.plan.step.Limits()
	if f := p.notAllowed(); f != "" {
		return f
	}
	switch {
	case a.q.No >= limits.Turns:
		return FailMaxTurns
	case p.gone:
		return FailModelGone
	case p.model.Price == nil && limits.Cost != nil:
		return FailUnknownPrice
	}
	a.addMessages()
	a.req = model.ChatRequest{Model: p.model, MaxOutputTokens: limits.OutputTokens}
	for _, t := range a.turns {
		for _, m := range t.Messages {
			a.req.Messages = append(a.req.Messages, m.message())
		}
		if t.Reply != nil {
			a.req.Messages = append(a.req.Messages, t.Reply.message())
		}
	}
	for _, m := range a.added {
		a.req.Messages = append(a.req.Messages, m.message())
	}
	// Never both in one request: a model then repeats its calls (TICK-1342).
	if a.q.Final || len(tools) == 0 {
		a.req.OutputSchema = p.spec.OutputSchema
	} else {
		a.req.Tools = tools
	}
	estimate := a.req.EstimateInputTokens()
	switch {
	case estimate > limits.InputTokens:
		return FailMaxInputTokens
	case limits.Cost != nil && p.usage.Limit+p.model.Price.Cost(int64(estimate), 0) > *limits.Cost:
		return FailMaxCost
	}
	return ""
}

// addMessages sets what this turn adds: the task, or the results of the calls
// before in the model's order.
func (a *asking) addMessages() {
	if a.q.No == 0 {
		a.added = []turnMessage{{Role: model.RoleSystem, Text: a.plan.spec.Prompt}, {Role: model.RoleUser, Text: startMessage}}
		return
	}
	if last := a.turns[len(a.turns)-1].Reply; last != nil {
		for _, c := range last.ToolCalls {
			a.added = append(a.added, turnMessage{Role: model.RoleTool, ToolCallID: c.ID, Text: a.q.Results[c.ID]})
		}
	}
	if a.q.Final {
		a.added = append(a.added, turnMessage{Role: model.RoleUser, Text: finalMessage})
	}
}

// record counts what the call cost and stores the turn, unless the call is
// worth another attempt.
func (a *asking) record(ctx context.Context, tx pgx.Tx, resp model.ChatResponse, callErr error) error {
	switch err := lockRun(ctx, tx, a.run); {
	case workerguard.IsRunClosed(err):
		a.closed = true
	case err != nil:
		return err
	}
	// Again, because the row wasn't locked during the call.
	turns, err := readTurns(ctx, tx, a.run)
	if err != nil {
		return err
	}
	current, err := a.t.readPlan(ctx, tx, a.run)
	if err != nil {
		return err
	}
	a.plan.usage, a.plan.cost, a.plan.head = current.usage, current.cost, current.head
	a.count(resp.Usage, callErr)
	if err := a.saveUsage(ctx, tx); err != nil {
		return err
	}
	if a.closed {
		return nil // an ended run writes nothing more, but what it cost counts
	}
	if a.q.No < len(turns) { // another attempt was faster
		a.reply = turns[a.q.No].reply()
		return nil
	}
	pe, failed := errors.AsType[*model.ProviderError](callErr)
	if callErr != nil && (!failed || pe.Retryable()) {
		return nil
	}
	content, err := a.content(resp, pe)
	if err != nil {
		return err
	}
	raw, err := content.storable()
	if err != nil {
		content.Reply, content.Failure = nil, FailSchema
		if raw, err = content.storable(); err != nil {
			return err
		}
	}
	a.reply = content.reply()
	return a.insertTurn(ctx, tx, raw, resp.Usage)
}

// count adds one attempt to the usage.
func (a *asking) count(got model.Usage, callErr error) {
	u := &a.plan.usage
	u.Open = nil
	u.Attempts++
	u.InputTokens += got.InputTokens
	u.OutputTokens += got.OutputTokens
	price := a.req.Model.Price
	if price == nil || got.CostMicros == nil {
		a.plan.unknownCost()
		return
	}
	if !u.Unpriced {
		sum := *got.CostMicros
		if a.plan.cost != nil {
			sum += *a.plan.cost
		}
		a.plan.cost = &sum
	}
	limit := *got.CostMicros
	// The provider may bill an answer that never reached us (TICK-1349).
	if pe, ok := errors.AsType[*model.ProviderError](callErr); ok && (pe.Code == model.CodeTimeout || pe.Code == model.CodeUpstream) {
		limit = max(limit, price.Cost(int64(a.req.EstimateInputTokens()), int64(a.req.MaxOutputTokens)))
	}
	u.Limit += limit
}

// content is the turn as it is stored, with the reason if the run can't go on.
func (a *asking) content(resp model.ChatResponse, pe *model.ProviderError) (turnContent, error) {
	c := turnContent{Messages: a.added, Finish: resp.Finish}
	var err error
	if c.Source, err = sourceOf(a.plan.adapter, a.req.Model, resp); err != nil {
		return c, err
	}
	if pe != nil {
		c.Failure = FailModelRefused
		if pe.Code == model.CodeSchema {
			c.Failure = FailSchema
		}
		return c, nil
	}
	reply := fromMessage(resp.Message)
	c.Reply = &reply
	limits := a.plan.step.Limits()
	switch {
	case resp.Finish == model.FinishLength:
		c.Failure = FailLength
	case len(reply.ToolCalls) > 0 && len(a.req.Tools) == 0:
		c.Failure = FailSchema
	case len(reply.ToolCalls) == 0 && (reply.Text == "" || resp.Finish != model.FinishStop):
		c.Failure = FailNoAnswer
	case limits.Cost != nil && a.plan.usage.Limit > *limits.Cost:
		c.Failure = FailMaxCost
	default:
		c.Failure = checkCalls(append(slices.Clone(a.turns), c), limits.ToolCalls)
	}
	return c, nil
}

func (c turnContent) reply() *Reply {
	r := &Reply{Failure: c.Failure}
	if c.Failure == "" && c.Reply != nil {
		for _, call := range c.Reply.ToolCalls {
			r.Calls = append(r.Calls, CallRef{ID: call.ID, Name: call.Name})
		}
	}
	return r
}

func readTurns(ctx context.Context, tx pgx.Tx, run RunRef) ([]turnContent, error) {
	rows, err := tx.Query(ctx, turnsSQL, run.Tenant, run.ID)
	if err != nil {
		return nil, fmt.Errorf("agent: read the turns: %w", err)
	}
	raws, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
	if err != nil {
		return nil, fmt.Errorf("agent: read the turns: %w", err)
	}
	out := make([]turnContent, len(raws))
	for i, raw := range raws {
		if raw == nil || json.Unmarshal(raw, &out[i]) != nil {
			return nil, errors.New("agent: a stored turn can't be read")
		}
	}
	return out, nil
}

// insertTurn adds the turn to the chain. The caller holds the run's row and has
// seen that the turn isn't stored.
func (a *asking) insertTurn(ctx context.Context, tx pgx.Tx, content []byte, got model.Usage) error {
	key, err := claimcheck.ReadRunKey(ctx, tx, a.run)
	if err != nil {
		return err
	}
	// The hash holds created_at, so it is read before the insert (E6-3).
	var now time.Time
	if err := tx.QueryRow(ctx, "SELECT now()").Scan(&now); err != nil {
		return fmt.Errorf("agent: read the time: %w", err)
	}
	row := TurnRow{Tenant: a.run.Tenant, Run: a.run.ID, No: a.q.No, Role: string(model.RoleAssistant),
		TokensIn: int32Max(got.InputTokens), TokensOut: int32Max(got.OutputTokens), LatencyMS: int32Max(a.latency.Milliseconds()),
		CostMicros: got.CostMicros, CreatedAt: now}
	if row.ContentHash, err = ContentHash(key, row.No, content); err != nil {
		return err
	}
	var prev Hash
	copy(prev[:], a.plan.head)
	hash, err := row.Hash(prev)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, insertTurnSQL, row.Tenant, row.Run, row.No, row.Role, json.RawMessage(content), row.ContentHash[:], prev[:], hash[:],
		row.TokensIn, row.TokensOut, row.LatencyMS, row.CostMicros, row.CreatedAt); err != nil {
		return fmt.Errorf("agent: store the turn: %w", withoutDetail(err))
	}
	if _, err := tx.Exec(ctx, saveHeadSQL, row.Tenant, row.Run, hash[:]); err != nil {
		return fmt.Errorf("agent: store the chain's head: %w", err)
	}
	return nil
}

// int32Max fits n into a column of type int.
func int32Max(n int64) int64 { return min(n, math.MaxInt32) }
