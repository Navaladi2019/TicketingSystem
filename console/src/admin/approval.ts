// TICK-1429 (S55, ADR-012-A1 A1-7 to A1-9): the pure parts of the Access tab's dry run and the change-request screens.
import type { AccessChangeReason, AccessChangeRequest, AccessEvaluation, AccessImpact, AccessPolicy } from "@nava/sdk"

import type { MessageId, Translate } from "~/i18n/i18n"

/** The refusals of `:approve`, `:reject` and `:withdraw` (S53), each in words. Any other code falls back to the server's own sentence. */
export const REFUSAL_MESSAGES = {
  approver_is_requester: "approval.error.approver_is_requester",
  approver_not_separate: "approval.error.approver_not_separate",
  request_expired: "approval.error.request_expired",
  request_stale: "approval.error.request_stale",
  request_decided: "approval.error.request_decided",
} as const satisfies Record<string, MessageId>

export function refusalId(code: string): MessageId | null {
  return Object.hasOwn(REFUSAL_MESSAGES, code) ? REFUSAL_MESSAGES[code as keyof typeof REFUSAL_MESSAGES] : null
}

const REASON_IDS: Record<string, MessageId> = {
  policy_added: "approval.reason.policy_added",
  op_added: "approval.reason.op_added",
  condition_relaxed: "approval.reason.condition_relaxed",
  transition_to_added: "approval.reason.transition_to_added",
  subject_added: "approval.reason.subject_added",
  mask_removed: "approval.reason.mask_removed",
  mask_relaxed: "approval.reason.mask_relaxed",
  mask_property_dropped: "approval.reason.mask_property_dropped",
  undecidable: "approval.reason.undecidable",
}

/** One reason in words. It names the rule or field by key (from the pointer), never a value. */
export function reasonText(t: Translate, r: AccessChangeReason, policyName?: (index: number) => string | undefined): string {
  const id = REASON_IDS[r.code] ?? "approval.reason.unknown"
  const rule = /\/policies\/(\d+)/.exec(r.pointer)
  const name = (rule && policyName?.(Number(rule[1]))) || t("approval.reason.thisRule")
  return t(id, { rule: name, op: r.op ?? "", field: r.field ?? "" })
}

export type RequestStatus = "pending" | "stale" | "expired" | "approved" | "rejected" | "withdrawn"

/** Stale wins over expired: a stale request is never approvable either way. */
export function statusOf(r: Pick<AccessChangeRequest, "state" | "expired" | "stale">): RequestStatus {
  if (r.state !== "pending") return r.state
  return r.stale ? "stale" : r.expired ? "expired" : "pending"
}

/** Only an open, current request may be approved or rejected; and never by its own requester. */
export function canDecide(r: Pick<AccessChangeRequest, "state" | "expired" | "stale" | "requested_by">, me: string): boolean {
  return statusOf(r) === "pending" && r.requested_by !== me
}

export const canWithdraw = (r: Pick<AccessChangeRequest, "state" | "requested_by">, me: string) => r.state === "pending" && r.requested_by === me

/** "1,840 people", "about 1,840 people": an approximate count says so. */
export function countText(t: Translate, n: number, approximate: boolean): string {
  return t(approximate ? "approval.impact.countAbout" : "approval.impact.count", { n })
}

export interface OpRow {
  op: "read" | "write" | "internal" | "transition"
  before: string
  after: string
  changed: boolean
}

const OPS = ["read", "write", "internal", "transition"] as const

/** What a count of people holding an op reads as: all of them, none, or "n of total" for a conditional grant. */
function opCounts(t: Translate, c: { all: number; conditional: number; none: number }, total: number, approximate: boolean): string {
  const parts: string[] = []
  if (c.all > 0) parts.push(t("approval.impact.all", { n: c.all }))
  if (c.conditional > 0) parts.push(t("approval.impact.conditional", { n: c.conditional }))
  if (c.none > 0 || parts.length === 0) parts.push(t("approval.impact.none", { n: c.none }))
  void total
  return (approximate ? t("approval.impact.aboutPrefix") : "") + parts.join(", ")
}

export function opRows(t: Translate, impact: AccessImpact): OpRow[] {
  return OPS.map((op) => {
    const o = impact.ops[op]
    return {
      op,
      before: opCounts(t, o.before, impact.principals_total, impact.approximate),
      after: opCounts(t, o.after, impact.principals_total, impact.approximate),
      changed: JSON.stringify(o.before) !== JSON.stringify(o.after),
    }
  })
}

export interface MaskRow {
  field: string
  /** "Read" and "Write" lines: people who may see (or change) the field before and after. */
  lines: { op: "read" | "write"; before: number; after: number }[]
}

/** Masks grouped by field key. A mask line says how many people may use the field: total minus hidden. Counts only, no value. */
export function maskRows(impact: AccessImpact): MaskRow[] {
  const by = new Map<string, MaskRow>()
  for (const m of impact.masks) {
    const row = by.get(m.field) ?? { field: m.field, lines: [] }
    row.lines.push({ op: m.op, before: impact.principals_total - m.before.hidden_from, after: impact.principals_total - m.after.hidden_from })
    by.set(m.field, row)
  }
  return [...by.values()]
}

/** A draft that cannot be published: the server named problems, or none has answered yet. */
export const hasProblems = (e: AccessEvaluation | null) => e !== null && e.problems.length > 0

/** The first change request of kind `setting` among the pages read so far, or `undefined`. */
export function pendingSetting(items: readonly AccessChangeRequest[]): AccessChangeRequest | undefined {
  return items.find((r) => r.kind === "setting" && r.state === "pending")
}

/** `GET .../access` as the diff's "before": a 404 is version 0, which has no rules. */
export type Published = AccessPolicy | null

export interface DiffLine {
  kind: "added" | "removed" | "changed"
  /** `rule` or `mask`. */
  of: "rule" | "mask"
  name: string
}

interface DocLike {
  policies?: { name: string }[]
}

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)

/**
 * The difference between what is published and what a request would publish, by rule name and mask field.
 * Only names appear: what changed inside a rule is read from the rule's own sentence.
 */
export function diffAccess(current: { rules: unknown; masks: unknown } | null, next: { document: unknown; masks: unknown }): DiffLine[] {
  const out: DiffLine[] = []
  const rulesOf = (d: unknown) => new Map(((d as DocLike | null)?.policies ?? []).map((p) => [p.name, p]))
  const before = rulesOf(current?.rules)
  const after = rulesOf(next.document)
  for (const [name, p] of after) {
    if (!before.has(name)) out.push({ kind: "added", of: "rule", name })
    else if (!same(before.get(name), p)) out.push({ kind: "changed", of: "rule", name })
  }
  for (const name of before.keys()) if (!after.has(name)) out.push({ kind: "removed", of: "rule", name })
  const masksOf = (m: unknown) => new Map(((m ?? []) as { field: string }[]).map((x) => [x.field, x]))
  const mb = masksOf(current?.masks)
  const ma = masksOf(next.masks)
  for (const [name, m] of ma) {
    if (!mb.has(name)) out.push({ kind: "added", of: "mask", name })
    else if (!same(mb.get(name), m)) out.push({ kind: "changed", of: "mask", name })
  }
  for (const name of mb.keys()) if (!ma.has(name)) out.push({ kind: "removed", of: "mask", name })
  return out
}
