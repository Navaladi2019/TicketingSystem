// The mock SuggestionClient: in-memory, nothing stored in the browser (ADR-013 D3, D5). It enforces the rule
// the real server enforces: nothing on the record changes until accept, and accept applies the given values only.
import type { SuggestionClient } from "./client"
import type { AiRun, SuggestionView } from "./types"

export type MockSuggestionScenario = "pending" | "below_threshold" | "failed"

export interface MockSuggestionOptions {
  scenario?: MockSuggestionScenario
  delayMs?: number
  fail?: { get?: boolean; accept?: boolean; reject?: boolean }
}

const ACTOR = "Priya Nair"

function initial(scenario: MockSuggestionScenario): SuggestionView {
  const failedRun: AiRun = { id: "da-881", status: "failed", turns: 1, cost_usd: 0.001, tokens: 210, token_state: "expired", error: "The model call timed out." }
  const okRun: AiRun = { id: "da-882", status: "succeeded", turns: 3, cost_usd: 0.004, tokens: 1420, token_state: "expired", error: null }
  return {
    number: "LOAN-0204",
    title: "$85,000 Home Equity Loan — Samira Patel",
    version: 3,
    state: "Underwriting",
    ai_step: "ai_decide",
    fields: [
      { key: "state", label: "State", value: "Underwriting" },
      { key: "loan_amount", label: "Loan amount", value: "$85,000" },
      { key: "annual_income", label: "Annual income", value: "$112,000", restricted_to: "Underwriters only" },
      { key: "risk_tier", label: "Risk tier", value: null },
      { key: "routing_group", label: "Routing group", value: null },
    ],
    conversation: [
      { id: "c1", author: "Samira Patel", role: "Applicant", internal: false, at: "10:14", text: "Hi, I uploaded my updated W-2 and recent paystubs for the $85,000 home equity loan. Please let me know if anything else is needed for underwriting." },
      { id: "c2", author: "Priya Nair", role: "Work note", internal: true, at: "10:42", text: "Verified W-2 income against bank statements. Debt-to-income ratio confirmed at 28%. Ready for AI triage suggestion review before routing to Senior Underwriting." },
    ],
    suggestion:
      scenario === "failed"
        ? null
        : {
            id: "sug-1",
            run_id: "da-882",
            step: "underwriting_triage",
            autonomy: "suggest",
            confidence: scenario === "below_threshold" ? 0.71 : 0.94,
            threshold: 0.85,
            model: "tenant-gpt-4o (pinned v2)",
            changes: [
              { field: "risk_tier", value: "Standard (Low DTI 28%)" },
              { field: "routing_group", value: "Senior Underwriting" },
            ],
            drafted_note: "Your income verification is complete; your $85,000 application is queued for final senior underwriter review.",
            masks_applied: true,
            turns: 3,
            status: "pending",
            decided_by: null,
            decided_at: null,
            reason: null,
          },
    runs: [scenario === "failed" ? failedRun : okRun],
    history: [{ id: "h1", at: "09:58", actor: "System", text: "Moved to Underwriting." }],
  }
}

export function createMockSuggestionClient(opts: MockSuggestionOptions = {}): SuggestionClient {
  const wait = () => (opts.delayMs ? new Promise((r) => setTimeout(r, opts.delayMs)) : Promise.resolve())
  let view = initial(opts.scenario ?? "pending")
  const snapshot = (): SuggestionView => structuredClone(view)
  const now = () => new Date().toISOString()

  return {
    async get() {
      await wait()
      if (opts.fail?.get) throw new Error("mock get failed")
      return snapshot()
    },
    async accept(id, applied) {
      await wait()
      if (opts.fail?.accept) throw new Error("mock accept failed")
      const s = view.suggestion
      if (!s || s.id !== id) throw new Error("no such suggestion")
      if (s.status !== "pending") throw new Error("already decided")
      if (s.confidence < s.threshold) throw new Error("below threshold")
      // Only the values the person was shown, and only fields the suggestion proposed (D18: fields within apply.fields).
      const allowed = new Set(s.changes.map((c) => c.field))
      const at = now()
      for (const c of applied) {
        if (!allowed.has(c.field)) continue
        view.fields = view.fields.map((f) => (f.key === c.field ? { ...f, value: c.value } : f))
      }
      view.version += 1
      view.suggestion = { ...s, status: "accepted", decided_by: ACTOR, decided_at: at }
      view.history = [...view.history, { id: `h${view.history.length + 1}`, at, actor: ACTOR, text: `Accepted AI suggestion ${s.id}: ${applied.map((c) => `${c.field} = ${c.value}`).join(", ")}.` }]
      return snapshot()
    },
    async reject(id, reason) {
      await wait()
      if (opts.fail?.reject) throw new Error("mock reject failed")
      const s = view.suggestion
      if (!s || s.id !== id) throw new Error("no such suggestion")
      if (s.status !== "pending") throw new Error("already decided")
      const at = now()
      view.suggestion = { ...s, status: "rejected", decided_by: ACTOR, decided_at: at, reason: reason.trim() || null }
      view.history = [...view.history, { id: `h${view.history.length + 1}`, at, actor: ACTOR, text: `Rejected AI suggestion ${s.id}${reason.trim() ? `: ${reason.trim()}` : ""}.` }]
      return snapshot()
    },
  }
}
