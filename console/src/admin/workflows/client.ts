// What the workflow builder asks of the API (ADR-024, RFC-050 section 5). The pages depend on this interface only;
// ./api.ts implements it over @nava/sdk, and the component tests over sample data.
export interface RecordField {
  key: string
  label: string
  /** What a value of the field looks like. A team picker and a yes/no are a "choice". The last three can't be edited:
   * a form never offers them, and shows what the draft already holds. A "person" is one because the API lists no
   * users, a "value" is another id, a list or an object, and a "hidden" one is a secret field, never shown. */
  kind: "text" | "number" | "choice" | "person" | "value" | "hidden"
  /** The values of a choice; a number is written into the body as a number. */
  options?: Array<{ value: string | number | boolean; label: string }>
  /** A plain text that takes an empty value, so a step that sets it blank clears the field. */
  clears?: boolean
}

/** A field whose value a form shows and keeps, and never edits. */
export const isKept = (field: RecordField): field is RecordField & { kind: "person" | "value" | "hidden" } =>
  field.kind === "person" || field.kind === "value" || field.kind === "hidden"

export interface Control {
  control: string
  /** A JSON pointer into the step; inside `items`, into the item. */
  path: string
  label: string
  help?: string
  required?: boolean
  options?: Array<{ value: string; label: string }>
  field_path?: string
  many_if?: { path: string; equals: string }
  item_label?: string
  add_label?: string
  min?: number
  max?: number
  min_seconds?: number
  max_seconds?: number
  pattern?: string
  items?: Control[]
}

export interface StepType {
  type: string
  label: string
  description: string
  schema?: unknown
  defaults: Record<string, unknown>
  ways_out: Array<{ path: string; exit: string; label: string; required: boolean }>
  form: Control[]
  /** A step that has one of these pointers is shown read-only and kept as it is. */
  read_only_if: string[]
}

export interface Person {
  id: string
  display_name: string
}

export interface Problem {
  /** The step's key, or null when the problem is not at a step. */
  step: string | null
  pointer: string
  code: string
}

export interface CheckResult {
  problems: Problem[]
  warnings: Problem[]
  date_trigger: { already_due: { count: number; capped: boolean } | null; included: boolean } | null
  base_version: number
  current_version: number
  open_runs: Array<{ version: number; count: number }>
  open_runs_capped: boolean
}

/** A refusal of the API, as its problem document says it. Any other failure means no clear answer. */
export class WorkflowError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    readonly detail: {
      /** 412: who changed the draft, and when. */
      updated_by?: Person
      updated_at?: string
      /** 409 version_changed. */
      current_version?: number
      published_by?: Person | null
      published_at?: string
      /** 422 workflow_definition_invalid. */
      problems?: Problem[]
      /** 422 config_secret_in_content: the place, never shown. `/steps/1` is the second step of the list. */
      pointer?: string
    } = {},
  ) {
    super(code)
    this.name = "WorkflowError"
  }
}

export interface RecordType {
  key: string
  label: string
  fields: RecordField[]
  /** The date fields a `date.due` trigger can name. */
  date_fields?: Array<{ key: string; label: string }>
}

export interface WorkflowSummary {
  key: string
  name: string
  /** The live version's start, else the draft's; null when the draft does not say. `offset` is a date start's days
   * before (`-P30D`) or after (`P7D`) the date. */
  trigger: { on: string; entity: string; field?: string; offset?: string } | null
  /** False when switched off. */
  enabled: boolean
  has_draft: boolean
  /** The live version, or null when it was never published. */
  published: { version: number; at: string } | null
  /** Null for a workflow with only a draft; "capped" when the server did not count them all. */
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
  /** JSON text, kept as the server wrote it. */
  layout?: string
  /** The published version the draft started from; 0 when never published. */
  base_version: number
}

/** `signal` stops further requests of a read when the page is left. */
export interface Stop {
  signal?: AbortSignal
}

export interface WorkflowClient {
  whoami(opts?: Stop): Promise<{ admin: boolean; time_zone: string }>
  list(opts?: Stop): Promise<WorkflowSummary[]>
  /** `signal` stops further requests when the page is left; `recent` takes what another page has just read. */
  recordTypes(opts?: Stop & { recent?: boolean }): Promise<RecordType[]>
  /** `GET /workflow-step-types`: what the "Add a step" menu lists and what the step forms are drawn from. */
  stepTypes(opts?: Stop): Promise<StepType[]>
  /** The draft and its ETag. Without a saved draft: the live version as the start of one, with `etag` null. */
  draft(key: string, opts?: Stop): Promise<{ draft: WorkflowDraft; etag: string | null }>
  /** `PUT` with `If-Match`, or with `If-None-Match: *` for a null `etag`; 412 when someone else changed the draft. */
  saveDraft(key: string, draft: WorkflowDraft, etag: string | null): Promise<{ etag: string; saved_at: string }>
  createDraft(req: { name: string; entity: string; on: string; field?: string }): Promise<{ key: string }>
  /** The list holds no ETag, so the client reads the draft's first. */
  discardDraft(key: string): Promise<void>
  /** `POST …/draft:check`, which writes nothing. */
  checkDraft(key: string): Promise<CheckResult>
  /** `POST …/draft:publish`. The same `idempotencyKey` publishes once. */
  publishDraft(key: string, req: { etag: string; idempotencyKey: string; include_already_due: boolean }): Promise<{ version: number }>
  setEnabled(key: string, enabled: boolean): Promise<void>
}
