// What the Workflows card and the run page share: the status pill and the words for a state.
import { CircleAlertIcon, CircleCheckIcon, CircleHelpIcon, CirclePlayIcon, CircleStopIcon, HourglassIcon, TriangleAlertIcon } from "lucide-react"

import type { Translate } from "~/i18n/i18n"
import type { Run, RunState } from "./client"

const ICONS = {
  running: CirclePlayIcon,
  waiting: HourglassIcon,
  finished: CircleCheckIcon,
  failed: CircleAlertIcon,
  stopped: CircleStopIcon,
  unknown: CircleHelpIcon,
  needs_attention: TriangleAlertIcon,
  ended: CircleHelpIcon,
}

/** The label of a result, else its key. No result and a hidden one are both null, so they read the same. */
export const resultName = (result: Run["result"]) => (result ? (result.label ?? result.key) : null)

export function stateName(t: Translate, state: RunState, result: Run["result"]): string {
  const name = resultName(result)
  return state === "finished" && name !== null ? t("runs.state.result", { result: name }) : t(`runs.state.${state}`)
}

/** One neutral style; red only for "Failed", amber for "Needs attention". The word says the state, not the colour. */
export function StatusPill({ state, text, icon = false }: { state: RunState; text: string; icon?: boolean }) {
  const Icon = ICONS[state]
  const tone =
    state === "failed" ? "border-transparent bg-nava-danger-subtle text-nava-danger" : state === "needs_attention" ? "border-nava-warning-border bg-nava-warning-subtle text-nava-warning" : "border-transparent bg-muted text-foreground"
  return (
    <span className={`inline-flex min-w-0 max-w-full items-center gap-1 rounded-xl border px-2.5 py-0.5 text-xs font-medium [overflow-wrap:anywhere] ${tone}`}>
      {icon ? <Icon aria-hidden="true" className="size-3.5 shrink-0" /> : null}
      {text}
    </span>
  )
}
