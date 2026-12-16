// The ticket page's data and its pure rules (S48, ADR-013 D8): the published state model, the legal next states,
// and how an edit that got a 412 is merged with the record as someone else left it.
import { useQuery } from "@tanstack/react-query"
import { fieldKind, formSchemaOf, isRecord, optionsOf, parseCategories, parseRule, ruleVisible, type Categories, type JsonSchema } from "@nava/forms-core"
import type { components, Me } from "@nava/sdk"

import { useApi } from "~/api/context"
import { areasFor, useMe } from "~/hooks/useMe"
import type { Translate } from "~/i18n/i18n"

export type NavaRecord = components["schemas"]["Record"]

export interface StateModel {
  states: string[]
  transitions: { from: string; to: string }[]
}

/** `EntityTypeVersion.states` is `{initial, states[], transitions[{from, to}]}`; anything else is "no model". */
export function parseStates(v: unknown): StateModel {
  const states = isRecord(v) && Array.isArray(v.states) ? v.states.filter((s): s is string => typeof s === "string") : []
  const transitions =
    isRecord(v) && Array.isArray(v.transitions)
      ? v.transitions.flatMap((t) => (isRecord(t) && typeof t.from === "string" && typeof t.to === "string" ? [{ from: t.from, to: t.to }] : []))
      : []
  return { states, transitions }
}

/** The states the record may move to from `current`: only the published transitions. A masked state ("") has none. */
export function legalNext(m: StateModel, current: string): string[] {
  if (current === "") return []
  return [...new Set(m.transitions.filter((t) => t.from === current).map((t) => t.to))]
}

const RESOLVED = ["resolved", "closed", "cancelled", "canceled"]
/** The state "Resolve" moves to: `resolved` when it is legal, else the first legal closing state. */
export function resolveTarget(m: StateModel, current: string): string | undefined {
  if (RESOLVED.includes(current)) return undefined // already resolved or closed: nothing left to resolve
  const next = legalNext(m, current)
  return RESOLVED.map((s) => next.find((n) => n === s)).find((s) => s !== undefined)
}

/** A property the platform will refuse to change after create (`x-nava-immutable` or `readOnly`): Undo is not offered for it. */
export function isImmutable(schema: JsonSchema | undefined, key: string): boolean {
  const p = isRecord(schema?.properties) ? schema.properties[key] : undefined
  return isRecord(p) && (p["x-nava-immutable"] === true || p.readOnly === true)
}

/** One save: a merge patch on `data` and/or a new state, plus the values the user saw when they made it. */
export interface Change {
  patch: Record<string, unknown>
  state?: string
  /** The value of each touched key (`state` included) in the record the user edited. */
  base: Record<string, unknown>
  /** Whether Undo is offered after it saved. */
  undoable: boolean
}

/** A key's value as the caller reads it: `state` and the group are not plain `data` keys. */
export function valueOf(r: NavaRecord, key: string): unknown {
  if (key === "state") return r.state
  if (key === "assignment_group") return r.assignment_group?.id ?? r.data.assignment_group
  return r.data[key]
}

export const same = (a: unknown, b: unknown) => JSON.stringify(a ?? null) === JSON.stringify(b ?? null)

export const changeKeys = (c: Change): string[] => [...Object.keys(c.patch), ...(c.state !== undefined ? ["state"] : [])]
export const mineOf = (c: Change, key: string): unknown => (key === "state" ? c.state : c.patch[key])

/** The keys where someone else changed the field to a value other than the one the user is saving. */
export function conflictsOf(c: Change, current: NavaRecord): string[] {
  return changeKeys(c).filter((k) => !same(valueOf(current, k), c.base[k]) && !same(valueOf(current, k), mineOf(c, k)))
}

/**
 * The keys of a change that the record does not hold: absent (blank or masked: the server sends neither), or, for the
 * state, `""` (how a masked state arrives). Saving one of them first needs the E5 check (ADR-013-E5-3, E6).
 */
export function missingKeys(c: Change, r: NavaRecord): string[] {
  return changeKeys(c).filter((k) => {
    const v = valueOf(r, k)
    return v === undefined || v === null || (v === "" && (k === "state" || k === "assignment_group"))
  })
}

const BLANK_EDITABLE = ["text", "textarea", "email", "number", "integer", "select", "boolean", "date"]
/** E5-1 (the schema half): a property the page has an edit control for, that is no secret and no rule hides. */
export function blankDrawable(schema: JsonSchema, data: Record<string, unknown>): boolean {
  if (schema["x-nava-secret"] || schema.writeOnly === true) return false
  if (!BLANK_EDITABLE.includes(fieldKind(schema))) return false
  const rule = parseRule(schema)
  return !rule || ruleVisible(rule, data[rule.when.field])
}

/** The change left after the user's choices: "theirs" drops that key; the rest is kept, now based on the current record. */
export function merged(c: Change, current: NavaRecord, choices: Record<string, "mine" | "theirs">): Change | undefined {
  const keep = changeKeys(c).filter((k) => choices[k] !== "theirs")
  if (keep.length === 0) return undefined
  const patch = Object.fromEntries(keep.filter((k) => k !== "state").map((k) => [k, c.patch[k]]))
  return {
    patch,
    ...(keep.includes("state") && c.state !== undefined ? { state: c.state } : {}),
    base: Object.fromEntries(keep.map((k) => [k, valueOf(current, k)])),
    undoable: c.undoable,
  }
}

/** The change that puts the old values back (the Undo PATCH). A key that was absent is cleared with `null`. */
export function reverse(c: Change, saved: NavaRecord): Change {
  const patch: Record<string, unknown> = {}
  for (const k of Object.keys(c.patch)) patch[k] = c.base[k] ?? null
  const state = c.state !== undefined && typeof c.base.state === "string" ? c.base.state : undefined
  return {
    patch,
    ...(state !== undefined ? { state } : {}),
    base: Object.fromEntries(changeKeys(c).map((k) => [k, valueOf(saved, k)])),
    undoable: false,
  }
}

/** The published schema and state model of a type. */
export function useTypeModel(type: string) {
  const api = useApi()
  const me = useMe()
  return useQuery({
    queryKey: ["ticket-type", me.data?.tenant_id, type],
    enabled: me.data !== undefined,
    staleTime: 60_000,
    queryFn: async () => {
      const v = await api.entityTypes.get(type)
      return { schema: formSchemaOf(v), base: (isRecord(v.schema) ? v.schema : {}) as JsonSchema, categories: parseCategories(v.categories) as Categories | undefined, states: parseStates(v.states) }
    },
  })
}

export const PERSON_KEYS = ["assignee", "requester"]

export interface Formatter {
  schema: JsonSchema | undefined
  t: Translate
  nameOf: (id: string) => string
  /** The caller's own groups: another group's name is not known to the console (no group directory). */
  groups: readonly { id: string; path: string }[]
}

/** A value as people read it: names, group paths, Yes/No and option labels, never a raw id. */
export function formatValue(f: Formatter, key: string, value: unknown): string {
  if (value === undefined || value === null || value === "") return "\u2014"
  if (PERSON_KEYS.includes(key) && typeof value === "string") return f.nameOf(value)
  if (key === "assignment_group" && typeof value === "string") {
    const g = f.groups.find((x) => x.id === value)
    return g ? g.path.replace(/^\/+/, "") : f.t("workspace.ticket.group.other")
  }
  if (typeof value === "boolean") return value ? f.t("portal.request.yes") : f.t("portal.request.no")
  const p = isRecord(f.schema?.properties) ? f.schema.properties[key] : undefined
  const opt = isRecord(p) ? optionsOf(p)?.find((o) => o.value === value) : undefined
  if (opt) return opt.label
  return typeof value === "string" || typeof value === "number" ? String(value) : JSON.stringify(value)
}

/**
 * The groups the ticket page's group picker offers and names. A tenant admin (`admins` in their own group paths, as `areasFor`
 * decides) reads the tenant's groups from `GET /groups`; while that loads, or if it fails (403 included), and for everyone
 * else, the caller's own groups are used and a non-admin sends no request (ADR-013-A2 A2-3).
 */
export function useTenantGroups(me: Me | undefined, tenantId: string) {
  const api = useApi()
  const own = me?.group_paths ?? []
  const admin = me !== undefined && areasFor(me, false).includes("admin")
  const q = useQuery({ queryKey: ["tenant-groups", tenantId], enabled: admin, staleTime: 60_000, retry: false, queryFn: () => api.groups.list() })
  const listed = admin && q.data ? q.data : undefined
  return { groups: listed?.items ?? own, truncated: listed?.truncated === true }
}
