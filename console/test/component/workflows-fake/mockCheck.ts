// The sample data's `draft:check`: the codes of TICK-1883, "Check and publish". The server's check is the real one;
// this finds enough of each to show every answer. Only the tests use it.
import type { Control, Problem, RecordType } from "~/admin/workflows/client"
import { durationSeconds, getAt } from "~/admin/workflows/form"
import { waysOut, type Step, type WorkflowBody } from "~/admin/workflows/model"
import { STEP_TYPES } from "./stepTypes"

const filled = (v: unknown) => v !== undefined && v !== "" && !(Array.isArray(v) && v.length === 0)

/** The fields a condition tests, with where each is named. */
function tested(node: unknown, pointer: string): Array<[string, unknown]> {
  if (Array.isArray(node)) return node.flatMap((n, i) => tested(n, `${pointer}/${i}`))
  if (node === null || typeof node !== "object") return []
  return Object.entries(node).flatMap(([k, v]) => (k === "field" ? [[`${pointer}/field`, v] as [string, unknown]] : tested(v, `${pointer}/${k}`)))
}

export function checkBody(body: WorkflowBody, type: RecordType | undefined): Problem[] {
  const out: Problem[] = []
  const byKey = new Map<string, Step>()
  const field = (pointer: unknown) => type?.fields.find((f) => `/${f.key}` === pointer)
  const add = (step: string | null, pointer: string, code: string) => out.push({ step, pointer, code })
  if (!type) add(null, "/trigger/entity", "unknown_entity")
  if (!body.steps.some((s) => s.key === body.start)) add(null, "/start", "missing_target")
  // A secret field is refused wherever it is named (ADR-004 R6).
  const secret = (pointer: unknown) => field(pointer)?.kind === "hidden"
  for (const [pointer, name] of tested(body.trigger.when, "/trigger/when")) if (secret(name)) add(null, pointer, "secret_field")

  body.steps.forEach((step, i) => {
    const at = `/steps/${i}`
    if (byKey.has(step.key)) add(step.key, `${at}/key`, "duplicate_key")
    else byKey.set(step.key, step)
    if (step.policy !== undefined) return
    const value = (control: Control, holder: unknown, pointer: string) => {
      const v = getAt(holder, control.path)
      const here = pointer + control.path
      if (control.control === "step") return
      if (control.control === "list") return void (Array.isArray(v) ? v.forEach((item, n) => control.items!.forEach((c) => value(c, item, `${here}/${n}`))) : add(step.key, here, "required"))
      if (control.control === "field_values") {
        const entries = Object.entries((v ?? {}) as Record<string, unknown>)
        // As the API answers an empty `set`.
        if (entries.length === 0) add(step.key, here, "invalid")
        for (const [key, literal] of entries) {
          const f = field(`/${key}`)
          if (!f) add(step.key, `${here}/${key}`, "unknown_field")
          else if (f.kind === "hidden") add(step.key, `${here}/${key}`, "secret_field")
          // A plain text takes an empty one: it clears the field.
          else if (literal === "" && f.clears) continue
          else if (!filled(literal)) add(step.key, `${here}/${key}`, "required")
        }
        return
      }
      if (!filled(v)) return void (control.required ? add(step.key, here, "required") : null)
      if (control.control === "record_field" && !field(v)) add(step.key, here, "unknown_field")
      if (control.control === "record_field" && secret(v)) add(step.key, here, "secret_field")
      if (control.control === "key" && !new RegExp(control.pattern!).test(String(v))) add(step.key, here, "invalid")
      if (control.control === "duration") {
        const seconds = durationSeconds(v)
        if (seconds === null) add(step.key, here, "invalid")
        else if (seconds < control.min_seconds! || seconds > control.max_seconds!) add(step.key, here, "duration_out_of_range")
      }
    }
    STEP_TYPES.find((t) => t.type === step.type)?.form.forEach((c) => value(c, step, at))
  })

  // Ways out that lead nowhere, then one loop (at the line that closes it), then what the start never reaches.
  body.steps.forEach((step, i) => {
    for (const way of waysOut(step)) {
      if (!way.to || !byKey.has(way.to)) add(step.key, `/steps/${i}/${way.id.startsWith("cases/") ? `${way.id}/next` : way.id}`, "missing_target")
    }
  })
  const state = new Map<string, "open" | "done">()
  let looped = false
  const walk = (key: string) => {
    state.set(key, "open")
    for (const way of waysOut(byKey.get(key)!)) {
      if (!way.to || !byKey.has(way.to)) continue
      if (state.get(way.to) === "open" && !looped) {
        looped = true
        add(key, `/steps/${body.steps.findIndex((s) => s.key === key)}/${way.id.startsWith("cases/") ? `${way.id}/next` : way.id}`, "loop")
      } else if (!state.has(way.to)) walk(way.to)
    }
    state.set(key, "done")
  }
  if (byKey.has(body.start)) {
    walk(body.start)
    body.steps.forEach((s, i) => (state.has(s.key) ? null : add(s.key, `/steps/${i}`, "unreachable")))
  }
  return out.slice(0, 100)
}
