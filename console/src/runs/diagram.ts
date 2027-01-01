// What the run diagram draws on a version's steps (specs 2a). Only what the run's answer says: a step that is not in
// it has no status, whether the run hasn't reached it, went another way, or the step is hidden.
import { waysOut, findStep, type WorkflowBody } from "~/admin/workflows/model"
import type { Translate } from "~/i18n/i18n"
import type { RunDetail, RunStep } from "./client"
import { resultName } from "./parts"

export type MarkKind = "done" | "running" | "waiting" | "failed" | "stopped" | "finished" | "attention" | "unknown"

export interface Mark {
  kind: MarkKind
  /** The words on the step, with its time. */
  text: string
  /** The words as they read inside the step's accessible name. */
  spoken: string
}

const lower = (text: string) => text.charAt(0).toLocaleLowerCase() + text.slice(1)

function markOf(t: Translate, run: RunDetail, step: RunStep, time: (iso: string) => string): Mark {
  const make = (kind: MarkKind, words: string, at?: string): Mark => {
    const spoken = at === undefined ? lower(words) : `${lower(words)} ${time(at)}`
    return { kind, spoken, text: at === undefined ? words : t("runs.diagram.at", { words, time: time(at) }) }
  }
  if (step.status === "failed") return make("failed", t("runs.state.failed"), run.ended_at ?? step.at)
  if (step.status === "stopped") return make("stopped", t("runs.state.stopped"), run.ended_at ?? step.at)
  if (step.status === "current") {
    if (run.state === "needs_attention") return make("attention", t("runs.diagram.notFinished"))
    if (step.waiting_until) return make("waiting", t("runs.diagram.waitingUntil", { time: time(step.waiting_until) }))
    if (run.state === "unknown") return make("unknown", t("runs.state.unknown"))
    return run.state === "waiting" ? make("waiting", t("runs.state.waiting")) : make("running", t("runs.state.running"))
  }
  if (step.type !== "end") return make("done", t("runs.diagram.done"), step.at)
  const result = resultName(run.result)
  return make("finished", result === null ? t("runs.state.finished") : t("runs.state.result", { result }), step.at)
}

/** By step key. A step the run passed twice shows the later pass. */
export function stepMarks(t: Translate, run: RunDetail, time: (iso: string) => string): Map<string, Mark> {
  return new Map(run.steps.map((s) => [s.key, markOf(t, run, s, time)]))
}

/** The way out, as the version's body names it. `case` is one word for every case: the API's label has its number. */
function wayId(step: RunStep): string | null {
  if (step.exit !== "case") return step.exit
  const n = /(\d+)$/.exec(step.exit_label ?? "")?.[1]
  return n === undefined ? null : `cases/${Number(n) - 1}`
}

/** A line's id: the step it starts at ("" for the trigger) and the way out. */
export const lineId = (from: string | null, way: string) => `${from ?? ""}/${way}`

/** The lines the run is known to have taken: those between two steps of its answer. Every other line is drawn dashed,
 * also a way out the API gives into a step that is not in the answer. */
export function takenLines(body: WorkflowBody, run: RunDetail): Set<string> {
  const taken = new Set<string>()
  if (run.steps.some((s) => s.key === body.start)) taken.add(lineId(null, "start"))
  for (const s of run.steps) {
    const step = findStep(body, s.key)
    const way = wayId(s)
    const to = step && way !== null ? waysOut(step).find((w) => w.id === way)?.to : undefined
    if (way !== null && run.steps.some((next) => next.key === to)) taken.add(lineId(s.key, way))
  }
  return taken
}
