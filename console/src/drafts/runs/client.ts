// The swap contract for the Workflows card and the run page (TICK-1947, S89): the screens depend on RunClient only,
// and ./mock.ts implements it over sample data. The shapes are those fixed on TICK-1947, which P24-05 (the read
// routes) and P24-06 (the stop route) build. The second PR writes the real client and deletes the mock.
//
// Whatever is hidden from the reader is simply not in an answer: nothing here lets a screen work out that
// something is missing, except `further_steps_hidden`.

export type RunState = "running" | "waiting" | "finished" | "failed" | "stopped" | "unknown" | "needs_attention" | "ended"

export interface Run {
  id: string
  /** Show the key when there is no name. */
  workflow: { key: string; name: string | null }
  state: RunState
  /** A hidden result is null, exactly like no result. */
  result: { key: string; label: string | null } | null
  /** This reader may open the run page. */
  can_open: boolean
}

export interface RunPage {
  /** Newest first. */
  items: Run[]
  /** Absent on the last page. */
  next_cursor?: string
}

export interface RunStep {
  key: string
  label: string | null
  type: string
  status: "done" | "current" | "failed" | "stopped"
  at: string
  exit: string | null
  exit_label: string | null
  waiting_until: string | null
}

export interface RunDetail extends Omit<Run, "can_open" | "workflow"> {
  workflow: { key: string; name: string | null; version: number; current_version: number }
  record: { entity: string; id: string; number: string; title: string | null }
  started_at: string
  /** Null while the run is open, and when it is hidden. */
  ended_at: string | null
  started_by: "record.created" | "record.updated" | "date.due" | "workflow"
  on_hold: boolean
  can_stop: boolean
  steps: RunStep[]
  earlier_steps_missing: boolean
  further_steps_hidden: boolean
  failure: { code: string; step: string; exact: boolean } | null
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
}
