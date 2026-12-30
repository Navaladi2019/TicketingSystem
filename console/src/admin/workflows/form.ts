// What the step forms compute, without React: JSON pointers, durations, result keys and the read-only rule.
import type { Control, StepType } from "./client"
import { hasPointer } from "./model"

export const CONTROLS = ["record_field", "record_value", "field_values", "choice", "duration", "key", "result", "step", "list"]

const parts = (pointer: string) => pointer.split("/").slice(1).map((p) => p.replace(/~1/g, "/").replace(/~0/g, "~"))

export function getAt(value: unknown, pointer: string): unknown {
  return parts(pointer).reduce<unknown>((v, p) => (v !== null && typeof v === "object" ? (v as Record<string, unknown>)[p] : undefined), value)
}

/** A copy with the value at `pointer` replaced; `undefined` removes the property. */
export function setAt<T extends object>(target: T, pointer: string, value: unknown): T {
  const [head, ...rest] = parts(pointer)
  const copy = (Array.isArray(target) ? [...target] : { ...target }) as Record<string, unknown>
  if (rest.length > 0) copy[head!] = setAt((copy[head!] ?? {}) as object, `/${rest.join("/")}`, value)
  else if (value === undefined) delete copy[head!]
  else copy[head!] = value
  return copy as T
}

const known = (c: Control): boolean => CONTROLS.includes(c.control) && (c.items ?? []).every(known)

/** True for a type without a form, a control this console does not know, or a pointer of `read_only_if`. */
export function isReadOnly(step: object, type: StepType | undefined): boolean {
  return !type || !type.form.every(known) || type.read_only_if.some((pointer) => hasPointer(step, pointer))
}

export const UNITS = [
  { unit: "seconds", seconds: 1 },
  { unit: "minutes", seconds: 60 },
  { unit: "hours", seconds: 3600 },
  { unit: "days", seconds: 86400 },
] as const
export type Unit = (typeof UNITS)[number]["unit"]

/** The length of an ISO 8601 duration of the engine's shape (days, hours, minutes, seconds), or null. */
export function durationSeconds(text: unknown): number | null {
  const m = typeof text === "string" ? /^P(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?)?$/.exec(text) : null
  if (!m || m.slice(1).every((v) => v === undefined)) return null
  return Number(m[1] ?? 0) * 86400 + Number(m[2] ?? 0) * 3600 + Number(m[3] ?? 0) * 60 + Number(m[4] ?? 0)
}

/** As the form shows it: the largest unit that says it exactly. */
export function splitDuration(text: unknown): { amount: string; unit: Unit } {
  const seconds = durationSeconds(text)
  if (seconds === null) return { amount: "", unit: "days" }
  const best = seconds === 0 ? UNITS[0] : [...UNITS].reverse().find((u) => seconds % u.seconds === 0)!
  return { amount: String(seconds / best.seconds), unit: best.unit }
}

export function joinDuration(amount: string, unit: Unit): string {
  if (unit === "days") return `P${amount}D`
  return `PT${amount}${unit === "hours" ? "H" : unit === "minutes" ? "M" : "S"}`
}

/** The result key for a label typed on an End step: the same label gives the same key, another label another one. */
export function resultKey(label: string, taken: Record<string, string>): string {
  const slug = label.toLowerCase().replace(/[^a-z0-9]+/g, "_").replace(/^[^a-z]+|_+$/g, "").slice(0, 36) || "result"
  let key = slug
  for (let n = 2; taken[key] !== undefined && taken[key] !== label; n++) key = `${slug}_${n}`
  return key
}
