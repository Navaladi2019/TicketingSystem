// The editing model of the workflow builder (ADR-024 D1, D3; RFC-050 section 4, "Outline"), on the engine's own
// format nava.workflow/v1 (internal/workflow/def). Plain TypeScript: the canvas and the outline both call it.
//
// It edits the parsed body in place of translating it, so a property the console does not know is kept, and a
// body read and written unchanged stays the same. readBody and writeBody are the only way from text and back:
// JSON.parse alone would round the long numbers that the engine compares exactly. Every function returns a new body and leaves its input alone.
// A step the console may not change (LockRule) keeps every way out that leads to a step; only removeStep moves it.
// A draft may be invalid (a way out left open, a step not yet filled in); it may never hold a loop.

export const FORMAT = "nava.workflow/v1"
export const MAX_STEPS = 200

export interface Step {
  key: string
  type: string
  [property: string]: unknown
}

export interface Trigger {
  on: string
  entity: string
  [property: string]: unknown
}

export interface WorkflowBody {
  format: string
  trigger: Trigger
  start: string
  steps: Step[]
  [property: string]: unknown
}

/** One way out of a step, or the line from the trigger (`from: null`, `way: "start"`). */
export interface Ref {
  from: string | null
  way: string
}

export interface WayOut {
  /** next, then, else, default, on_timeout, on_rejected or cases/<n>. */
  id: string
  to: string | undefined
}

/**
 * A number that JavaScript would write differently (9007199254740993, 1e400, 1.0) is held as a marked string and
 * written back as it was read, so a screen takes it for a number (literalText, literalNumber). The mark starts with
 * U+0000. A saved text can start with U+0000 too, because the server keeps a body as `json`, so readBody marks such
 * text as text. writeBody takes both marks off, from whole strings only.
 */
const NUL = "\u0000"
const NUMBER_MARK = `${NUL}number:`
const TEXT_MARK = `${NUL}text:`
/** A string, matched so that digits inside it are left alone, or a number. */
const TOKEN = /"(?:\\.|[^"\\])*"|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?/g
const NUMBER = /^-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?$/
/** The only way JSON can write a string that starts with U+0000. */
const STARTS_NUL = '"\\u0000'

const asWritten = (t: string): string | number => (String(Number(t)) === t ? Number(t) : NUMBER_MARK + t)

export function readBody(text: string): WorkflowBody {
  // Text that is not JSON is refused before any token of it is rewritten.
  JSON.parse(text)
  const marked = text.replace(TOKEN, (t) => {
    if (t.startsWith('"')) return t.startsWith(STARTS_NUL) ? JSON.stringify(TEXT_MARK + (JSON.parse(t) as string)) : t
    return String(Number(t)) === t ? t : JSON.stringify(NUMBER_MARK + t)
  })
  const body = JSON.parse(marked) as WorkflowBody
  if (body?.format !== FORMAT || !Array.isArray(body.steps)) throw new Error(`not a ${FORMAT} body`)
  return body
}

export const writeBody = (body: WorkflowBody): string =>
  JSON.stringify(body).replace(TOKEN, (t) => {
    if (!t.startsWith(STARTS_NUL)) return t
    const value = JSON.parse(t) as string
    if (value.startsWith(NUMBER_MARK)) return value.slice(NUMBER_MARK.length)
    return value.startsWith(TEXT_MARK) ? JSON.stringify(value.slice(TEXT_MARK.length)) : t
  })

/** A held literal as a person reads it: a number as it was written, text without its mark. */
export function plainText(value: unknown): string {
  if (typeof value !== "string") return value === undefined || value === null ? "" : String(value)
  if (value.startsWith(NUMBER_MARK)) return value.slice(NUMBER_MARK.length)
  return value.startsWith(TEXT_MARK) ? value.slice(TEXT_MARK.length) : value
}

/** What to hold for a number typed into a form: the number, marked where JavaScript would change it, or the text
 * as typed while it is not yet a number. */
export const literalNumber = (typed: string): string | number => (NUMBER.test(typed) ? asWritten(typed) : literalText(typed))

/** What to hold for text typed into a form: marked as text where it starts with U+0000, so it is never taken for a
 * number that was read. */
export const literalText = (typed: string): string => (typed.startsWith(NUL) ? TEXT_MARK + typed : typed)
/** A text that a number field can't take; an empty one is no value at all. */
export const notNumber = (value: unknown): boolean => typeof value === "string" && plainText(value) !== "" && !NUMBER.test(plainText(value))

/** A date start's days before (negative) or after the date, by the API's rule: whole days, 3,650 at most. Else NaN. */
export function offsetDays(offset: unknown): number {
  const m = typeof offset === "string" ? /^([+-]?)P(0|[1-9]\d{0,3})D$/.exec(offset) : null
  const days = m ? Number(m[2]) : NaN
  return days <= 3650 ? (m![1] === "-" ? -days : days) : NaN
}

const str = (v: unknown): string | undefined => (typeof v === "string" && v !== "" ? v : undefined)
const cases = (step: Step): Array<Record<string, unknown>> => (Array.isArray(step.cases) ? (step.cases as Array<Record<string, unknown>>) : [])

/** The ids of a step's ways out, in the order Step.Edges uses in Go. */
function wayIds(step: Step): string[] {
  // on_rejected (D14) is optional: it is a way out only where the body has it.
  const rejected = "on_rejected" in step ? ["on_rejected"] : []
  switch (step.type) {
    case "condition":
      return ["then", "else"]
    case "branch":
      return [...cases(step).map((_, i) => `cases/${i}`), "default"]
    case "timer":
      return ["next"]
    case "wait_signal":
      return ["next", "on_timeout"]
    case "update_record":
      return ["next", ...rejected]
    case "end":
      return []
    default:
      // A type this console does not know yet: only the ways out it can see.
      return [...("next" in step ? ["next"] : []), ...rejected]
  }
}

function readWay(step: Step, id: string): string | undefined {
  if (id.startsWith("cases/")) return str(cases(step)[Number(id.slice(6))]?.next)
  return str(step[id])
}

export const waysOut = (step: Step): WayOut[] => wayIds(step).map((id) => ({ id, to: readWay(step, id) }))

function writeWay(step: Step, id: string, to: string | undefined): Step {
  const set = (o: Record<string, unknown>, name: string) => {
    const copy = { ...o }
    if (to === undefined) delete copy[name]
    else copy[name] = to
    return copy
  }
  if (!id.startsWith("cases/")) return set(step, id) as Step
  const n = Number(id.slice(6))
  return { ...step, cases: cases(step).map((c, i) => (i === n ? set(c, "next") : c)) }
}

export const findStep = (body: WorkflowBody, key: string): Step | undefined => body.steps.find((s) => s.key === key)

export function targetOf(body: WorkflowBody, ref: Ref): string | undefined {
  if (ref.from === null) return str(body.start)
  const step = findStep(body, ref.from)
  return step ? readWay(step, ref.way) : undefined
}

function setTarget(body: WorkflowBody, ref: Ref, to: string | undefined): WorkflowBody {
  if (ref.from === null) return { ...body, start: to ?? "" }
  return { ...body, steps: body.steps.map((s) => (s.key === ref.from ? writeWay(s, ref.way, to) : s)) }
}

/** Every step reachable from `from`, itself included. */
function reach(body: WorkflowBody, from: string | undefined): Set<string> {
  const byKey = new Map(body.steps.map((s) => [s.key, s]))
  const seen = new Set<string>()
  const todo = from ? [from] : []
  while (todo.length > 0) {
    const key = todo.pop()!
    const step = byKey.get(key)
    if (!step || seen.has(key)) continue
    seen.add(key)
    for (const way of waysOut(step)) if (way.to) todo.push(way.to)
  }
  return seen
}

function hasLoop(body: WorkflowBody): boolean {
  return body.steps.some((s) => waysOut(s).some((w) => w.to !== undefined && reach(body, w.to).has(s.key)))
}

/** The steps a way out may go to: every step that does not lead back to where the way out starts. */
export function allowedTargets(body: WorkflowBody, ref: Ref): string[] {
  return body.steps.filter((s) => ref.from === null || !reach(body, s.key).has(ref.from)).map((s) => s.key)
}

/** The pointers of a step type that make a step carrying one of them read-only (read_only_if of the form
 * description). */
export interface LockRule {
  type: string
  read_only_if: string[]
}

export function hasPointer(value: unknown, pointer: string): boolean {
  const at = pointer
    .split("/")
    .slice(1)
    .reduce<unknown>((v, p) => (v !== null && typeof v === "object" ? (v as Record<string, unknown>)[p.replace(/~1/g, "/").replace(/~0/g, "~")] : undefined), value)
  return at !== undefined
}

/** True for a way out of a read-only step that leads to a step. An empty one can still be filled. */
export function isLocked(body: WorkflowBody, ref: Ref, rules: LockRule[]): boolean {
  if (ref.from === null) return false
  const step = findStep(body, ref.from)
  const to = targetOf(body, ref)
  if (!step || !to || !findStep(body, to)) return false
  return rules.some((r) => r.type === step.type && r.read_only_if.some((pointer) => hasPointer(step, pointer)))
}

/** False when a change points a locked way out anywhere else. */
const keepsLocked = (before: WorkflowBody, after: WorkflowBody, rules: LockRule[]): boolean =>
  before.steps.every((s) => waysOut(s).every((w) => !isLocked(before, { from: s.key, way: w.id }, rules) || targetOf(after, { from: s.key, way: w.id }) === w.to))

/** Points a way out at another step, or leaves it open. Null when nothing would change, when that would make a
 * loop, when the way out is locked, or when the step is unknown. */
export function connect(body: WorkflowBody, ref: Ref, to: string | undefined, rules: LockRule[] = []): WorkflowBody | null {
  if (targetOf(body, ref) === to || isLocked(body, ref, rules)) return null
  if (to !== undefined && !allowedTargets(body, ref).includes(to)) return null
  return setTarget(body, ref, to)
}

/** `step_N`, above every key the body or its labels hold, so a key is not handed out twice. */
function newKey(body: WorkflowBody, labels: Record<string, string>): string {
  const used = [...body.steps.map((s) => s.key), ...Object.keys(labels)]
  const max = used.reduce((m, k) => Math.max(m, Number(/^step_(\d+)$/.exec(k)?.[1] ?? 0)), 0)
  return `step_${max + 1}`
}

/** A new step of a type, with every way out it must have pointing at `to` (open when undefined). */
function blankStep(key: string, type: string, to: string | undefined, defaults: Record<string, unknown> = {}): Step {
  let step: Step = { key, type, ...structuredClone(defaults) }
  if (type === "branch" && cases(step).length === 0) step = { ...step, cases: [{}] }
  if (type === "update_record") step = { ...step, set: step.set ?? {} }
  // A type the console does not know gets one way out.
  const ids = type === "end" ? [] : wayIds(step).length > 0 ? wayIds(step) : ["next"]
  return ids.reduce((s, id) => writeWay(s, id, to), step)
}

function insert(body: WorkflowBody, key: string, ref: Ref, type: string, defaults?: Record<string, unknown>): WorkflowBody {
  const to = targetOf(body, ref)
  return setTarget({ ...body, steps: [...body.steps, blankStep(key, type, to, defaults)] }, ref, key)
}

/** False at 200 steps, on a locked line, and for an End that would leave the step after it with no path to it. */
export function canInsert(body: WorkflowBody, ref: Ref, type: string, rules: LockRule[] = []): boolean {
  if (body.steps.length >= MAX_STEPS || isLocked(body, ref, rules)) return false
  if (type !== "end") return true
  const to = targetOf(body, ref)
  if (!to) return true
  return !reach(body, body.start).has(to) || reach(insert(body, "new step", ref, type), body.start).has(to)
}

export function insertStep(body: WorkflowBody, labels: Record<string, string>, ref: Ref, type: string, defaults?: Record<string, unknown>, rules: LockRule[] = []): { body: WorkflowBody; key: string } | null {
  if (!canInsert(body, ref, type, rules)) return null
  const key = newKey(body, labels)
  return { body: insert(body, key, ref, type, defaults), key }
}

/** Every line that leads to a step. */
export function incoming(body: WorkflowBody, key: string): Ref[] {
  const out: Ref[] = body.start === key ? [{ from: null, way: "start" }] : []
  for (const s of body.steps) for (const w of waysOut(s)) if (w.to === key) out.push({ from: s.key, way: w.id })
  return out
}

/** Where the lines into a removed step may go instead. */
export function removalTargets(body: WorkflowBody, key: string): string[] {
  const sources = incoming(body, key).flatMap((r) => (r.from === null ? [] : [r.from]))
  return body.steps
    .filter((s) => s.key !== key)
    .filter((s) => {
      const after = reach(body, s.key)
      return !sources.some((from) => after.has(from))
    })
    .map((s) => s.key)
}

/** The removed step's own first way on, if the paths into it may go there. */
export function defaultReplacement(body: WorkflowBody, key: string): string | undefined {
  const step = findStep(body, key)
  if (!step) return undefined
  const allowed = removalTargets(body, key)
  return waysOut(step).find((w) => w.to && allowed.includes(w.to))?.to
}

/** Removes a step and sends the lines that led to it to `replacement` (open when undefined). */
export function removeStep(body: WorkflowBody, key: string, replacement: string | undefined): WorkflowBody | null {
  if (!findStep(body, key)) return null
  if (replacement !== undefined && !removalTargets(body, key).includes(replacement)) return null
  const redirected = incoming(body, key).reduce((b, ref) => setTarget(b, ref, replacement), body)
  return { ...redirected, steps: redirected.steps.filter((s) => s.key !== key) }
}

/** Takes a step out of its place and puts it on another line; its first way out takes over that line's target. */
export function moveStep(body: WorkflowBody, key: string, ref: Ref, rules: LockRule[] = []): WorkflowBody | null {
  const step = findStep(body, key)
  if (!step || ref.from === key) return null
  const after = defaultReplacement(body, key)
  const lifted = incoming(body, key).reduce((b, r) => setTarget(b, r, after), body)
  const to = targetOf(lifted, ref)
  const first = wayIds(step)[0]
  // An End has no way on, so it can only go where the line leads nowhere else.
  if (!first && to && to !== key) return null
  const rewired = first ? setTarget(lifted, { from: key, way: first }, to === key ? after : to) : lifted
  const moved = setTarget(rewired, ref, key)
  return hasLoop(moved) || !keepsLocked(body, moved, rules) ? null : moved
}

/** Replaces a step after a form changed one of its values. Ways out are changed with connect, never here. */
export const replaceStep = (body: WorkflowBody, step: Step): WorkflowBody => ({ ...body, steps: body.steps.map((s) => (s.key === step.key ? step : s)) })

// ---- Outline ----

export type OutlineItem =
  | { kind: "step"; key: string; ref: Ref; groups: Array<{ ref: Ref; items: OutlineItem[] }> }
  /** A path to a step that is already listed: "Continues at: …". */
  | { kind: "continue"; key: string; ref: Ref }
  /** A line that leads nowhere yet. */
  | { kind: "empty"; ref: Ref }

/** A step with one plain way on is followed at the same level; any other way out gets its own group (the design). */
export function isSequential(step: Step): boolean {
  const ids = wayIds(step)
  return step.type !== "timer" && ids.length === 1 && ids[0] === "next"
}

/** Depth first from the start, one group per way out, each step once. `loose` holds the steps nothing leads to. */
export function outline(body: WorkflowBody): { items: OutlineItem[]; loose: OutlineItem[] } {
  const byKey = new Map(body.steps.map((s) => [s.key, s]))
  const seen = new Set<string>()
  const walk = (to: string | undefined, ref: Ref, into: OutlineItem[]) => {
    const step = to ? byKey.get(to) : undefined
    if (!step) return void into.push({ kind: "empty", ref })
    if (seen.has(step.key)) return void into.push({ kind: "continue", key: step.key, ref })
    seen.add(step.key)
    const item: OutlineItem = { kind: "step", key: step.key, ref, groups: [] }
    into.push(item)
    if (isSequential(step)) return walk(readWay(step, "next"), { from: step.key, way: "next" }, into)
    for (const w of waysOut(step)) {
      const group = { ref: { from: step.key, way: w.id }, items: [] as OutlineItem[] }
      item.groups.push(group)
      if (w.to) walk(w.to, group.ref, group.items)
    }
  }
  const items: OutlineItem[] = []
  walk(str(body.start), { from: null, way: "start" }, items)
  const loose: OutlineItem[] = []
  const unseen = () => body.steps.filter((s) => !seen.has(s.key))
  while (unseen().length > 0) {
    const rest = unseen()
    // Start a loose chain at a step no other loose step leads to.
    const root = rest.find((s) => !rest.some((o) => waysOut(o).some((w) => w.to === s.key))) ?? rest[0]!
    walk(root.key, { from: null, way: "loose" }, loose)
  }
  return { items, loose }
}

// ---- Undo and redo ----

export interface History<T> {
  past: T[]
  present: T
  future: T[]
  /** Changes with the same tag in a row are one step back (typing a name). */
  tag?: string
}

export const newHistory = <T>(present: T): History<T> => ({ past: [], present, future: [] })

export function push<T>(h: History<T>, next: T, tag?: string): History<T> {
  if (tag && h.tag === tag) return { past: h.past, present: next, future: [], tag }
  return { past: [...h.past, h.present], present: next, future: [], ...(tag ? { tag } : {}) }
}

export function undo<T>(h: History<T>): History<T> {
  if (h.past.length === 0) return h
  return { past: h.past.slice(0, -1), present: h.past[h.past.length - 1]!, future: [h.present, ...h.future] }
}

export function redo<T>(h: History<T>): History<T> {
  if (h.future.length === 0) return h
  return { past: [...h.past, h.present], present: h.future[0]!, future: h.future.slice(1) }
}
