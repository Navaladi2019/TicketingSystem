import { fieldKind, isRecord, optionsOf, type JsonSchema } from "@nava/forms-core"

/** A state as words: the schema's title for it, else the key with spaces. */
export function statusLabel(state: string, schema: JsonSchema | undefined): string {
  const option = schema ? optionsOf(schema)?.find((o) => o.value === state) : undefined
  if (option && option.label !== state) return option.label
  const words = state.replace(/_/g, " ")
  return words.charAt(0).toUpperCase() + words.slice(1)
}

/** Only an http(s) address a tenant typed becomes a link. */
export function safeLink(value: string): string | undefined {
  try {
    const url = new URL(value)
    return url.protocol === "https:" || url.protocol === "http:" ? value : undefined
  } catch {
    return undefined
  }
}

export function contactHref(value: string): string | undefined {
  return /^[^\s@:/?#]+@[^\s@:/?#]+$/.test(value) ? `mailto:${value}` : safeLink(value)
}

/** "Enter a summary." for the field labelled "Summary". */
export function errorText(label: string): string {
  // "PO number" keeps its capitals: a second capital says the word is an abbreviation.
  const name = /^.\p{Lu}/u.test(label) ? label : label.charAt(0).toLowerCase() + label.slice(1)
  return `Enter ${/^[aeiou]/i.test(name) ? "an" : "a"} ${name}.`
}

/** The system columns a customer never sees as a detail: the state has its own row; the rest name people. */
const OWN_ROW_OR_PEOPLE = ["state", "requester_id", "assignee_id", "assignment_group_id"]
const PEOPLE_KEYS = ["state", "requester", "assignee", "assignment_group"]

export interface TypeView {
  schema: JsonSchema
  fixedColumns: Record<string, string>
}

const properties = (schema: JsonSchema): Record<string, unknown> => (isRecord(schema.properties) ? schema.properties : {})

export function stateSchema({ schema, fixedColumns }: TypeView): JsonSchema | undefined {
  const key = Object.keys(fixedColumns).find((k) => fixedColumns[k] === "state") ?? "state"
  const p = properties(schema)[key]
  return isRecord(p) ? p : undefined
}

/**
 * The property that is a ticket's one-line summary: one named so, else the first one-line text, else the first
 * long text. An outside user's schema comes with its properties in name order, so order alone says nothing.
 */
export function summaryKey({ schema }: TypeView): string | undefined {
  const props = properties(schema)
  const kind = (k: string) => (isRecord(props[k]) ? fieldKind(props[k]) : undefined)
  const keys = Object.keys(props)
  return ["summary", "title", "subject"].find((k) => kind(k) === "text" || kind(k) === "textarea") ?? keys.find((k) => kind(k) === "text") ?? keys.find((k) => kind(k) === "textarea")
}

export function summaryOf(type: TypeView | undefined, data: Record<string, unknown>): string {
  const key = type ? summaryKey(type) : undefined
  const value = key ? data[key] : undefined
  return typeof value === "string" ? value : ""
}

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

/** The keys shown under Details, in schema order: no summary, no state, nothing that names a person. */
export function detailKeys(type: TypeView, data: Record<string, unknown>): string[] {
  const props = properties(type.schema)
  const skip = new Set([summaryKey(type), ...PEOPLE_KEYS, ...Object.keys(type.fixedColumns).filter((k) => OWN_ROW_OR_PEOPLE.includes(type.fixedColumns[k]!))])
  return Object.keys(props).filter((k) => {
    const v = data[k]
    if (skip.has(k) || v === undefined || v === null || v === "") return false
    const p = props[k]
    return !(isRecord(p) && p.format === "uuid") && !(typeof v === "string" && UUID.test(v))
  })
}
