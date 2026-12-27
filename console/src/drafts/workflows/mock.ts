// The sample-data WorkflowClient: held in memory, nothing stored in the browser (ADR-013 D3, D5). The workflows
// are those of the Stitch screens (TICK-1655). Replaced by the real client after S90 (P24-16); delete this file then.
import type { WorkflowClient, WorkflowDraft, WorkflowSummary } from "./client"
import { FORMAT, MAX_STEPS, readBody, writeBody, type Step } from "./model"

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
}

const body = (entity: string, on: string, steps: Step[], field?: string): string =>
  writeBody({
    format: FORMAT,
    trigger: { on, entity, ...(field ? { field, offset: "-P30D" } : {}) },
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
  summary: { key: LARGE, enabled: true, has_draft: true, published: null, failed_runs: null },
  draft: {
    name: "200 steps",
    base_version: 0,
    labels: {},
    body: body("request", "record.created", Array.from({ length: MAX_STEPS }, (_, i) => (i === MAX_STEPS - 1 ? { key: `step_${i + 1}`, type: "end" } : { key: `step_${i + 1}`, type: "timer", duration: "PT1S", next: `step_${i + 2}` }))),
  },
})

interface Row {
  summary: Omit<WorkflowSummary, "name" | "trigger">
  draft: WorkflowDraft
}

function sample(): Row[] {
  const row = (key: string, draft: WorkflowDraft, over: Partial<Row["summary"]>): Row => ({
    draft: structuredClone(draft),
    summary: { key, enabled: true, has_draft: false, published: null, failed_runs: 0, ...over },
  })
  return [
    row("network_incident_escalation", ESCALATION, { has_draft: true, published: { version: 4, at: "2026-12-02T16:05:00Z" }, failed_runs: 3 }),
    row("purchase_approval", plain("Purchase approval", "request", "record.created", 2), { published: { version: 2, at: "2026-11-18T10:00:00Z" } }),
    row("contract_renewal_reminder", plain("Contract renewal reminder", "contract", "date.due", 1, "end_date"), { enabled: false, published: { version: 1, at: "2026-10-04T10:00:00Z" } }),
    row("new_starter_checklist", { ...plain("New starter checklist", "request", "record.created", 0), body: body("request", "record.created", []), labels: {} }, { has_draft: true, failed_runs: null }),
    row("loan_document_check", plain("Loan document check", "loan_review", "record.updated", 7), { published: { version: 7, at: "2026-11-30T10:00:00Z" }, failed_runs: "capped" }),
  ]
}

export function createMockWorkflowClient(opts: MockWorkflowOptions = {}): MockWorkflowClient {
  let rows = opts.empty ? [] : sample()
  const now = opts.now ?? (() => new Date())
  const saves = new Map<string, WorkflowDraft>()
  const wait = () => (opts.delayMs ? new Promise<void>((r) => setTimeout(r, opts.delayMs)) : Promise.resolve())
  const find = (key: string) => {
    const r = rows.find((x) => x.summary.key === key) ?? (key === LARGE ? large() : undefined)
    if (!r) throw new Error("not found")
    return r
  }
  return {
    saved: (key) => saves.get(key),
    async whoami() {
      await wait()
      return { admin: opts.admin ?? true, time_zone: "Europe/London" }
    },
    async list() {
      await wait()
      // As the server will (TICK-1883): an auditor is told of no draft.
      const admin = opts.admin ?? true
      return rows.filter((r) => admin || r.summary.published).map((r) => {
        const { on, entity, field } = readBody(r.draft.body).trigger as { on: string; entity: string; field?: string }
        return { ...r.summary, has_draft: admin && r.summary.has_draft, name: r.draft.name, trigger: { on, entity, ...(field ? { field } : {}) } }
      })
    },
    async recordTypes() {
      await wait()
      return [
        { key: "incident", label: "Incident" },
        { key: "request", label: "Request" },
        { key: "contract", label: "Contract", date_fields: [{ key: "end_date", label: "end date" }] },
        { key: "loan_review", label: "Loan review" },
      ]
    },
    async stepTypes() {
      await wait()
      // What publish accepts today. Action and Rules come with S82 (ADR-024 D4).
      return ["condition", "branch", "timer", "wait_signal", "update_record", "end"]
    },
    async draft(key) {
      await wait()
      return structuredClone(find(key).draft)
    },
    async saveDraft(key, draft) {
      await wait()
      const r = find(key)
      r.draft = structuredClone(draft)
      r.summary.has_draft = true
      saves.set(key, structuredClone(draft))
      return { saved_at: now().toISOString() }
    },
    async createDraft({ name, entity, on, field }) {
      await wait()
      const slug = name.toLowerCase().replace(/[^a-z0-9]+/g, "_").replace(/^_+|_+$/g, "").slice(0, 32) || "workflow"
      let key = slug
      for (let n = 2; rows.some((r) => r.summary.key === key); n++) key = `${slug}_${n}`
      rows.push({
        draft: { name, base_version: 0, body: body(entity, on, [], field), labels: {} },
        summary: { key, enabled: true, has_draft: true, published: null, failed_runs: null },
      })
      return { key }
    },
    async discardDraft(key) {
      await wait()
      const r = find(key)
      // A never-published workflow is only its draft, so discarding it frees its key (ADR-024 D5).
      if (!r.summary.published) rows = rows.filter((x) => x !== r)
      else r.summary.has_draft = false
    },
    async setEnabled(key, enabled) {
      await wait()
      find(key).summary.enabled = enabled
    },
  }
}
