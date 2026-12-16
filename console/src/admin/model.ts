// The admin console's pure logic: the definition editor, the compatibility hint and the access
// policy editor. No React and no network here, so every rule below is unit-tested.

export type Obj = Record<string, unknown>
export const KEY_RE = /^[a-z][a-z0-9_]{1,40}$/
export const PREFIX_RE = /^[A-Z]{2,6}$/
export const POLICY_NAME_RE = /^[a-z][a-z0-9_]{0,62}$/
export const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

const isObj = (v: unknown): v is Obj => typeof v === "object" && v !== null && !Array.isArray(v)
export const clone = <T,>(v: T): T => structuredClone(v)
const same = (a: unknown, b: unknown): boolean => JSON.stringify(canon(a)) === JSON.stringify(canon(b))
function canon(v: unknown): unknown {
  if (Array.isArray(v)) return v.map(canon)
  if (isObj(v)) return Object.fromEntries(Object.keys(v).sort().map((k) => [k, canon(v[k])]))
  return v
}

// ---------------------------------------------------------------- definitions

export interface Definition {
  schema: Obj
  fixed_columns: Obj
  states: Obj
}

/** `internal/metadata/templates/incident.json` without `priority`: where a new type starts. */
export function startingDefinition(): Definition {
  const states = ["new", "in_progress", "resolved", "closed", "cancelled"]
  return {
    schema: {
      $schema: "https://json-schema.org/draft/2020-12/schema",
      type: "object",
      additionalProperties: false,
      required: ["short_description", "state"],
      properties: {
        short_description: { type: "string", title: "Short description", minLength: 1, maxLength: 160 },
        description: { type: "string", title: "Description", maxLength: 32000 },
        state: { type: "string", title: "State", enum: states, default: "new" },
        requester: { type: "string", format: "uuid", title: "Requester" },
        assignee: { type: "string", format: "uuid", title: "Assignee" },
        assignment_group: { type: "string", format: "uuid", title: "Assignment group" },
      },
    },
    fixed_columns: { state: "state", requester: "requester_id", assignee: "assignee_id", assignment_group: "assignment_group_id" },
    states: {
      initial: "new",
      states,
      transitions: [
        { from: "new", to: "in_progress" },
        { from: "in_progress", to: "resolved" },
        { from: "resolved", to: "closed" },
        { from: "resolved", to: "in_progress", label: { en: "Reopen" } },
        { from: "new", to: "cancelled", label: { en: "Cancel request" } },
        { from: "in_progress", to: "cancelled", label: { en: "Cancel request" } },
      ],
    },
  }
}

/** What a read version gives the editor: the three members a publish sends, copied. */
export function definitionOf(v: { schema: unknown; fixed_columns: unknown; states: unknown }): Definition {
  return clone({ schema: (isObj(v.schema) ? v.schema : {}) as Obj, fixed_columns: (v.fixed_columns ?? {}) as Obj, states: (isObj(v.states) ? v.states : {}) as Obj })
}

export const properties = (schema: Obj): Obj => (isObj(schema.properties) ? schema.properties : {})
export const requiredOf = (schema: Obj): string[] => (Array.isArray(schema.required) ? (schema.required as string[]) : [])

export type FieldKind = "text" | "integer" | "number" | "boolean" | "datetime" | "choice"
export const KINDS: FieldKind[] = ["text", "integer", "number", "boolean", "datetime", "choice"]

export function kindSchema(kind: FieldKind, choices: string[] = []): Obj {
  switch (kind) {
    case "text": return { type: "string" }
    case "integer": return { type: "integer" }
    case "number": return { type: "number" }
    case "boolean": return { type: "boolean" }
    case "datetime": return { type: "string", format: "date-time" }
    case "choice": return { type: "string", enum: choices }
  }
}

/** The editor's kind of an existing property; `null` when it is none of the six (shown, tags editable, kind never). */
export function kindOf(p: Obj): FieldKind | null {
  if (Array.isArray(p.enum)) return p.type === "string" ? "choice" : null
  if (p.type === "string") return p.format === "date-time" ? "datetime" : p.format === undefined ? "text" : null
  if (p.type === "integer" || p.type === "number" || p.type === "boolean") return p.type
  return null
}

export const TAGS = ["x-nava-filterable", "x-nava-unique", "x-nava-immutable", "x-nava-secret"] as const
export type Tag = (typeof TAGS)[number]

export function checkFieldKey(key: string, schema: Obj): "pattern" | "taken" | null {
  if (!KEY_RE.test(key)) return "pattern"
  return key in properties(schema) ? "taken" : null
}

/** Adds a top-level field at the end. Nothing else in the schema changes. */
export function addField(def: Definition, key: string, kind: FieldKind, choices: string[] = []): Definition {
  const next = clone(def)
  const props = properties(next.schema)
  next.schema.properties = { ...props, [key]: kindSchema(kind, choices) }
  return next
}

export interface FieldEdit {
  title?: string
  description?: string
  /** Drop-down choices (text enums only). */
  choices?: string[]
  /** The default as typed; `""` removes it. */
  default?: string
  required?: boolean
  tags?: Partial<Record<Tag, boolean>>
}

export function parseDefault(kind: FieldKind | null, text: string): unknown {
  if (kind === "integer") return Number.parseInt(text, 10)
  if (kind === "number") return Number(text)
  if (kind === "boolean") return text === "true"
  return text
}

/** Applies edits to one existing field; every member it does not touch stays exactly as it was. */
export function editField(def: Definition, key: string, edit: FieldEdit): Definition {
  const next = clone(def)
  const p = properties(next.schema)[key]
  if (!isObj(p)) return next
  const setOrDrop = (k: string, v: string | undefined) => {
    if (v === undefined) return
    if (v === "") delete p[k]
    else p[k] = v
  }
  setOrDrop("title", edit.title)
  setOrDrop("description", edit.description)
  const kind = kindOf(p)
  if (edit.choices !== undefined && kind === "choice") p.enum = edit.choices
  if (edit.default !== undefined) {
    if (edit.default === "") delete p.default
    else p.default = parseDefault(kind, edit.default)
  }
  for (const [tag, on] of Object.entries(edit.tags ?? {})) {
    if (on) p[tag] = true
    else delete p[tag]
  }
  if (edit.required !== undefined) {
    const req = requiredOf(next.schema).filter((k) => k !== key)
    if (edit.required) req.push(key)
    if (req.length === 0 && !("required" in next.schema)) return next
    next.schema.required = req
  }
  return next
}

// ---------------------------------------------------------------- compatibility hint

export type Compat = "safe" | "needs_backfill" | "refused"
const IGNORED = new Set(["title", "description", "$comment", "examples", "x-nava-filterable"])

function widened(a: unknown, b: unknown): boolean {
  return Array.isArray(a) && Array.isArray(b) && a.every((x) => b.some((y) => same(x, y)))
}

/** A prediction from the "Compatibility classes" table of `docs/architecture/metadata-engine.md`. The server decides. */
export function predictCompat(before: Definition, after: Definition): Compat {
  let result: Compat = "safe"
  const need = () => { if (result === "safe") result = "needs_backfill" }
  const oldP = properties(before.schema)
  const newP = properties(after.schema)
  const oldReq = new Set(requiredOf(before.schema))
  const newReq = new Set(requiredOf(after.schema))

  const rootKeys = new Set([...Object.keys(before.schema), ...Object.keys(after.schema)])
  for (const k of rootKeys) {
    if (k === "properties" || k === "required") continue
    if (!same(before.schema[k], after.schema[k])) return "refused"
  }
  if (!same(before.fixed_columns, after.fixed_columns)) return "refused"

  for (const [k, op] of Object.entries(oldP)) {
    const np = newP[k]
    if (!isObj(op) || !isObj(np)) return "refused"
    const keys = new Set([...Object.keys(op), ...Object.keys(np)])
    for (const kw of keys) {
      if (IGNORED.has(kw) || same(op[kw], np[kw])) continue
      if (kw === "enum" && widened(op.enum, np.enum)) continue
      if (kw === "default" && op.default === undefined) { need(); continue }
      return "refused"
    }
    if (oldReq.has(k) && !newReq.has(k)) return "refused"
    if (!oldReq.has(k) && newReq.has(k)) {
      if (np.default !== undefined) need()
      else return "refused"
    }
  }
  for (const [k, np] of Object.entries(newP)) {
    if (k in oldP) continue
    if (newReq.has(k)) {
      if (isObj(np) && np.default !== undefined) need()
      else return "refused"
    }
  }
  for (const k of oldReq) if (!(k in newP)) return "refused"

  const os = before.states
  const ns = after.states
  if (os.initial !== ns.initial) return "refused"
  const list = (v: unknown) => (Array.isArray(v) ? v : [])
  if (!list(os.states).every((s) => list(ns.states).includes(s))) return "refused"
  if (!list(os.transitions).every((t) => list(ns.transitions).some((u) => same(t, u)))) return "refused"
  return result
}

// ---------------------------------------------------------------- error pointers

export interface ApiFieldError { pointer?: string; message?: string; detail?: string; rule?: string; code?: string }

/** The editor's own handle for where an error shows: the field key for `/schema/properties/<key>/...`, else `null` (top). */
export function fieldOfPointer(pointer: string | undefined, keys: readonly string[]): string | null {
  const m = /^\/(?:definition\/)?schema\/properties\/([^/]+)/.exec(pointer ?? "")
  if (!m) return null
  const key = m[1]!.replace(/~1/g, "/").replace(/~0/g, "~")
  return keys.includes(key) ? key : null
}

// ---------------------------------------------------------------- access rules

export interface IdSet { groups: string[]; users: string[] }
export type Who =
  | { kind: "member_of"; groups: string[]; users: string[] }
  | { kind: "requester" }
  | { kind: "assignee" }
  | { kind: "shared" }

export const COLUMNS = ["state", "requester_id", "assignee_id", "assignment_group_id"] as const
export type Column = (typeof COLUMNS)[number]
export interface Condition { column: Column; op: "eq" | "in"; values: string[]; caller: "" | "self" | "my_groups" }
export interface Form { who: Who[]; conditions: Condition[] }

const onlyKeys = (o: Obj, ...allowed: string[]) => Object.keys(o).every((k) => allowed.includes(k))
const strings = (v: unknown): string[] | null => (v === undefined ? [] : Array.isArray(v) && v.every((x) => typeof x === "string") ? (v as string[]) : null)

function parseWho(n: unknown): Who | null {
  if (!isObj(n) || Object.keys(n).length !== 1) return null
  if (n.shared === true) return { kind: "shared" }
  if (isObj(n.member_of) && onlyKeys(n.member_of, "groups", "users")) {
    const groups = strings(n.member_of.groups)
    const users = strings(n.member_of.users)
    return groups && users ? { kind: "member_of", groups, users } : null
  }
  const c = parseCond(n)
  if (c && c.op === "eq" && c.caller === "self" && c.column === "requester_id") return { kind: "requester" }
  if (c && c.op === "eq" && c.caller === "self" && c.column === "assignee_id") return { kind: "assignee" }
  return null
}

function parseCond(n: unknown): Condition | null {
  if (!isObj(n) || Object.keys(n).length !== 1 || !isObj(n.cmp)) return null
  const c = n.cmp
  if (!onlyKeys(c, "column", "op", "values", "caller")) return null
  if (!(COLUMNS as readonly unknown[]).includes(c.column) || (c.op !== "eq" && c.op !== "in")) return null
  const values = strings(c.values)
  if (!values) return null
  if (c.caller !== undefined && c.caller !== "self" && c.caller !== "my_groups") return null
  if ((c.caller === undefined) === (c.values === undefined)) return null
  return { column: c.column as Column, op: c.op, values, caller: (c.caller as "self" | "my_groups" | undefined) ?? "" }
}

/** The form's shape of a `when`, or `null` when it can only be edited as JSON. */
export function parseWhen(when: unknown): Form | null {
  const single = parseWho(when)
  if (single) return { who: [single], conditions: [] }
  if (!isObj(when) || Object.keys(when).length !== 1 || !Array.isArray(when.all)) return null
  const who: Who[] = []
  const conditions: Condition[] = []
  for (const [i, child] of (when.all as unknown[]).entries()) {
    if (isObj(child) && Array.isArray(child.any) && Object.keys(child).length === 1) {
      if (i !== 0 || child.any.length === 0) return null
      for (const w of child.any) {
        const p = parseWho(w)
        if (!p) return null
        who.push(p)
      }
    } else {
      const c = parseCond(child)
      if (!c) return null
      conditions.push(c)
    }
  }
  return { who: mergeMembers(who), conditions }
}

/** Several `member_of` entries of one `any` mean "one of these": one entry with all groups and users, at the first one's place. */
function mergeMembers(who: Who[]): Who[] {
  const out: Who[] = []
  let at = -1
  for (const w of who) {
    if (w.kind !== "member_of") {
      out.push(w)
    } else if (at < 0) {
      at = out.length
      out.push({ kind: "member_of", groups: [...new Set(w.groups)], users: [...new Set(w.users)] })
    } else {
      const m = out[at] as Extract<Who, { kind: "member_of" }>
      m.groups = [...new Set([...m.groups, ...w.groups])]
      m.users = [...new Set([...m.users, ...w.users])]
    }
  }
  return out
}

function whoNode(w: Who): Obj {
  switch (w.kind) {
    case "member_of": return { member_of: { groups: w.groups, users: w.users } }
    case "requester": return { cmp: { column: "requester_id", op: "eq", caller: "self" } }
    case "assignee": return { cmp: { column: "assignee_id", op: "eq", caller: "self" } }
    case "shared": return { shared: true }
  }
}

export function condNode(c: Condition): Obj {
  return { cmp: { column: c.column, op: c.op, ...(c.caller ? { caller: c.caller } : { values: c.values }) } }
}

export function buildWhen(f: Form): Obj {
  return { all: [{ any: f.who.map(whoNode) }, ...f.conditions.map(condNode)] }
}

export interface Policy extends Obj { name: string; ops: string[]; to?: string[]; when: unknown }
export interface Doc { format: 2; conditions: unknown[]; policies: Policy[] }

export const EMPTY_DOC: Doc = { format: 2, conditions: [], policies: [] }

/** A rule on screen. `orig` is what the server returned: it goes back as it was until the admin touches the rule. */
export interface RuleDraft {
  id: string
  orig: Policy | null
  touched: boolean
  name: string
  ops: string[]
  to: string[]
  form: Form | null
  /** JSON text of `when`, used while `form` is null. */
  whenText: string
}

let seq = 0
export function draftOf(p: Policy | null): RuleDraft {
  const id = `r${++seq}`
  if (!p) return { id, orig: null, touched: true, name: "", ops: ["read"], to: [], form: { who: [], conditions: [] }, whenText: "" }
  const form = parseWhen(p.when)
  return { id, orig: p, touched: false, name: p.name, ops: [...p.ops], to: [...(p.to ?? [])], form, whenText: form ? "" : JSON.stringify(p.when, null, 2) }
}

export const OPS = ["read", "write", "internal", "transition"] as const

export function ruleErrors(r: RuleDraft, others: readonly RuleDraft[]): string[] {
  const out: string[] = []
  if (!POLICY_NAME_RE.test(r.name)) out.push("name")
  else if (others.some((o) => o !== r && o.name === r.name)) out.push("duplicate")
  if (r.ops.length === 0) out.push("ops")
  if (r.ops.includes("transition") && r.ops.length > 1) out.push("transition-alone")
  if (r.ops.length === 1 && r.ops[0] === "transition" && r.to.length === 0) out.push("to")
  if (r.form) {
    if (r.form.who.length === 0) out.push("who")
  } else {
    try { JSON.parse(r.whenText) } catch { out.push("json") }
  }
  return out
}

/** The policy to send. An untouched rule goes back as read, except `legacy_id`, which the server refuses back. */
export function policyOf(r: RuleDraft): Policy {
  if (!r.touched && r.orig) {
    const { legacy_id: _legacy, ...rest } = r.orig as Policy & { legacy_id?: unknown }
    return rest as Policy
  }
  const { legacy_id: _legacy, ...base } = (r.orig ?? {}) as Policy & { legacy_id?: unknown }
  const when = r.form ? buildWhen(r.form) : JSON.parse(r.whenText)
  const out: Policy = { ...base, name: r.name, ops: r.ops, when }
  if (r.ops.length === 1 && r.ops[0] === "transition") out.to = r.to
  else delete out.to
  return out
}

/** The document to send: the read one with only the rules replaced (named conditions and unknown members stay). */
export function docOf(base: Doc, rules: readonly RuleDraft[], conditionsText: string | null): Doc {
  const conditions = conditionsText === null ? base.conditions : (JSON.parse(conditionsText) as unknown[])
  return { ...base, format: 2, conditions, policies: rules.map(policyOf) }
}

// ---------------------------------------------------------------- masks

export interface Mask extends Obj { field: string; read: IdSet; write: IdSet }

export function maskIds(v: unknown): IdSet {
  const o = isObj(v) ? v : {}
  return { groups: strings(o.groups) ?? [], users: strings(o.users) ?? [] }
}

export interface MaskDraft {
  id: string
  /** What the server returned (`null` for a new one): members the editor does not know go back untouched. */
  orig: Obj | null
  field: string
  read: IdSet
  write: IdSet
  removed: boolean
}

export function maskDraftOf(m: unknown): MaskDraft {
  const o = isObj(m) ? m : {}
  return { id: `m${++seq}`, orig: isObj(m) ? m : null, field: typeof o.field === "string" ? o.field : "", read: maskIds(o.read), write: maskIds(o.write), removed: false }
}

/** A mask the server returned on a field `schema` doesn't have (own keys only: `constructor` is a valid field key). */
export const isUnknownField = (m: MaskDraft, schema: Obj): boolean => m.orig !== null && !Object.hasOwn(properties(schema), m.field)

/**
 * The full `masks` list of a save. Every mask is in it, edited or not; only one the admin removed
 * is left out. An unedited mask goes back exactly as read, so a hidden field is never exposed.
 */
export function masksOf(drafts: readonly MaskDraft[]): unknown[] {
  return drafts.filter((m) => !m.removed).map((m) => {
    const edited = m.orig === null || !same(maskIds(m.orig.read), m.read) || !same(maskIds(m.orig.write), m.write) || m.orig.field !== m.field
    return edited ? { ...(m.orig ?? {}), field: m.field, read: m.read, write: m.write } : m.orig
  })
}

/** True when `write` names someone `read` does not: the server refuses it. */
export function writeOutsideRead(m: { read: IdSet; write: IdSet }): boolean {
  return m.write.groups.some((g) => !m.read.groups.includes(g)) || m.write.users.some((u) => !m.read.users.includes(u))
}

/** "Masked" tags of the fields page: every field some mask names. */
export const maskedFields = (masks: unknown): Set<string> => new Set((Array.isArray(masks) ? masks : []).map((m) => (isObj(m) && typeof m.field === "string" ? m.field : "")).filter(Boolean))
