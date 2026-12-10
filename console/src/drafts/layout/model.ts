// The layout editing model: pure functions over ADR-014 `Layout`. Every move the screen offers, by drag or by
// button, goes through here, so both paths give the same result (WCAG 2.5.7). Checks are ADR-014 L2.
import type { FieldDef, Layout, LayoutProblem } from "./types"

export const MAX_PINNED = 6
export const MAX_SECTIONS = 50

export type Target = { to: "pinned" } | { to: "section"; key: string } | { to: "unplaced" }

export const emptyLayout = (): Layout => ({ format: 1, pinned: [], sections: [], portal: { fields: [], steps: [] } })

/** Portal steps follow the sections: a section is a step when it holds a portal field. */
function derive(l: Layout): Layout {
  const placed = new Set([...l.pinned, ...l.sections.flatMap((s) => s.fields)])
  const fields = l.portal.fields.filter((f) => placed.has(f))
  const inPortal = new Set(fields)
  return { ...l, portal: { fields, steps: l.sections.filter((s) => s.fields.some((f) => inPortal.has(f))).map((s) => s.key) } }
}

export const normalise = derive

export const placedKeys = (l: Layout) => new Set([...l.pinned, ...l.sections.flatMap((s) => s.fields)])
export const unplaced = (l: Layout, fields: FieldDef[]) => fields.filter((f) => !placedKeys(l).has(f.key))

function strip(l: Layout, key: string): Layout {
  return { ...l, pinned: l.pinned.filter((k) => k !== key), sections: l.sections.map((s) => ({ ...s, fields: s.fields.filter((k) => k !== key) })) }
}

/** Move a field to the pinned bar, a section or out of the layout. Null when the target is not allowed (pinned bar full, no such section). */
export function moveField(l: Layout, key: string, target: Target, fields: FieldDef[], index?: number): Layout | null {
  const def = fields.find((f) => f.key === key)
  if (!def) return null
  if (target.to === "pinned" && !l.pinned.includes(key) && l.pinned.length >= MAX_PINNED) return null
  if (target.to === "section" && !l.sections.some((s) => s.key === target.key)) return null
  const was = placedKeys(l).has(key)
  let next = strip(l, key)
  if (target.to === "pinned") next = { ...next, pinned: [...next.pinned, key] }
  else if (target.to === "section")
    next = { ...next, sections: next.sections.map((s) => (s.key === target.key ? { ...s, fields: insert(s.fields, key, index) } : s)) }
  // A field placed for the first time reaches the portal when it must (required, not a fixed column).
  const portal = target.to === "unplaced" ? next.portal.fields.filter((k) => k !== key) : !was && def.required && !def.fixed && !next.portal.fields.includes(key) ? [...next.portal.fields, key] : next.portal.fields
  return derive({ ...next, portal: { ...next.portal, fields: portal } })
}

const insert = (list: string[], key: string, at?: number) => (at === undefined ? [...list, key] : [...list.slice(0, at), key, ...list.slice(at)])

/** Move a field one place up or down inside its pinned bar or section. Null at either end. */
export function nudgeField(l: Layout, key: string, dir: -1 | 1): Layout | null {
  const swap = (list: string[]) => {
    const i = list.indexOf(key)
    const j = i + dir
    if (i < 0 || j < 0 || j >= list.length) return null
    const out = [...list]
    ;[out[i], out[j]] = [out[j]!, out[i]!]
    return out
  }
  const pin = swap(l.pinned)
  if (pin) return derive({ ...l, pinned: pin })
  for (const s of l.sections) {
    const moved = s.fields.includes(key) ? swap(s.fields) : null
    if (moved) return derive({ ...l, sections: l.sections.map((x) => (x === s ? { ...s, fields: moved } : x)) })
  }
  return null
}

export function moveSection(l: Layout, key: string, dir: -1 | 1): Layout | null {
  const i = l.sections.findIndex((s) => s.key === key)
  const j = i + dir
  if (i < 0 || j < 0 || j >= l.sections.length) return null
  const sections = [...l.sections]
  ;[sections[i], sections[j]] = [sections[j]!, sections[i]!]
  return derive({ ...l, sections })
}

/** Drop a section onto another one (drag): it takes that section's place, so onto the next one swaps them.
 *  `onto` null drops it after the last section. */
export function moveSectionBefore(l: Layout, key: string, onto: string | null): Layout | null {
  const from = l.sections.findIndex((s) => s.key === key)
  const to = onto === null ? l.sections.length - 1 : l.sections.findIndex((s) => s.key === onto)
  if (from < 0 || to < 0 || from === to) return null
  const sections = [...l.sections]
  const [s] = sections.splice(from, 1)
  sections.splice(to, 0, s!)
  return derive({ ...l, sections })
}

export const sectionKey = (title: string, taken: string[]) => {
  const base = title.toLowerCase().replace(/[^a-z0-9]+/g, "_").replace(/^_+|_+$/g, "").replace(/^[^a-z]+/, "").slice(0, 36) || "section"
  let key = base
  for (let n = 2; taken.includes(key); n++) key = `${base}_${n}`
  return key
}

export function addSection(l: Layout, title: string): Layout | null {
  const t = title.trim()
  if (!t || t.length > 80 || l.sections.length >= MAX_SECTIONS) return null
  return derive({ ...l, sections: [...l.sections, { key: sectionKey(t, l.sections.map((s) => s.key)), title: t, fields: [] }] })
}

export function setPortal(l: Layout, key: string, on: boolean): Layout {
  const fields = on ? (l.portal.fields.includes(key) ? l.portal.fields : [...l.portal.fields, key]) : l.portal.fields.filter((k) => k !== key)
  return derive({ ...l, portal: { ...l.portal, fields } })
}

/** ADR-014 L2, client side. The server repeats every check and answers 422 invalid_layout with the pointer. */
export function validate(l: Layout, fields: FieldDef[]): LayoutProblem[] {
  const out: LayoutProblem[] = []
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
    if (!/^[a-z][a-z0-9_]{0,40}$/.test(s.key)) out.push({ pointer: `/sections/${i}/key`, message: "invalid section key" })
    if (keys.has(s.key)) out.push({ pointer: `/sections/${i}/key`, message: "duplicate section key" })
    keys.add(s.key)
    if (s.title.length < 1 || s.title.length > 80) out.push({ pointer: `/sections/${i}/title`, message: "title must be 1 to 80 characters" })
    s.fields.forEach((k, j) => place(k, `/sections/${i}/fields/${j}`))
  })
  const portal = new Set(l.portal.fields)
  l.portal.fields.forEach((k, i) => known.has(k) || out.push({ pointer: `/portal/fields/${i}`, message: `${k} is not a property of this type` }))
  for (const f of fields) if (f.required && !f.fixed && !f.default && !portal.has(f.key)) out.push({ pointer: "/portal/fields", message: `${f.key} is required, so it must be in the portal` })
  const steps = new Set<string>()
  l.portal.steps.forEach((k, i) => {
    if (!keys.has(k) || steps.has(k)) out.push({ pointer: `/portal/steps/${i}`, message: "steps list existing section keys once each" })
    steps.add(k)
  })
  const inStep = new Set(l.sections.filter((s) => steps.has(s.key)).flatMap((s) => s.fields))
  for (const k of portal) if (!inStep.has(k) && !l.pinned.includes(k)) out.push({ pointer: "/portal/fields", message: `${k} is in the portal but in no portal step` })
  return out
}
