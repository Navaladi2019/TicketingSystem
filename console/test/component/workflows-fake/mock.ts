// A sample-data WorkflowClient for the component tests, held in memory. The workflows are those of the Stitch screens
// (TICK-1655).
import { WorkflowError, type Person, type RecordField, type RecordType, type WorkflowClient, type WorkflowDraft, type WorkflowSummary } from "~/admin/workflows/client"
import { FORMAT, MAX_STEPS, readBody, writeBody, type Step } from "~/admin/workflows/model"
import { checkBody } from "./mockCheck"
import { STEP_TYPES } from "./stepTypes"

export interface MockWorkflowOptions {
  /** Milliseconds to wait before each answer (default 0). */
  delayMs?: number
  /** False for an auditor (default true). */
  admin?: boolean
  empty?: boolean
  now?: () => Date
}

export interface MockWorkflowClient extends WorkflowClient {
  /** Test hook: what was last saved for a workflow. */
  saved(key: string): WorkflowDraft | undefined
  /** Test hook: the next call of `method` fails with `error`. */
  fail(method: keyof WorkflowClient, error: Error, times?: number): void
  /** Test hook: another administrator saves the draft, so the ETag held by the page is old. */
  touch(key: string, by: Person): void
  /** Test hook: another administrator publishes the next version. */
  publishElsewhere(key: string, by: Person): void
}

const TEAMS: RecordField["options"] = [
  { value: "network-operations", label: "Network Operations" },
  { value: "service-desk", label: "Service desk" },
]
const STATES: RecordField["options"] = ["new", "in_progress", "resolved", "closed"].map((value) => ({ value, label: value.replace("_", " ") }))
const state: RecordField = { key: "state", label: "State", kind: "choice", options: STATES }
const priority: RecordField = { key: "priority", label: "Priority", kind: "number" }
const team: RecordField = { key: "assignment_group", label: "Assignment team", kind: "choice", options: TEAMS }

const RECORD_TYPES: RecordType[] = [
  { key: "incident", label: "Incident", fields: [{ key: "category", label: "Category", kind: "text" }, priority, state, team] },
  { key: "request", label: "Request", fields: [state, priority, team, { key: "amount", label: "Amount", kind: "number" }] },
  { key: "change", label: "Change", fields: [{ key: "risk", label: "Risk", kind: "choice", options: ["low", "high", "critical"].map((value) => ({ value, label: value })) }, state, team] },
  { key: "contract", label: "Contract", date_fields: [{ key: "end_date", label: "end date" }], fields: [{ key: "end_date", label: "End date", kind: "text" }, team] },
  { key: "loan_review", label: "Loan review", fields: [state, team] },
]

const body = (entity: string, on: string, steps: Step[], field?: string, offset = "-P30D"): string =>
  writeBody({
    format: FORMAT,
    trigger: { on, entity, ...(field ? { field, offset } : {}) },
    start: steps[0]?.key ?? "",
    steps,
  })

const ESCALATION: WorkflowDraft = {
  name: "Network incident escalation",
  base_version: 4,
  body: body("incident", "record.created", [
    { key: "step_1", type: "condition", field: "/category", op: "eq", value: "network", then: "step_2", else: "step_6" },
    { key: "step_2", type: "update_record", set: { assignment_group: "network-operations" }, next: "step_3" },
    { key: "step_3", type: "timer", duration: "P2D", next: "step_4" },
    { key: "step_4", type: "update_record", set: { priority: 1 }, next: "step_5" },
    { key: "step_5", type: "end" },
    { key: "step_6", type: "end" },
  ]),
  labels: {
    step_1: "Is it a network incident?",
    step_2: "Assign to the network team",
    step_3: "Wait two days",
    step_4: "Escalate to the duty manager",
    step_5: "Escalated",
    step_6: "No escalation needed",
  },
}

const plain = (name: string, entity: string, on: string, version: number, field?: string): WorkflowDraft => ({
  name,
  base_version: version,
  body: body(entity, on, [{ key: "step_1", type: "end" }], field),
  labels: { step_1: "Done" },
})

/** Not in the list: the largest workflow there can be, to see the canvas draw it (SP-1). */
const LARGE = "sample_200_steps"
const large = (): Row => ({
  summary: { key: LARGE, enabled: true, published: null, failed_runs: null },
  live: null,
  rev: 1,
  draft: {
    name: "200 steps",
    base_version: 0,
    labels: {},
    body: body("request", "record.created", Array.from({ length: MAX_STEPS }, (_, i) => (i === MAX_STEPS - 1 ? { key: `step_${i + 1}`, type: "end" } : { key: `step_${i + 1}`, type: "timer", duration: "PT1S", next: `step_${i + 2}` }))),
  },
})

interface Row {
  summary: Omit<WorkflowSummary, "name" | "trigger" | "has_draft">
  /** What the published version holds, and the saved draft. */
  live: WorkflowDraft | null
  draft: WorkflowDraft | null
  /** Counts the saves of the draft; the ETag is made of it. */
  rev: number
  changed?: { by: Person; at: string }
  publisher?: { by: Person; at: string }
}

const YOU: Person = { id: "u1", display_name: "Priya Nair" }

function sample(): Row[] {
  const row = (key: string, content: WorkflowDraft, over: Partial<Row["summary"]>, hasDraft = false): Row => {
    const summary = { key, enabled: true, published: null, failed_runs: 0, ...over }
    return { summary, live: summary.published ? structuredClone(content) : null, draft: hasDraft || !summary.published ? structuredClone(content) : null, rev: 1 }
  }
  return [
    row("network_incident_escalation", ESCALATION, { published: { version: 4, at: "2026-12-02T16:05:00Z" }, failed_runs: 3 }, true),
    row("purchase_approval", plain("Purchase approval", "request", "record.created", 2), { published: { version: 2, at: "2026-11-18T10:00:00Z" } }),
    row("contract_renewal_reminder", plain("Contract renewal reminder", "contract", "date.due", 1, "end_date"), { enabled: false, published: { version: 1, at: "2026-10-04T10:00:00Z" } }),
    row("new_starter_checklist", { ...plain("New starter checklist", "request", "record.created", 0), body: body("request", "record.created", []), labels: {} }, { failed_runs: null }),
    row("loan_document_check", plain("Loan document check", "loan_review", "record.updated", 7), { published: { version: 7, at: "2026-11-30T10:00:00Z" }, failed_runs: "capped" }),
  ]
}

export function createMockWorkflowClient(opts: MockWorkflowOptions = {}): MockWorkflowClient {
  let rows = opts.empty ? [] : sample()
  const now = opts.now ?? (() => new Date())
  const saves = new Map<string, WorkflowDraft>()
  const failures = new Map<keyof WorkflowClient, { error: Error; times: number }>()
  const published = new Map<string, number>()
  const extra = new Map<string, Row>()
  /** The delay, then the failure a test asked for. */
  const wait = async (method: keyof WorkflowClient) => {
    if (opts.delayMs) await new Promise<void>((r) => setTimeout(r, opts.delayMs))
    const failure = failures.get(method)
    if (!failure) return
    if (--failure.times <= 0) failures.delete(method)
    throw failure.error
  }
  const find = (key: string) => {
    let r = rows.find((x) => x.summary.key === key) ?? extra.get(key)
    if (!r && key === LARGE) extra.set(key, (r = large()))
    if (!r) throw new WorkflowError(404, "not_found")
    return r
  }
  const etag = (r: Row) => `"${r.summary.key}:${r.rev}"`
  const changed = (r: Row) => new WorkflowError(412, "precondition_failed", r.changed ? { updated_by: r.changed.by, updated_at: r.changed.at } : {})
  const current = (r: Row) => r.summary.published?.version ?? 0
  const check = (r: Row) => {
    const read = readBody(r.draft!.body)
    return checkBody(read, RECORD_TYPES.find((t) => t.key === read.trigger.entity))
  }
  return {
    saved: (key) => saves.get(key),
    fail: (method, error, times = 1) => void failures.set(method, { error, times }),
    touch(key, by) {
      const r = find(key)
      r.draft = structuredClone(r.draft ?? r.live!)
      r.rev++
      r.changed = { by, at: now().toISOString() }
    },
    publishElsewhere(key, by) {
      const r = find(key)
      const at = now().toISOString()
      r.summary.published = { version: current(r) + 1, at }
      r.publisher = { by, at }
    },
    async whoami() {
      await wait("whoami")
      return { admin: opts.admin ?? true, time_zone: "Europe/London" }
    },
    async list() {
      await wait("list")
      // As the server will (TICK-1883): an auditor is told of no draft.
      const admin = opts.admin ?? true
      return rows.filter((r) => admin || r.live).map((r) => {
        const shown = (r.live ?? r.draft)!
        const { on, entity, field, offset } = readBody(shown.body).trigger as { on: string; entity: string; field?: string; offset?: string }
        // As the server: a date start it can't read is no trigger.
        const days = /^[+-]?P(0|[1-9][0-9]{0,3})D$/.exec(offset ?? "")?.[1]
        const trigger = on === "date.due" && !(Number(days ?? NaN) <= 3650) ? null : { on, entity, ...(field ? { field, offset } : {}) }
        return { ...r.summary, has_draft: admin && r.draft !== null, name: shown.name, trigger }
      })
    },
    async recordTypes() {
      await wait("recordTypes")
      return structuredClone(RECORD_TYPES)
    },
    async stepTypes() {
      await wait("stepTypes")
      // What publish accepts today. Action and Rules come with S82 (ADR-024 D4).
      return structuredClone(STEP_TYPES)
    },
    async draft(key) {
      await wait("draft")
      const r = find(key)
      return { draft: structuredClone((r.draft ?? r.live)!), etag: r.draft ? etag(r) : null }
    },
    async saveDraft(key, draft, ifMatch) {
      await wait("saveDraft")
      const r = find(key)
      if (!r.draft && ifMatch !== null) throw new WorkflowError(404, "not_found")
      if (ifMatch !== (r.draft ? etag(r) : null)) throw changed(r)
      r.draft = structuredClone(draft)
      r.rev++
      saves.set(key, structuredClone(draft))
      return { etag: etag(r), saved_at: now().toISOString() }
    },
    async createDraft({ name, entity, on, field }) {
      await wait("createDraft")
      const slug = name.toLowerCase().replace(/[^a-z0-9]+/g, "_").replace(/^_+|_+$/g, "").slice(0, 32) || "workflow"
      let key = slug
      for (let n = 2; rows.some((r) => r.summary.key === key); n++) key = `${slug}_${n}`
      rows.push({
        draft: { name, base_version: 0, body: body(entity, on, [], field, "P0D"), labels: {} },
        live: null,
        rev: 1,
        summary: { key, enabled: true, published: null, failed_runs: null },
      })
      return { key }
    },
    async discardDraft(key) {
      await wait("discardDraft")
      const r = find(key)
      // A never-published workflow is only its draft, so discarding it frees its key (ADR-024 D5).
      if (!r.live) rows = rows.filter((x) => x !== r)
      else r.draft = null
    },
    async checkDraft(key) {
      await wait("checkDraft")
      const r = find(key)
      if (!r.draft) throw new WorkflowError(404, "not_found")
      const due = readBody(r.draft.body).trigger.on === "date.due"
      return {
        problems: check(r),
        warnings: [],
        date_trigger: due ? { already_due: { count: 12, capped: false }, included: false } : null,
        base_version: r.draft.base_version,
        current_version: current(r),
        open_runs: key === "network_incident_escalation" ? [{ version: 4, count: 16 }, { version: 3, count: 2 }] : [],
        open_runs_capped: false,
      }
    },
    async publishDraft(key, req) {
      await wait("publishDraft")
      const done = published.get(req.idempotencyKey)
      if (done !== undefined) return { version: done }
      const r = find(key)
      if (!r.draft) throw new WorkflowError(404, "not_found")
      if (req.etag !== etag(r)) throw changed(r)
      const problems = check(r)
      if (problems.length > 0) throw new WorkflowError(422, "validation_failed", { problems })
      if (r.draft.base_version !== current(r)) {
        throw new WorkflowError(409, "version_changed", { current_version: current(r), published_by: r.publisher?.by ?? null, published_at: r.publisher?.at ?? "" })
      }
      const version = current(r) + 1
      const at = now().toISOString()
      r.live = { ...r.draft, base_version: version }
      r.draft = null
      r.summary.published = { version, at }
      r.publisher = { by: YOU, at }
      published.set(req.idempotencyKey, version)
      return { version }
    },
    async setEnabled(key, enabled) {
      await wait("setEnabled")
      find(key).summary.enabled = enabled
    },
  }
}
