// The sample-data RunClient: held in memory, nothing stored in the browser (ADR-013 D3, D5). The runs are those of
// the Stitch screens (TICK-1655). Replaced by the real client in the second PR of TICK-1947; delete this file then.
import { RunError, type Run, type RunClient, type RunDetail, type RunShape, type RunStep } from "~/runs/client"

export interface MockRunOptions {
  /** Milliseconds to wait before each answer (default 0). */
  delayMs?: number
  /** What the card's list holds; default: the runs of "Several runs, tenant admin". */
  list?: Run[]
  /** Runs per page of the list (default 50). */
  pageSize?: number
}

export interface MockRunClient extends RunClient {
  /** Test hook: the Idempotency-Key of each stop request, in order. */
  stopKeys: string[]
  /** Test hook: the Idempotency-Key of each retry request, in order. */
  retryKeys: string[]
  /** Test hook: a worker starts the new run of a retry. */
  begin(id: string): void
  /** Test hook: the next call of `method` fails with `error`. */
  fail(method: keyof RunClient, error: Error, times?: number): void
  /** Test hook: the run ends by itself, behind the page's back. */
  finish(id: string): void
}

const NETWORK = { key: "network_incident_escalation", name: "Network incident escalation", version: 4, current_version: 4 }
const PURCHASE = { key: "purchase_approval", name: "Purchase approval", version: 2, current_version: 2 }
const INCIDENT = { entity: "incident", id: "r-412", number: "INC-0412", title: "Laptop won't connect to office Wi-Fi" }

/** 40 characters and no spaces: the longest result key the card and the page heading have to hold. */
const LONG_RESULT = { key: "approved_with_conditions_by_the_finance1", label: null }

const at = (day: number, time: string) => `2026-12-${String(day).padStart(2, "0")}T${time}:00Z`

function step(key: string, label: string, type: string, status: RunStep["status"] = "done", over: Partial<RunStep> = {}): RunStep {
  return { key, label, type, status, at: at(8, "09:14"), exit: null, exit_label: null, waiting_until: null, ai_run_id: null, ...over }
}
const IS_NETWORK = step("is_network", "Is it a network incident?", "condition", "done", { exit: "then", exit_label: "If yes" })
const ASSIGN = step("assign", "Assign to the network team", "update_record", "done", { exit: "next" })
const WAIT = step("wait", "Wait two days", "timer", "current", { waiting_until: at(10, "09:14") })

function run(id: string, over: Partial<RunDetail> = {}): RunDetail {
  return {
    id,
    workflow: NETWORK,
    state: "waiting",
    result: null,
    record: INCIDENT,
    started_at: at(8, "09:14"),
    ended_at: null,
    started_by: "record.created",
    on_hold: false,
    can_stop: true,
    steps: [IS_NETWORK, ASSIGN, WAIT],
    earlier_steps_missing: false,
    further_steps_hidden: false,
    failure: null,
    retry: null,
    retry_of: null,
    retried_by: null,
    ...over,
  }
}

/** One run for each run-page screen, by the id in the address: /drafts/runs/{id}. */
export function sampleRuns(): RunDetail[] {
  const failed = { state: "failed", can_stop: false, ended_at: at(8, "09:15") } as const
  const failedAssign = step("assign", "Assign to the network team", "update_record", "failed", { at: at(8, "09:15") })
  return [
    run("waiting"),
    run("running", { state: "running", steps: [IS_NETWORK, ASSIGN, step("priority", "Set the priority", "update_record", "current")] }),
    run("failed", { ...failed, steps: [IS_NETWORK, failedAssign], failure: { code: "validation", step: "assign", exact: true } }),
    run("failed-after", { ...failed, steps: [IS_NETWORK], failure: { code: "step_invalid", step: "is_network", exact: false } }),
    run("failed-hidden", { ...failed, ended_at: null, steps: [IS_NETWORK], further_steps_hidden: true }),
    run("further-hidden", { state: "running", steps: [IS_NETWORK, ASSIGN], further_steps_hidden: true }),
    run("earlier-missing", { steps: [WAIT], earlier_steps_missing: true }),
    run("stopped", { state: "stopped", can_stop: false, ended_at: at(8, "15:42"), steps: [IS_NETWORK, ASSIGN, { ...WAIT, status: "stopped", waiting_until: null }] }),
    run("finished", {
      workflow: PURCHASE,
      state: "finished",
      result: { key: "approved", label: "Approved" },
      record: { entity: "request", id: "r-231", number: "REQ-0231", title: "New laptop for design team" },
      can_stop: false,
      ended_at: at(9, "11:30"),
      steps: [
        step("cost", "Is the cost over £1,000?", "condition", "done", { exit: "then", exit_label: "If yes" }),
        step("decision", "Wait for the manager's decision", "wait_signal", "done", { at: at(9, "11:30"), exit: "next", exit_label: "Next" }),
        step("approved", "Approved", "end", "done", { at: at(9, "11:30") }),
      ],
    }),
    run("long-result", { workflow: PURCHASE, state: "finished", result: LONG_RESULT, can_stop: false, ended_at: at(9, "11:30"), steps: [step("approved", "Approved", "end", "done", { at: at(9, "11:30") })] }),
    run("needs-attention", { state: "needs_attention", steps: [IS_NETWORK, ASSIGN, step("priority", "Set the priority", "update_record", "current")] }),
    run("on-hold", { on_hold: true }),
    run("auditor", { can_stop: false }),
    run("retryable", { ...failed, steps: [IS_NETWORK, failedAssign], failure: { code: "validation", step: "assign", exact: true }, retry: { allowed: true, reason: null } }),
    run("retried", { ...failed, steps: [IS_NETWORK, failedAssign], failure: { code: "validation", step: "assign", exact: true }, retry: { allowed: false, reason: "already_retried" }, retried_by: { id: "retry", started_at: at(8, "10:20") } }),
    run("retry", { state: "running", started_at: at(8, "10:20"), started_by: "retry", retry_of: { id: "retried", started_at: at(8, "09:14") }, steps: [step("assign", "Assign to the network team", "update_record", "current", { at: at(8, "10:20") })] }),
    run("unknown-retry", { state: "unknown", started_at: at(8, "10:20"), started_by: "retry", retry_of: { id: "retried", started_at: at(8, "09:14") }, steps: [] }),
    run("ended", { state: "ended", can_stop: false, ended_at: at(8, "10:00"), steps: [IS_NETWORK, ASSIGN] }),
  ]
}

const update = (key: string, next: string) => ({ key, type: "update_record", next, set: {} })
const end = (key: string) => ({ key, type: "end" })

/** The versions the sample runs follow, for the diagram. */
const SHAPES: Record<string, RunShape> = {
  [NETWORK.key]: {
    body: {
      format: "nava.workflow/v1",
      trigger: { on: "record.created", entity: "incident" },
      start: "is_network",
      steps: [
        { key: "is_network", type: "condition", then: "assign", else: "no_escalation" },
        update("assign", "wait"),
        { key: "wait", type: "timer", next: "escalate" },
        update("escalate", "escalated"),
        end("escalated"),
        end("no_escalation"),
        update("priority", "no_escalation"),
      ],
    },
    labels: {
      is_network: "Is it a network incident?",
      assign: "Assign to the network team",
      wait: "Wait two days",
      escalate: "Escalate to the duty manager",
      escalated: "Escalated",
      no_escalation: "No escalation needed",
      priority: "Set the priority",
    },
  },
  [PURCHASE.key]: {
    body: {
      format: "nava.workflow/v1",
      trigger: { on: "record.created", entity: "request" },
      start: "cost",
      steps: [{ key: "cost", type: "condition", then: "decision", else: "approved" }, { key: "decision", type: "wait_signal", next: "approved", on_timeout: "rejected" }, end("approved"), end("rejected")],
    },
    labels: { cost: "Is the cost over £1,000?", decision: "Wait for the manager's decision", approved: "Approved", rejected: "Rejected" },
  },
}

const listed = (id: string, over: Partial<Run> = {}): Run => ({
  id,
  workflow: { key: NETWORK.key, name: NETWORK.name },
  state: "running",
  result: null,
  can_open: true,
  retry_of: null,
  started_at: at(8, "09:14"),
  ...over,
})

/** The card states of Stitch `Card states`, and the two ticket screens. */
export const CARD_SAMPLES = {
  empty: [],
  running: [listed("running", { can_open: false })],
  waiting: [listed("waiting", { state: "waiting", can_open: false })],
  finished: [listed("finished", { workflow: PURCHASE, state: "finished", can_open: false })],
  result: [listed("finished", { workflow: PURCHASE, state: "finished", result: { key: "approved", label: "Approved" }, can_open: false })],
  failedStaff: [listed("failed", { state: "failed", can_open: false })],
  failedAdmin: [listed("failed", { state: "failed" })],
  stopped: [listed("stopped", { state: "stopped", can_open: false })],
  unknown: [listed("waiting", { state: "unknown", can_open: false })],
  attention: [listed("needs-attention", { state: "needs_attention" })],
  ended: [listed("ended", { state: "ended", can_open: false })],
  long: [listed("running", { workflow: { key: "access_review", name: "Quarterly access review for contractors and partner accounts" }, can_open: false })],
  longResult: [listed("long-result", { workflow: PURCHASE, state: "finished", result: LONG_RESULT })],
  several: [listed("running"), listed("finished", { workflow: PURCHASE, state: "finished", result: { key: "approved", label: "Approved" } })],
} satisfies Record<string, Run[]>

export function createMockRunClient(opts: MockRunOptions = {}): MockRunClient {
  const runs = new Map(sampleRuns().map((r) => [r.id, r]))
  const list = opts.list ?? CARD_SAMPLES.several
  const failures = new Map<keyof RunClient, { error: Error; times: number }>()
  /** The answer each key got, so a repeat gets the same one. */
  const stopped = new Map<string, RunDetail>()
  const stopKeys: string[] = []
  const retryKeys: string[] = []
  const retries = new Map<string, RunDetail>()
  const wait = async (method: keyof RunClient) => {
    if (opts.delayMs) await new Promise<void>((r) => setTimeout(r, opts.delayMs))
    const failure = failures.get(method)
    if (!failure) return
    if (--failure.times <= 0) failures.delete(method)
    throw failure.error
  }
  const find = (id: string) => {
    const r = runs.get(id)
    if (!r) throw new RunError(404, "not_found")
    return r
  }
  const close = (r: RunDetail, state: "stopped" | "finished", status: RunStep["status"]): RunDetail => ({
    ...r,
    state,
    can_stop: false,
    on_hold: false,
    ended_at: at(8, "15:42"),
    steps: r.steps.map((s) => (s.status === "current" ? { ...s, status, waiting_until: null } : s)),
  })
  return {
    stopKeys,
    retryKeys,
    begin: (id) => {
      const r = find(id)
      runs.set(id, { ...r, state: "running", steps: [step("assign", "Assign to the network team", "update_record", "current", { at: r.started_at })] })
    },
    async retryRun(id, key) {
      retryKeys.push(key)
      await wait("retryRun")
      const known = retries.get(key)
      if (known) return structuredClone(known)
      const failed = find(id)
      if (!failed.retry?.allowed) throw new RunError(409, failed.retry?.reason === "already_retried" ? "already_retried" : "not_retryable")
      const started_at = at(8, "10:20")
      const next: RunDetail = { ...failed, id: `${id}-retry`, state: "unknown", started_at, ended_at: null, started_by: "retry", can_stop: true, steps: [], failure: null, retry: null, retry_of: { id, started_at: failed.started_at }, retried_by: null }
      runs.set(next.id, next)
      runs.set(id, { ...failed, retry: { allowed: false, reason: "already_retried" }, retried_by: { id: next.id, started_at } })
      retries.set(key, next)
      return structuredClone(next)
    },
    fail: (method, error, times = 1) => void failures.set(method, { error, times }),
    finish: (id) => void runs.set(id, close(find(id), "finished", "done")),
    async listRuns(_entity, _id, cursor) {
      await wait("listRuns")
      const from = Number(cursor ?? 0)
      const to = from + (opts.pageSize ?? 50)
      return { items: structuredClone(list.slice(from, to)), ...(to < list.length ? { next_cursor: String(to) } : {}) }
    },
    async getShape(key) {
      await wait("getShape")
      const shape = SHAPES[key]
      if (!shape) throw new RunError(404, "not_found")
      return structuredClone(shape)
    },
    async getRun(id) {
      await wait("getRun")
      return structuredClone(find(id))
    },
    async stopRun(id, key) {
      stopKeys.push(key)
      await wait("stopRun")
      const done = stopped.get(key)
      if (done) return structuredClone(done)
      const r = find(id)
      // An ended run has no ended_at only when it is hidden, so the state says whether it is closed.
      if (["finished", "failed", "stopped", "ended"].includes(r.state)) throw new RunError(409, "run_closed")
      if (!r.can_stop) throw new RunError(403, "forbidden")
      const after = close(r, "stopped", "stopped")
      runs.set(id, after)
      stopped.set(key, after)
      return structuredClone(after)
    },
  }
}
