// Draft 2 types. They follow ADR-012 / RFC-030 (D1 step fields, D8 autonomy, D18 gates, D22 approval shows the
// full action payload; `ai_suggestion` rows; `POST /api/v1/ai/suggestions/{id}:accept` and `:reject`).
// Where the RFC does not fix a name (the display labels, the run cost fields) it is marked "provisional" below
// and the draft does not depend on it being final.

export type Autonomy = "suggest" | "apply" | "act"
export type SuggestionStatus = "pending" | "accepted" | "rejected"

/** One field change the AI proposes. `field` is the entity-schema key; D22: the approver sees every one. */
export interface ProposedChange {
  field: string
  value: string
}

export interface AiSuggestion {
  id: string
  /** The `agent_run` that produced it. */
  run_id: string
  /** The workflow step, e.g. `underwriting_triage`. */
  step: string
  autonomy: Autonomy
  /** 0 to 1 (D18). */
  confidence: number
  /** The step's threshold, 0 to 1. A suggestion under it can be read but not accepted. */
  threshold: number
  model: string
  changes: ProposedChange[]
  /** An `ai_draft` text a person sends. Shown only; accepting does not send it. */
  drafted_note: string | null
  /** True when the run was evaluated with the field masks applied. */
  masks_applied: boolean
  turns: number
  status: SuggestionStatus
  decided_by: string | null
  decided_at: string | null
  /** The reject reason. */
  reason: string | null
}

export interface AiRun {
  id: string
  status: "succeeded" | "failed"
  turns: number
  // provisional: not fixed by the RFC.
  cost_usd: number
  tokens: number
  token_state: "expired" | "active"
  error: string | null
}

// provisional: the record the suggestion sits on; the workspace record view is S48's, not this draft's.
export interface RecordField {
  key: string
  label: string
  value: string | null
  /** A field the viewer may read but others may not. Shown with a lock. */
  restricted_to?: string
}

export interface HistoryEntry {
  id: string
  at: string
  actor: string
  text: string
}

export interface SuggestionView {
  number: string
  title: string
  version: number
  state: string
  ai_step: string
  fields: RecordField[]
  conversation: { id: string; author: string; role: string; internal: boolean; at: string; text: string }[]
  suggestion: AiSuggestion | null
  runs: AiRun[]
  history: HistoryEntry[]
}
