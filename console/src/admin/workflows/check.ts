// The sentence for each code of `draft:check` (Stitch "Problems" b2892d459e5b42e4956e47cd7da28bb7).
import type { MessageId, Translate } from "~/i18n/i18n"
import { isKept, type Control, type Problem, type StepType } from "./client"
import { getAt } from "./form"
import { findStep, notNumber, plainText, targetOf, type Step, type WorkflowBody } from "./model"
import { stepName, typeName, wayName } from "./parts"
import type { RecordField } from "./client"

/** The part of a pointer below its step: "/steps/3/cases/0/next" is "/cases/0/next". */
const below = (pointer: string) => pointer.replace(/^\/steps\/[^/]+/, "")
/** The way out a pointer names: "cases/0" for "/cases/0/next". */
const wayOf = (pointer: string) => below(pointer).slice(1).replace(/^(cases\/\d+)\/next$/, "$1")

/** The label of the control a pointer points at. */
function controlLabel(form: Control[], path: string): string | undefined {
  for (const c of form) {
    if (path === c.path || path.startsWith(`${c.path}/`)) {
      const inner = c.items && controlLabel(c.items, path.slice(c.path.length).replace(/^\/\d+/, ""))
      return inner ?? c.label
    }
  }
  return undefined
}

const PLAIN = ["unreachable", "duplicate_key", "unknown_entity", "entity_change", "entity_type_mismatch", "date_field_required", "not_available", "key"]

/** For a field a step sets and no form can edit: removing it is the one thing to do. */
function removeText(t: Translate, fields: RecordField[], key: string | undefined): string | undefined {
  const field = key === undefined ? undefined : fields.find((f) => f.key === unescaped(key))
  return field && isKept(field) ? t("admin.wf.problem.readOnly", { field: field.label }) : undefined
}

/** No value, a blank text, or a list or an object with nothing in it. */
const isEmpty = (value: unknown) => (typeof value === "object" && value !== null ? Object.keys(value).length === 0 : plainText(value).trim() === "")

/** For a condition that compares with `null`, which a form shows as an empty box (Stitch 8f11687f90144797a7271db1da2efa06). */
function nullText(t: Translate, body: WorkflowBody, step: Step | undefined, pointer: string, fields: RecordField[]): string {
  const start = pointer.startsWith("/trigger/")
  // The condition holds `value`, or a list there, and beside it the name of the field.
  const [, at, item] = /^(.*)\/value(\/\d+)?$/.exec(start ? pointer.slice("/trigger".length) : below(pointer)) ?? []
  const path = at === undefined ? "" : plainText(getAt(start ? body.trigger : step, `${at}/${start ? "path" : "field"}`))
  const key = unescaped(path.split("/")[1] ?? "")
  if (!key) return t("admin.wf.problem.invalid")
  const field = fields.find((f) => f.key === key)?.label ?? key
  if (start) return t(item ? "admin.wf.problem.null_start_list" : "admin.wf.problem.null_start", { field })
  const n = /^\/cases\/(\d+)$/.exec(at!)?.[1]
  if (n === undefined) return t(item ? "admin.wf.problem.null_condition_list" : "admin.wf.problem.null_condition", { field })
  return t(item ? "admin.wf.problem.null_case_list" : "admin.wf.problem.null_case", { field, n: Number(n) + 1 })
}

export function problemText(t: Translate, body: WorkflowBody, labels: Record<string, string>, stepTypes: StepType[], problem: Problem, fields: RecordField[] = []): string {
  const step = problem.step === null ? undefined : findStep(body, problem.step)
  const path = below(problem.pointer)
  // Before "remove": a secret field may be kept, and it needs its own sentence.
  if (problem.code === "secret_field") {
    const start = problem.pointer.startsWith("/trigger/")
    const set = /^\/set\/([^/]+)/.exec(path)?.[1]
    // Elsewhere the pointer ends at the member that names the field, never at its value.
    const key = set !== undefined ? unescaped(set) : plainText(getAt(start ? body.trigger : step, start ? problem.pointer.slice("/trigger".length) : path)).replace(/^\//, "")
    // A start condition may name a member inside the field.
    return t(start ? "admin.wf.problem.secret_start" : "admin.wf.problem.secret_field", { field: fields.find((f) => f.key === key.split("/")[0])?.label ?? key })
  }
  if (problem.code === "null_comparison") return nullText(t, body, step, problem.pointer, fields)
  const remove = removeText(t, fields, /^\/set\/([^/]+)/.exec(path)?.[1])
  if (remove) return remove
  // The API says `invalid` for some settings that are only empty, such as a `set` with no field.
  const empty = problem.code === "invalid" && step !== undefined && path !== "" && isEmpty(getAt(step, path))
  switch (empty ? "required" : problem.code) {
    case "loop": {
      const to = step && targetOf(body, { from: step.key, way: wayOf(problem.pointer) })
      return to ? t("admin.wf.problem.loop", { step: stepName(labels, to) }) : t("admin.wf.problem.invalid")
    }
    case "missing_target":
      return step ? t("admin.wf.problem.missing_target", { way: wayName(t, body, { from: step.key, way: wayOf(problem.pointer) }) }) : t("admin.wf.problem.start")
    case "duration_out_of_range":
      return t("admin.wf.problem.duration_out_of_range")
    case "required": {
      if (step?.type === "wait_signal" && path === "/name") return t("admin.wf.problem.event")
      // A blank value in `set` is named by its field, not by the control that holds every field.
      const set = /^\/set\/(.+)$/.exec(path)?.[1]
      const field = set === undefined ? undefined : fields.find((f) => f.key === unescaped(set))?.label
      const label = field ?? controlLabel(stepTypes.find((x) => x.type === step?.type)?.form ?? [], path)
      return label ? t("admin.wf.problem.required", { field: label }) : t("admin.wf.problem.invalid")
    }
    case "unknown_field": {
      const set = /^\/set\/(.+)$/.exec(path)?.[1]
      const pointed = path.split("/").slice(1).reduce<unknown>((v, p) => (v as Record<string, unknown> | undefined)?.[p], step)
      const name = set ?? plainText(pointed).replace(/^\//, "")
      return name ? t("admin.wf.problem.unknown_field", { field: name }) : t("admin.wf.problem.invalid")
    }
    default:
      return t(PLAIN.includes(problem.code) ? (`admin.wf.problem.${problem.code}` as MessageId) : "admin.wf.problem.invalid")
  }
}

/**
 * The number fields that hold other text. The server doesn't check this, so the check page adds them to its answer,
 * one for each field and place, unless the server already reports that place.
 */
export function numberProblems(t: Translate, body: WorkflowBody, stepTypes: StepType[], fields: RecordField[], reported: Problem[]): Array<Problem & { text: string }> {
  const out: Array<Problem & { text: string }> = []
  const numberField = (key: string) => fields.find((f) => f.key === key && f.kind === "number")
  for (const step of body.steps) {
    const add = (path: string, field: RecordField) => {
      if (!reported.some((p) => p.step === step.key && below(p.pointer) === path)) out.push({ step: step.key, pointer: `/steps/${step.key}${path}`, code: "number", text: t("admin.wf.problem.number", { field: field.label }) })
    }
    const walk = (controls: Control[], holder: unknown, at: string) => {
      for (const c of controls) {
        const value = getAt(holder, c.path)
        const here = at + c.path
        if (c.control === "list") {
          if (Array.isArray(value)) value.forEach((item, i) => walk(c.items ?? [], item, `${here}/${i}`))
        } else if (c.control === "field_values") {
          for (const [key, literal] of Object.entries(value ?? {})) {
            const field = numberField(key)
            if (field && notNumber(literal)) add(`${here}/${key.replace(/~/g, "~0").replace(/\//g, "~1")}`, field)
          }
        } else if (c.control === "record_value") {
          const field = numberField(plainText(getAt(holder, c.field_path!)).slice(1))
          if (field && [value].flat().some(notNumber)) add(here, field)
        }
      }
    }
    walk(stepTypes.find((x) => x.type === step.type)?.form ?? [], step, "")
  }
  return out
}

export interface SecretRow {
  title: string
  text: string
  /** The step "Go to step" opens; "" is the trigger. */
  step?: string
  /** True for "Go to name". */
  name?: boolean
}

const unescaped = (token: string) => token.replace(/~1/g, "/").replace(/~0/g, "~")

/**
 * The one place a `config_secret_in_content` names, in words (specs of the refusal, 2026-12-29). Never the value, the
 * pointer, a key or a name of the draft: the refused value may be part of any of them. Unlike a problem's pointer,
 * `/steps/1` is the second step of the list.
 */
export function secretRow(t: Translate, body: WorkflowBody, stepTypes: StepType[], fields: RecordField[], pointer: string): SecretRow | null {
  const [, root = "", second, ...rest] = pointer.split("/")
  const change = t("admin.wf.secret.setting")
  if (root === "steps") {
    const step = /^\d+$/.test(second ?? "") ? body.steps[Number(second)] : undefined
    if (!step) return null
    // A field a step sets is named by the record type's label, never by its key.
    const label =
      rest[0] === "set" && rest[1] !== undefined
        ? fields.find((f) => f.key === unescaped(rest[1]!))?.label
        : controlLabel(stepTypes.find((x) => x.type === step.type)?.form ?? [], `/${rest.join("/")}`)
    const text = removeText(t, fields, rest[0] === "set" ? rest[1] : undefined) ?? (label ? t("admin.wf.secret.value", { field: label }) : change)
    return { title: typeName(t, step.type), text, step: step.key }
  }
  // The builder can't edit what starts a workflow, so there is no link.
  if (root === "trigger") return { title: t("admin.wf.secret.start"), text: t("admin.wf.secret.layoutText") }
  if (root === "name" && second === undefined) return { title: t("admin.wf.secret.workflowName"), text: t("admin.wf.secret.name"), name: true }
  if (root === "labels" && second !== undefined) {
    const step = findStep(body, unescaped(second))
    return step ? { title: t("admin.wf.secret.stepName"), text: t("admin.wf.secret.stepRename"), step: step.key } : null
  }
  if (root === "result_labels" && second !== undefined) {
    const end = body.steps.find((s) => s.type === "end" && s.result === unescaped(second))
    return { title: t("admin.wf.secret.resultName"), text: t("admin.wf.secret.resultRename"), ...(end ? { step: end.key } : {}) }
  }
  if (root === "layout") return { title: t("admin.wf.secret.layout"), text: t("admin.wf.secret.layoutText") }
  return null
}
