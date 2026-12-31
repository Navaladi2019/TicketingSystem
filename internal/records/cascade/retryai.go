package cascade

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	// passedSQL reads the copy that the failed run got at its own retry, the
	// steps of its version, and the steps its walks came from: those it passed.
	passedSQL = `SELECT r.ai_applied, v.body::text, v.step_ids,
    ARRAY(SELECT DISTINCT l.from_step_id FROM workflow_walk_log l
          WHERE l.tenant_id = r.tenant_id AND l.run_id = r.outbox_id AND l.from_step_id IS NOT NULL)
FROM workflow_ref r
LEFT JOIN workflow_definition_versions v ON v.tenant_id = r.tenant_id AND v.id = r.definition_version_id
WHERE r.tenant_id = $1 AND r.outbox_id = $2 AND r.kind = '` + interpreterKind + `'`
	// agentRunsSQL goes by run_key, which has an index and is unique: a step has
	// at most one agent run in a run.
	agentRunsSQL = `SELECT run_key, applied_count FROM agent_run WHERE tenant_id = $1 AND run_key = ANY($2::text[])`
)

// isAIStep reports whether a step of this type starts an agent run (ADR-012 D1).
// The parser doesn't know the types yet (TICK-1354).
func isAIStep(stepType string) bool {
	switch stepType {
	case "ai_classify", "ai_decide", "ai_draft", "agent":
		return true
	}
	return false
}

// aiSteps is what a retry needs to know of the AI steps of the run it retries
// (ADR-012-A3 P16).
type aiSteps struct {
	// atStart: the step the retry starts at has an agent run already.
	atStart bool
	// unknown: what an AI step did isn't known.
	unknown bool
	// applied is how many actions each AI step applied, by step id: of the
	// failed run's own agents, and otherwise what it copied at its own retry.
	applied map[uuid.UUID]int
}

// agentRunKey is agent_run.run_key of a step of an interpreter run:
// "wf:<the run's workflow id>:<step id>".
func agentRunKey(tenant, run, step uuid.UUID) string {
	return "wf:t:" + tenant.String() + ":" + interpreterKind + ":" + run.String() + ":" + step.String()
}

// readAISteps reads them for the failed run, whose retry starts at start.
func readAISteps(ctx context.Context, tx pgx.Tx, tenant, run, start uuid.UUID) (aiSteps, error) {
	var (
		copied, stepIDs []byte
		body            *string
		passed          []uuid.UUID
	)
	if err := tx.QueryRow(ctx, passedSQL, tenant, run).Scan(&copied, &body, &stepIDs, &passed); err != nil {
		return aiSteps{}, fmt.Errorf("cascade: read the failed run's steps: %w", err)
	}
	s := aiSteps{applied: map[uuid.UUID]int{}}
	if copied != nil {
		if err := json.Unmarshal(copied, &s.applied); err != nil {
			return aiSteps{}, fmt.Errorf("cascade: read ai_applied: %w", err)
		}
	}
	types, err := stepTypes(body, stepIDs)
	if err != nil {
		return aiSteps{}, err
	}

	steps := map[string]uuid.UUID{agentRunKey(tenant, run, start): start}
	for _, id := range slices.Concat(passed, slices.Collect(maps.Keys(types))) {
		steps[agentRunKey(tenant, run, id)] = id
	}
	rows, err := tx.Query(ctx, agentRunsSQL, tenant, slices.Collect(maps.Keys(steps)))
	if err != nil {
		return aiSteps{}, fmt.Errorf("cascade: read the failed run's agents: %w", err)
	}
	var (
		key   string
		count *int
	)
	if _, err := pgx.ForEachRow(rows, []any{&key, &count}, func() error {
		s.atStart = s.atStart || steps[key] == start
		if count == nil {
			s.unknown = true
		} else {
			s.applied[steps[key]] = *count
		}
		return nil
	}); err != nil {
		return aiSteps{}, fmt.Errorf("cascade: read the failed run's agents: %w", err)
	}
	for _, id := range passed {
		if _, known := s.applied[id]; !known && isAIStep(types[id]) {
			s.unknown = true
		}
	}
	return s, nil
}

// stepTypes is the type of each step of a version, by step id; empty for a
// version that is gone, whose runs nobody can open.
func stepTypes(body *string, stepIDs []byte) (map[uuid.UUID]string, error) {
	types := map[uuid.UUID]string{}
	if body == nil {
		return types, nil
	}
	var (
		ids map[string]uuid.UUID
		doc struct {
			Steps []struct {
				Key  string `json:"key"`
				Type string `json:"type"`
			} `json:"steps"`
		}
	)
	if err := json.Unmarshal(stepIDs, &ids); err != nil {
		return nil, fmt.Errorf("cascade: read step_ids: %w", err)
	}
	if err := json.Unmarshal([]byte(*body), &doc); err != nil {
		return nil, fmt.Errorf("cascade: read the steps of the version: %w", err)
	}
	for _, s := range doc.Steps {
		if id, ok := ids[s.Key]; ok {
			types[id] = s.Type
		}
	}
	return types, nil
}
