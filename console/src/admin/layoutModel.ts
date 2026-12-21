// The Layout tab's pure logic (ADR-014 L1, L2, L6): every move, by button or by drag, goes through here, so both
// give the same result (WCAG 2.5.7). Checks are L2; the server repeats every one and answers 422 invalid_layout.
import { fieldKind, isRecord, type JsonSchema, type Kind, type Layout } from "@nava/forms-core"

import { properties, requiredOf, type Obj } from "./model"

export const MAX_PINNED = 6
export const MAX_SECTIONS = 50
export const SECTION_KEY_RE = /^[a-z][a-z0-9_]{0,40}$/
/** The trailing "Other" section's own key: a section of yours may not take it, or it would take the heading. */
export const RESERVED_KEY = "other"

export interface LField {
  key: string
  title: string
  kind: Kind
  required: boolean
  /** Names of the categories that require this field (retired ones too: the server checks every category). */
  requiredIn: string[]
  /** A field a category defines (the "Category field" tag). */
  category: boolean
  /** The property has a default, so L2 does not force it into the portal. */
  hasDefault: boolean
  /** Mapped to a fixed column (state, requester, ...). */
  fixed: boolean
  /** Mapped to `state` or `requester_id`: the only fields the server exempts from "required fields are on the portal" (L2, `checkPortal`). */
  exempt: boolean
  /** A field mask hides it from this admin: it keeps its key in the list and is never drawn in a preview (L4). */
  masked: boolean
}

export interface Lay {
  pinned: string[]
  sections: { key: string; title: string; fields: string[] }[]
  portal: { fields: string[]; steps: string[] }
}

export interface Problem {
  pointer: string
  message: string
  /** The field the problem is about, so its row can show it. */
  key?: string
  /** A field a category requires: counted in the banner. */
  category?: boolean
}

export const EXEMPT_COLUMNS = ["state", "requester_id"]

/** The server's rule (`checkPortal`): required by the schema or by any category, no default, not the state or requester column. */
export const mustBeOnPortal = (f: LField) => !f.exempt && !f.hasDefault && (f.required || f.requiredIn.length > 0)

/** What the tab needs to know about the type's categories (ADR-015). */
export interface CategoryNames {
  /** Required property names per category value. */
  required: Record<string, string[]>
  /** The option label per category value (plain text). */
  labels: Record<string, string>
  /** Properties a category defines. */
  fields: ReadonlySet<string>
}

export const titleOfField = (key: string, p: Obj): string => (typeof p.title === "string" && p.title.trim() ? p.title : key)

/** The type's top-level properties as the tab lists them, in schema order. */
export function fieldsOf(schema: Obj, fixedColumns: Obj, masked: ReadonlySet<string>, cats?: CategoryNames): LField[] {
  const req = requiredOf(schema)
  return Object.entries(properties(schema)).map(([key, raw]) => {
    const p = isRecord(raw) ? (raw as Obj) : {}
    const requiredIn = cats ? Object.entries(cats.required).filter(([, ks]) => ks.includes(key)).map(([c]) => cats.labels[c] ?? c) : []
    return {
      key, title: titleOfField(key, p), kind: fieldKind(p as JsonSchema), required: req.includes(key), requiredIn, category: cats?.fields.has(key) === true,
      hasDefault: p.default !== undefined, fixed: Object.hasOwn(fixedColumns, key), exempt: EXEMPT_COLUMNS.includes(String(fixedColumns[key])), masked: masked.has(key),
    }
  })
}

const placedOf = (l: Lay) => new Set([...l.pinned, ...l.sections.flatMap((s) => s.fields)])
export const unplaced = (l: Lay, fields: LField[]) => fields.filter((f) => !placedOf(l).has(f.key))
export const isPlaced = (l: Lay, key: string) => placedOf(l).has(key)

/** Portal steps follow the sections: a section is a step when it holds a portal field. */
export function normalise(l: Lay): Lay {
  const placed = placedOf(l)
  const fields = [...new Set(l.portal.fields)].filter((f) => placed.has(f))
  const on = new Set(fields)
  return { ...l, portal: { fields, steps: l.sections.filter((s) => s.fields.some((f) => on.has(f))).map((s) => s.key) } }
}

/** `layout: null`: every field in one section in schema order, every field the form can draw on the portal (all switches start on). */
export function startLayout(fields: LField[]): Lay {
  // A field in a fixed column (assignee, ...) stays out unless the server would require it on the portal.
  const place = fields.filter((f) => !f.fixed || mustBeOnPortal(f))
  const drawable = place.filter((f) => f.kind !== "unsupported" || mustBeOnPortal(f))
  return normalise({ pinned: [], sections: [{ key: "details", title: "Details", fields: place.map((f) => f.key) }], portal: { fields: drawable.map((f) => f.key), steps: [] } })
}

/** Reads a published layout. Names the schema does not hold are dropped (forward compatibility). */
export function fromWire(w: Layout, fields: LField[]): Lay {
  const known = new Set(fields.map((f) => f.key))
  const seen = new Set<string>()
  const take = (ks: string[]) => ks.filter((k) => known.has(k) && !seen.has(k) && !!seen.add(k))
  const pinned = take(w.pinned)
  const sections = w.sections.map((s) => ({ key: s.key, title: s.title, fields: take(s.fields) }))
  return normalise({ pinned, sections, portal: { fields: (w.portal?.fields ?? []).filter((k) => known.has(k)), steps: [] } })
}

export function toWire(l: Lay): Obj {
  const n = normalise(l)
  const portal: Obj = { fields: n.portal.fields }
  if (n.portal.steps.length > 0) portal.steps = n.portal.steps
  return { format: 1, pinned: n.pinned, sections: n.sections, portal }
}

export type Target = { to: "pinned" } | { to: "section"; key: string } | { to: "other" }

const strip = (l: Lay, key: string): Lay => ({ ...l, pinned: l.pinned.filter((k) => k !== key), sections: l.sections.map((s) => ({ ...s, fields: s.fields.filter((k) => k !== key) })) })
const insert = (list: string[], key: string, at?: number) => (at === undefined ? [...list, key] : [...list.slice(0, at), key, ...list.slice(at)])

/** Move a field to the pinned bar, a section or out of the layout (into Other). Null when not allowed. */
export function moveField(l: Lay, key: string, target: Target, fields: LField[], index?: number): Lay | null {
  const def = fields.find((f) => f.key === key)
  if (!def) return null
  if (target.to === "pinned" && !l.pinned.includes(key) && l.pinned.length >= MAX_PINNED) return null
  if (target.to === "section" && !l.sections.some((s) => s.key === target.key)) return null
  const was = isPlaced(l, key)
  let next = strip(l, key)
  if (target.to === "pinned") next = { ...next, pinned: [...next.pinned, key] }
  else if (target.to === "section") next = { ...next, sections: next.sections.map((s) => (s.key === target.key ? { ...s, fields: insert(s.fields, key, index) } : s)) }
  // A field placed for the first time reaches the portal when it must (required, no default, not a fixed column).
  const must = !was && mustBeOnPortal(def) && target.to !== "other"
  const portal = must && !next.portal.fields.includes(key) ? [...next.portal.fields, key] : next.portal.fields
  return normalise({ ...next, portal: { ...next.portal, fields: portal } })
}

export const pin = (l: Lay, key: string, fields: LField[]) => moveField(l, key, { to: "pinned" }, fields)

/** Unpin puts the field first in the first section, or into Other when there is none. */
export function unpin(l: Lay, key: string, fields: LField[]): Lay | null {
  const first = l.sections[0]
  return moveField(l, key, first ? { to: "section", key: first.key } : { to: "other" }, fields, 0)
}

/** Move a field one place up or down inside its pinned bar or section. Null at either end. */
export function nudgeField(l: Lay, key: string, dir: -1 | 1): Lay | null {
  const swap = (list: string[]) => {
    const i = list.indexOf(key)
    const j = i + dir
    if (i < 0 || j < 0 || j >= list.length) return null
    const out = [...list]
    ;[out[i], out[j]] = [out[j]!, out[i]!]
    return out
  }
  const pin = swap(l.pinned)
  if (pin) return normalise({ ...l, pinned: pin })
  for (const s of l.sections) {
    const moved = s.fields.includes(key) ? swap(s.fields) : null
    if (moved) return normalise({ ...l, sections: l.sections.map((x) => (x === s ? { ...s, fields: moved } : x)) })
  }
  return null
}

export function moveSection(l: Lay, key: string, dir: -1 | 1): Lay | null {
  const i = l.sections.findIndex((s) => s.key === key)
  const j = i + dir
  if (i < 0 || j < 0 || j >= l.sections.length) return null
  const sections = [...l.sections]
  ;[sections[i], sections[j]] = [sections[j]!, sections[i]!]
  return normalise({ ...l, sections })
}

export const sectionKey = (title: string, taken: string[]) => {
  const base = title.toLowerCase().replace(/[^a-z0-9]+/g, "_").replace(/^_+|_+$/g, "").replace(/^[^a-z]+/, "").slice(0, 36) || "section"
  let key = base
  for (let n = 2; taken.includes(key) || key === RESERVED_KEY; n++) key = `${base}_${n}`
  return key
}

export function addSection(l: Lay, title: string): Lay | null {
  const t = title.trim()
  if (!t || t.length > 80 || l.sections.length >= MAX_SECTIONS) return null
  return normalise({ ...l, sections: [...l.sections, { key: sectionKey(t, l.sections.map((s) => s.key)), title: t, fields: [] }] })
}

/** Rename changes the title only: the key (and so every reference) stays. */
export function renameSection(l: Lay, key: string, title: string): Lay | null {
  const t = title.trim()
  if (!t || t.length > 80 || !l.sections.some((s) => s.key === key)) return null
  return normalise({ ...l, sections: l.sections.map((s) => (s.key === key ? { ...s, title: t } : s)) })
}

/** Removing a section sends its fields to Other (and off the portal). */
export function removeSection(l: Lay, key: string): Lay {
  return normalise({ ...l, sections: l.sections.filter((s) => s.key !== key) })
}

export function setPortal(l: Lay, key: string, on: boolean): Lay {
  const fields = on ? (l.portal.fields.includes(key) ? l.portal.fields : [...l.portal.fields, key]) : l.portal.fields.filter((k) => k !== key)
  return normalise({ ...l, portal: { ...l.portal, fields } })
}

/** "Include as portal step": on puts the section's fields on the portal; off takes them off. */
export function setStep(l: Lay, key: string, on: boolean): Lay {
  const s = l.sections.find((x) => x.key === key)
  if (!s) return l
  const rest = l.portal.fields.filter((k) => !s.fields.includes(k))
  return normalise({ ...l, portal: { ...l.portal, fields: on ? [...rest, ...s.fields] : rest } })
}

export const sameLayout = (a: Lay, b: Lay) => JSON.stringify(toWire(a)) === JSON.stringify(toWire(b))

/** ADR-014 L2, client side. */
export function validate(l: Lay, fields: LField[]): Problem[] {
  const out: Problem[] = []
  const known = new Set(fields.map((f) => f.key))
  const seen = new Set<string>()
  const place = (key: string, pointer: string) => {
    if (!known.has(key)) out.push({ pointer, message: `${key} is not a property of this type` })
    else if (seen.has(key)) out.push({ pointer, message: `${key} is placed twice` })
    seen.add(key)
  }
  if (l.pinned.length > MAX_PINNED) out.push({ pointer: "/pinned", message: `at most ${MAX_PINNED} pinned fields` })
  l.pinned.forEach((k, i) => place(k, `/pinned/${i}`))
  if (l.sections.length > MAX_SECTIONS) out.push({ pointer: "/sections", message: `at most ${MAX_SECTIONS} sections` })
  const keys = new Set<string>()
  l.sections.forEach((s, i) => {
    if (!SECTION_KEY_RE.test(s.key)) out.push({ pointer: `/sections/${i}/key`, message: "invalid section key" })
    if (s.key === RESERVED_KEY) out.push({ pointer: `/sections/${i}/key`, message: `the section key "${RESERVED_KEY}" is reserved for the trailing Other section` })
    if (keys.has(s.key)) out.push({ pointer: `/sections/${i}/key`, message: "duplicate section key" })
    keys.add(s.key)
    if (s.title.length < 1 || s.title.length > 80) out.push({ pointer: `/sections/${i}/title`, message: "title must be 1 to 80 characters" })
    s.fields.forEach((k, j) => place(k, `/sections/${i}/fields/${j}`))
  })
  const portal = new Set(l.portal.fields)
  const placed = placedOf(l)
  for (const f of fields) {
    if (!mustBeOnPortal(f) || portal.has(f.key)) continue
    const why = f.required ? "is required" : `is required in ${f.requiredIn.join(", ")}`
    // An unplaced field cannot be on the portal until it is placed: say how.
    const how = placed.has(f.key) ? "" : " Pin it or move it to a section."
    out.push({ pointer: "/portal/fields", key: f.key, category: !f.required, message: `${f.key} ${why}${f.hasDefault ? "" : " (no default)"}, so it must be on the portal.${how}` })
  }
  return out
}

/** Where a refused publish's pointer lands: the field key it names (shown on its row), else null (shown at the top). */
export function keyOfPointer(pointer: string | undefined, rule: string | undefined, sent: Lay): string | null {
  const p = (pointer ?? "").replace(/^\/definition/, "")
  let m = /^\/layout\/pinned\/(\d+)/.exec(p)
  if (m) return sent.pinned[Number(m[1])] ?? null
  m = /^\/layout\/sections\/(\d+)\/fields\/(\d+)/.exec(p)
  if (m) return sent.sections[Number(m[1])]?.fields[Number(m[2])] ?? null
  m = /^\/layout\/portal\/fields\/(\d+)/.exec(p)
  if (m) return sent.portal.fields[Number(m[1])] ?? null
  if (/^\/layout\/portal\/fields$/.test(p) && rule?.startsWith("required:")) return rule.slice("required:".length)
  return null
}
