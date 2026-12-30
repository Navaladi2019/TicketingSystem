// The sentence for each code of `draft:check` (Stitch "Problems" b2892d459e5b42e4956e47cd7da28bb7).
import type { MessageId, Translate } from "~/i18n/i18n"
import { isKept, type Control, type Problem, type StepType } from "./client"
import { getAt } from "./form"
import { findStep, plainText, targetOf, type WorkflowBody } from "./model"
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

export function problemText(t: Translate, body: WorkflowBody, labels: Record<string, string>, stepTypes: StepType[], problem: Problem, fields: RecordField[] = []): string {
  const step = problem.step === null ? undefined : findStep(body, problem.step)
  const path = below(problem.pointer)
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
