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
  of: "rule" | "condition" | "mask"
  /** The rule or condition name, or the masked field's key. */
  name: string
  /** What the published version has (`undefined`: nothing). A rule or condition is one object; a mask entry is a list (a field may carry several masks). */
  before?: unknown
  /** What the request would publish. */
  after?: unknown
}

interface Named {
  name: string
}

/** JSON with sorted keys and sorted id lists inside `groups` and `users`, so equal rules compare equal. */
export function canonical(v: unknown): string {
  const walk = (x: unknown, key?: string): unknown => {
    if (Array.isArray(x)) {
      const a = x.map((y) => walk(y))
      return key === "groups" || key === "users" ? [...a].sort() : a
    }
    // `legacy_id` is on older published rules and never on a request; it is not part of what a rule lets in.
    if (x && typeof x === "object") return Object.fromEntries(Object.keys(x).filter((k) => k !== "legacy_id").sort().map((k) => [k, walk((x as Record<string, unknown>)[k], k)]))
    return x
  }
  return JSON.stringify(walk(v))
}

const byName = (list: unknown): Map<string, Named> => new Map(((Array.isArray(list) ? list : []) as Named[]).filter((x) => x && typeof x.name === "string").map((x) => [x.name, x]))

/**
 * The difference between what is published and what a request would publish: rules and named conditions by name, and
 * masks by field as a multiset (a field may carry several masks; removing the stricter one is a change). The items carry
 * the whole before and after, so the page can show who and what; this never reduces a change to a name.
 */
export function diffAccess(current: { rules: unknown; masks: unknown } | null, next: { document: unknown; masks: unknown }): DiffLine[] {
  const out: DiffLine[] = []
  const rules = (d: unknown) => (d && typeof d === "object" ? (d as { policies?: unknown; conditions?: unknown }) : {})
  const compare = (of: "rule" | "condition", a: Map<string, Named>, b: Map<string, Named>) => {
    for (const [name, v] of b) {
      if (!a.has(name)) out.push({ kind: "added", of, name, after: v })
      else if (canonical(a.get(name)) !== canonical(v)) out.push({ kind: "changed", of, name, before: a.get(name), after: v })
    }
    for (const [name, v] of a) if (!b.has(name)) out.push({ kind: "removed", of, name, before: v })
  }
  compare("rule", byName(rules(current?.rules).policies), byName(rules(next.document).policies))
  compare("condition", byName(rules(current?.rules).conditions), byName(rules(next.document).conditions))
  const masksBy = (m: unknown) => {
    const by = new Map<string, unknown[]>()
    for (const x of (Array.isArray(m) ? m : []) as { field?: string }[]) {
      const f = typeof x?.field === "string" ? x.field : ""
      by.set(f, [...(by.get(f) ?? []), x])
    }
    return by
  }
  const mb = masksBy(current?.masks)
  const ma = masksBy(next.masks)
  const minus = (a: unknown[], b: unknown[]) => {
    const left = b.map(canonical)
    return a.filter((x) => {
      const k = canonical(x)
      const at = left.indexOf(k)
      if (at < 0) return true
      left.splice(at, 1)
      return false
    })
  }
  for (const field of new Set([...mb.keys(), ...ma.keys()])) {
    const was = mb.get(field) ?? []
    const now = ma.get(field) ?? []
    const gone = minus(was, now)
    const added = minus(now, was)
    if (gone.length === 0 && added.length === 0) continue
    out.push({ kind: gone.length === 0 ? "added" : added.length === 0 ? "removed" : "changed", of: "mask", name: field, ...(gone.length ? { before: gone } : {}), ...(added.length ? { after: added } : {}) })
  }
  return out
}
