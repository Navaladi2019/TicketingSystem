// The Categories tab's pure logic (S61, ADR-015): what a definition with categories becomes after each edit, and where a
// refused publish shows. No React and no network here. A category's value is also its name. Members of `categories` this
// screen doesn't know are sent back as they were read.
import { isRecord, staffCanFill } from "@nava/forms-core"

import {
  clone, definitionOf, editField, kindSchema, predictCompat, properties, requiredOf, KEY_RE,
  type ApiFieldError, type Compat, type Definition, type FieldEdit, type FieldKind, type Obj,
} from "./model"

export const MAX_CATEGORIES = 50
const IMMUTABLE = "x-nava-immutable"

export type Item = Obj & { properties: Obj; required?: string[]; retired?: boolean }
export type RawCategories = Obj & { format: number; field: string; items: Record<string, Item> }
export interface CategoryDraft extends Definition {
  categories: RawCategories | null
}

/** Own members only: a category or field may be called `constructor`. */
const own = <T>(o: Record<string, T> | undefined, k: string): T | undefined => (o && Object.hasOwn(o, k) ? o[k] : undefined)
const without = <T>(o: Record<string, T>, key: string): Record<string, T> => Object.fromEntries(Object.entries(o).filter(([k]) => k !== key))

export function draftFrom(v: { schema: unknown; fixed_columns: unknown; states: unknown; categories?: unknown }): CategoryDraft {
  const raw = isRecord(v.categories) && typeof v.categories.field === "string" && isRecord(v.categories.items) ? (clone(v.categories) as RawCategories) : null
  return { ...definitionOf(v), categories: raw }
}

/** The body of a publish: never `layout` (the server keeps it) and never `categories: null`. */
export function publishBody(d: CategoryDraft): Obj {
  return { schema: d.schema, fixed_columns: d.fixed_columns, states: d.states, ...(d.categories ? { categories: d.categories } : {}) }
}

/** Top-level shared text drop-downs with no default, rule, secret or write-only flag, or fixed column. */
export function selectorCandidates(d: Definition): string[] {
  return Object.entries(properties(d.schema))
    .filter(
      ([k, p]) =>
        isRecord(p) && p.type === "string" && Array.isArray(p.enum) && p.default === undefined && p["x-nava-rule"] === undefined &&
        !p["x-nava-secret"] && p.writeOnly !== true && !Object.hasOwn(d.fixed_columns, k),
    )
    .map(([k]) => k)
}

/** Picking the selector starts from the published definition: nothing is set up under another one. */
export function chooseSelector(base: CategoryDraft, field: string): CategoryDraft {
  const next = clone(base)
  return { ...next, categories: field ? { format: 1, field, items: {} } : null }
}

const selectorOf = (d: CategoryDraft): Obj => (own(properties(d.schema), d.categories?.field ?? "") as Obj | undefined) ?? {}

export function valuesOf(d: CategoryDraft): string[] {
  const e = selectorOf(d).enum
  return Array.isArray(e) ? e.filter((x): x is string => typeof x === "string") : []
}

export const itemOf = (d: CategoryDraft, name: string): Item | undefined => own(d.categories?.items, name)
export const setUpCount = (d: CategoryDraft): number => Object.keys(d.categories?.items ?? {}).length

/** A value of the published drop-down (`base` has no selector before the first publish, so the draft's names it). */
export const isPublishedValue = (base: CategoryDraft, d: CategoryDraft, name: string): boolean => valuesOf({ ...base, categories: d.categories }).includes(name)

export function categoryNameProblem(d: CategoryDraft, name: string): "empty" | "taken" | null {
  const clean = name.trim()
  if (!clean) return "empty"
  return valuesOf(d).includes(clean) ? "taken" : null
}

function withItem(d: CategoryDraft, name: string, item: Item | undefined): CategoryDraft {
  const next = clone(d)
  if (!next.categories) return next
  const items = next.categories.items
  next.categories.items = item === undefined ? without(items, name) : { ...items, [name]: item }
  return next
}

const itemOrNew = (d: CategoryDraft, name: string): Item => clone(itemOf(d, name) ?? { properties: {} })

function setSelector(d: CategoryDraft, schema: (selector: Obj) => Obj): CategoryDraft {
  const next = clone(d)
  const field = next.categories?.field
  if (field) next.schema.properties = { ...properties(next.schema), [field]: schema(selectorOf(next)) }
  return next
}

/** The drop-down value and its item, in the same publish. */
export function addCategory(d: CategoryDraft, name: string): CategoryDraft {
  const clean = name.trim()
  if (categoryNameProblem(d, clean) !== null || setUpCount(d) >= MAX_CATEGORIES) return d
  return withItem(setSelector(d, (p) => ({ ...p, enum: [...valuesOf(d), clean] })), clean, { properties: {} })
}

/** Only for a category added since the last publish: the value and the item go. */
export function removeCategory(d: CategoryDraft, name: string): CategoryDraft {
  return withItem(setSelector(d, (p) => ({ ...p, enum: valuesOf(d).filter((v) => v !== name) })), name, undefined)
}

export function retire(d: CategoryDraft, name: string): CategoryDraft {
  return withItem(d, name, { ...itemOrNew(d, name), retired: true })
}

export function bringBack(d: CategoryDraft, name: string): CategoryDraft {
  const item = itemOrNew(d, name)
  delete item.retired
  return withItem(d, name, item)
}

// ---------------------------------------------------------------- fields

/** The other categories that have a field of this name, retired ones included. */
export function usedIn(d: CategoryDraft, key: string, except: string): string[] {
  return Object.entries(d.categories?.items ?? {})
    .filter(([name, item]) => name !== except && own(item.properties, key) !== undefined)
    .map(([name]) => name)
}

export function fieldKeyProblem(d: CategoryDraft, category: string, key: string): "pattern" | "shared" | "taken" | null {
  if (!KEY_RE.test(key)) return "pattern"
  if (Object.hasOwn(properties(d.schema), key)) return "shared"
  return own(itemOf(d, category)?.properties, key) !== undefined ? "taken" : null
}

/** The definition of a field some category has. */
export function definitionOfField(d: CategoryDraft, key: string): Obj | undefined {
  const item = Object.values(d.categories?.items ?? {}).find((i) => own(i.properties, key) !== undefined)
  return item ? (item.properties[key] as Obj) : undefined
}

/** A name another category has copies that definition: the server accepts one name only with one definition. */
export function addCategoryField(d: CategoryDraft, category: string, key: string, kind: FieldKind, choices: string[] = []): CategoryDraft {
  const item = itemOrNew(d, category)
  item.properties = { ...item.properties, [key]: clone(definitionOfField(d, key) ?? kindSchema(kind, choices)) }
  return withItem(d, category, item)
}

/** One edit, made in every category that has the field. `required` is not one of them: it is per category. */
export function editCategoryField(d: CategoryDraft, key: string, edit: Omit<FieldEdit, "required">): CategoryDraft {
  let next = d
  for (const name of Object.keys(d.categories?.items ?? {})) {
    const item = itemOrNew(next, name)
    if (own(item.properties, key) === undefined) continue
    item.properties = editField({ schema: { properties: item.properties }, fixed_columns: {}, states: {} }, key, edit).schema.properties as Obj
    next = withItem(next, name, item)
  }
  return next
}

export function setCategoryRequired(d: CategoryDraft, category: string, key: string, on: boolean): CategoryDraft {
  const item = itemOrNew(d, category)
  const rest = requiredOf(item).filter((k) => k !== key)
  if (on) rest.push(key)
  if (rest.length > 0 || item.required !== undefined) item.required = rest
  return withItem(d, category, item)
}

/** Only for a field added since the last publish. An item that the addition alone created goes with it. */
export function removeCategoryField(d: CategoryDraft, base: CategoryDraft, category: string, key: string): CategoryDraft {
  const item = itemOrNew(d, category)
  item.properties = without(item.properties, key)
  if (item.required !== undefined) item.required = item.required.filter((k) => k !== key)
  const untouched =
    itemOf(base, category) === undefined && isPublishedValue(base, d, category) && Object.keys(item.properties).length === 0 &&
    Object.keys(item).every((k) => k === "properties" || (k === "required" && item.required!.length === 0))
  return withItem(d, category, untouched ? undefined : item)
}

export const isPublishedCategory = (base: CategoryDraft, name: string): boolean => itemOf(base, name) !== undefined
export const isPublishedField = (base: CategoryDraft, key: string): boolean => definitionOfField(base, key) !== undefined

/** Whether Required may be turned on: only where staff can always fill the field in. */
export const canRequire = (p: Obj): boolean => staffCanFill(p)

// ---------------------------------------------------------------- the lock

export const isLocked = (d: CategoryDraft): boolean => selectorOf(d)[IMMUTABLE] === true

/** Edits only `x-nava-immutable` on the selector. */
export function setLocked(d: CategoryDraft, on: boolean): CategoryDraft {
  return setSelector(d, (p) => {
    const rest = without(p, IMMUTABLE)
    return on ? { ...rest, [IMMUTABLE]: true } : rest
  })
}

/** The shared editor's prediction; the lock publishes as Compatible either way, so it is left out of the comparison. */
export function compatOf(base: CategoryDraft, d: CategoryDraft): Compat {
  const unlocked = (x: CategoryDraft): Definition => setLocked({ ...x, categories: d.categories }, false)
  return predictCompat(unlocked(base), unlocked(d))
}

// ---------------------------------------------------------------- refusals

export interface Placed {
  category: string
  /** Absent: the message is about the category itself. */
  field?: string
}

const unescape = (s: string) => s.replace(/~1/g, "/").replace(/~0/g, "~")

/** Where a pointer under `/definition/categories/` shows; `null` matches nothing on screen (the top of the page). */
export function placeOf(e: ApiFieldError, d: CategoryDraft): Placed | null {
  const parts = /^\/(?:definition\/)?categories\/items\/(.*)$/.exec(e.pointer ?? "")?.[1]?.split("/").map(unescape)
  if (!parts) return null
  const [category, member, name] = parts
  if (category === undefined || !valuesOf(d).includes(category)) return null
  const item = itemOf(d, category)
  const field = member === "properties" ? name : member === "required" ? item?.required?.[Number(name)] : undefined
  return field !== undefined && own(item?.properties, field) !== undefined ? { category, field } : { category }
}
