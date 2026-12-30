// What the Workflows card and the run page ask for (ADR-024 D8). The screens depend on RunClient only:
// createRunClient answers it through @nava/sdk, and the drafts build has a sample-data version.
//
// Whatever is hidden from the reader is simply not in an answer: nothing here lets a screen work out that
// something is missing, except `further_steps_hidden`.
import { NavaProblem, type NavaClient, type RecordRun, type RecordRunList, type WorkflowRun, type WorkflowRunState, type WorkflowRunStep } from "@nava/sdk"

export type RunState = WorkflowRunState
export type Run = RecordRun
export type RunPage = RecordRunList
export type RunStep = WorkflowRunStep
export type RunDetail = WorkflowRun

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
}

const answer = <T>(call: Promise<T>): Promise<T> =>
  call.catch((error: unknown) => {
    throw error instanceof NavaProblem ? new RunError(error.status, error.code) : error
  })

export function createRunClient(api: NavaClient): RunClient {
  return {
    listRuns: (entity, id, cursor) => answer(api.records.runs(entity, id, cursor === undefined ? {} : { cursor })),
    getRun: (id) => answer(api.workflowRuns.get(id)),
    stopRun: (id, idempotencyKey) => answer(api.workflowRuns.stop(id, { idempotencyKey })),
  }
}
