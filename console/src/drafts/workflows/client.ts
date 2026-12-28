// The swap contract for the workflow builder (TICK-1880, S87): the pages depend on this interface only, and
// ./mock.ts implements it over sample data. The operations are those of ADR-024 and RFC-050 section 5, none of
// which is in api/openapi.yaml yet. S90 (TICK-1678) adds them; then P24-16 writes the real client and deletes
// the mock, and the pages do not change. Step forms (P24-10) are deliberately absent: their shape is not fixed.
export interface RecordType {
  key: string
  label: string
  /** The date fields a `date.due` trigger can name. */
  date_fields?: Array<{ key: string; label: string }>
}

export interface WorkflowSummary {
  key: string
  name: string
  trigger: { on: string; entity: string; field?: string }
  /** False when switched off. */
  enabled: boolean
  has_draft: boolean
  /** The live version, or null when it was never published. */
  published: { version: number; at: string } | null
  /** Null for a workflow that never ran; "capped" when the server did not count them all. */
  failed_runs: number | "capped" | null
}

/** The draft of one workflow: the body the engine runs, and the names stored beside it (ADR-024 D1). */
export interface WorkflowDraft {
  /** The body as JSON text, read and written only with readBody and writeBody of ./model: a client that parsed it
   * itself would round its long numbers. The real client takes it from the response text, not from `res.json()`. */
  body: string
  name: string
  labels: Record<string, string>
  result_labels?: Record<string, string>
  layout?: unknown
  /** The published version the draft started from; 0 when never published. */
  base_version: number
}

export interface WorkflowClient {
  whoami(): Promise<{ admin: boolean; time_zone: string }>
  list(): Promise<WorkflowSummary[]>
  recordTypes(): Promise<RecordType[]>
  /** `GET /workflow-step-types`, the type keys only: what the "Add a step" menu lists. */
  stepTypes(): Promise<string[]>
  draft(key: string): Promise<WorkflowDraft>
  saveDraft(key: string, draft: WorkflowDraft): Promise<{ saved_at: string }>
  createDraft(req: { name: string; entity: string; on: string; field?: string }): Promise<{ key: string }>
  discardDraft(key: string): Promise<void>
  setEnabled(key: string, enabled: boolean): Promise<void>
}
