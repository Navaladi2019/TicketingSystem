// The sentence for each code of `draft:check` (Stitch "Problems" b2892d459e5b42e4956e47cd7da28bb7).
import type { DraftMessageId, DraftTranslate } from "../i18n"
import type { Control, Problem, StepType } from "./client"
import { findStep, plainText, targetOf, type WorkflowBody } from "./model"
import { stepName, wayName } from "./parts"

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

export function problemText(t: DraftTranslate, body: WorkflowBody, labels: Record<string, string>, stepTypes: StepType[], problem: Problem): string {
  const step = problem.step === null ? undefined : findStep(body, problem.step)
  const path = below(problem.pointer)
  switch (problem.code) {
    case "loop": {
      const to = step && targetOf(body, { from: step.key, way: wayOf(problem.pointer) })
      return to ? t("drafts.wf.problem.loop", { step: stepName(labels, to) }) : t("drafts.wf.problem.invalid")
    }
    case "missing_target":
      return step ? t("drafts.wf.problem.missing_target", { way: wayName(t, body, { from: step.key, way: wayOf(problem.pointer) }) }) : t("drafts.wf.problem.start")
    case "duration_out_of_range":
      return t("drafts.wf.problem.duration_out_of_range")
    case "required": {
      if (step?.type === "wait_signal" && path === "/name") return t("drafts.wf.problem.event")
      const label = controlLabel(stepTypes.find((x) => x.type === step?.type)?.form ?? [], path)
      return label ? t("drafts.wf.problem.required", { field: label }) : t("drafts.wf.problem.invalid")
    }
    case "unknown_field": {
      const set = /^\/set\/(.+)$/.exec(path)?.[1]
      const pointed = path.split("/").slice(1).reduce<unknown>((v, p) => (v as Record<string, unknown> | undefined)?.[p], step)
      const name = set ?? plainText(pointed).replace(/^\//, "")
      return name ? t("drafts.wf.problem.unknown_field", { field: name }) : t("drafts.wf.problem.invalid")
    }
    default:
      return t(PLAIN.includes(problem.code) ? (`drafts.wf.problem.${problem.code}` as DraftMessageId) : "drafts.wf.problem.invalid")
  }
}
