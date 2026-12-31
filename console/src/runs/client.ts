// What the Workflows card and the run page ask for (ADR-024 D8). The screens depend on RunClient only:
// createRunClient answers it through @nava/sdk, and the drafts build has a sample-data version.
//
// Whatever is hidden from the reader is simply not in an answer: nothing here lets a screen work out that
// something is missing, except `further_steps_hidden`.
import { rawMembers } from "~/admin/workflows/api"
import { readBody, type WorkflowBody } from "~/admin/workflows/model"
import { NavaProblem, type NavaClient, type RecordRun, type WorkflowRun, type WorkflowRunState, type WorkflowRunStep } from "@nava/sdk"

export type RunState = WorkflowRunState
export type RunStep = WorkflowRunStep

// TODO(TODO-TICK-1970-01): the retry fields and `:retry` follow "Contract" in TICK-1968 until the SDK is generated from it;
// then these types are the SDK's own. A server without them sends none, so no Retry is ever offered against it.
export type Run = RecordRun & { retry_of?: string | null; started_at?: string | null }
export interface RunPage {
  items: Run[]
  next_cursor?: string
}
/** Another run of the same retry chain. `started_at` is null once it was deleted. */
export interface RunLink {
  id: string
  started_at: string | null
}
export type RunDetail = Omit<WorkflowRun, "started_by"> & {
  started_by: WorkflowRun["started_by"] | "retry"
  retry?: { allowed: boolean; reason: string | null } | null
  retry_of?: RunLink | null
  retried_by?: RunLink | null
}
type RetryApi = { retry(id: string, opts: { idempotencyKey: string }): Promise<WorkflowRun> }

/** One published version of a workflow, as the diagram draws it. */
export interface RunShape {
  body: WorkflowBody
  labels: Record<string, string>
  /** The title of the date field that starts the workflow; only for a date trigger whose field has one. */
  dateLabel?: string
}

/** A refusal of the API, as its problem document says it. Any other failure means no clear answer. */
export class RunError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
  ) {
    super(code)
    this.name = "RunError"
  }
}

export interface RunClient {
  /** `GET /records/{entity}/{id}/runs`. 403 for the person who raised the ticket, 404 for a record that can't be read. */
  listRuns(entity: string, id: string, cursor?: string): Promise<RunPage>
  /** `GET /workflow-runs/{id}`. 404 for an unknown run, a hidden one, and staff who are neither tenant admin nor auditor. */
  getRun(id: string): Promise<RunDetail>
  /** `POST /workflow-runs/{id}:stop` with an `Idempotency-Key`. 409 `run_closed` when the run had already ended. */
  stopRun(id: string, idempotencyKey: string): Promise<RunDetail>
  /** `POST /workflow-runs/{id}:retry` with an `Idempotency-Key`; answers the new run. 409 `already_retried`,
   * `workflow_off` or `not_retryable`. */
  retryRun(id: string, idempotencyKey: string): Promise<RunDetail>
  /** `GET /workflow-definitions/{key}/versions/{n}`. Tenant admins and auditors. */
  getShape(key: string, version: number): Promise<RunShape>
}

const answer = <T>(call: Promise<T>): Promise<T> =>
  call.catch((error: unknown) => {
    throw error instanceof NavaProblem ? new RunError(error.status, error.code) : error
  })

async function readShape(api: NavaClient, key: string, version: number): Promise<RunShape> {
  const raw = rawMembers((await api.workflows.version(key, version)).text)
  const body = readBody(raw.body!)
  const labels = ((raw.labels ? JSON.parse(raw.labels) : null) ?? {}) as Record<string, string>
  const { on, entity, field } = body.trigger
  if (on !== "date.due" || typeof field !== "string") return { body, labels }
  // Without the type the trigger still reads, with the field's key for its name.
  const schema = await api.entityTypes.get(entity).then(
    (type) => type.schema as { properties?: Record<string, { title?: unknown }> },
    () => undefined,
  )
  const title = schema?.properties?.[field]?.title
  return { body, labels, ...(typeof title === "string" && title !== "" ? { dateLabel: title } : {}) }
}

export function createRunClient(api: NavaClient): RunClient {
  return {
    listRuns: (entity, id, cursor) => answer(api.records.runs(entity, id, cursor === undefined ? {} : { cursor })),
    getRun: (id) => answer(api.workflowRuns.get(id)),
    stopRun: (id, idempotencyKey) => answer(api.workflowRuns.stop(id, { idempotencyKey })),
    retryRun: (id, idempotencyKey) => answer((api.workflowRuns as unknown as RetryApi).retry(id, { idempotencyKey })),
    getShape: (key, version) => answer(readShape(api, key, version)),
  }
}
