// What the card and the run page share: the status pill, the failure sentences and the short time.
import * as React from "react"
import { CircleAlertIcon, CircleCheckIcon, CircleHelpIcon, CirclePlayIcon, CircleStopIcon, HourglassIcon, TriangleAlertIcon } from "lucide-react"

import { useDisplayTimeZone } from "~/hooks/useDisplayTimeZone"
import { useI18n } from "~/i18n/i18n"
import type { DraftMessageId, DraftTranslate } from "../i18n"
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

export function stateName(t: DraftTranslate, state: RunState, result: Run["result"]): string {
  const name = resultName(result)
  return state === "finished" && name !== null ? t("drafts.runs.state.result", { result: name }) : t(`drafts.runs.state.${state}`)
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

/** The words of internal/workerguard/runclose.go. A code this console does not know reads as `other`. */
export const FAILURE_CODES = [
  "not_found",
  "bad_input",
  "step_invalid",
  "directive_invalid",
  "validation",
  "illegal_transition",
  "forbidden",
  "loop_limit",
  "run_closed",
  "position_refused",
  "timeout",
  "canceled",
  "other",
] as const

export function failureText(t: DraftTranslate, kind: "why" | "short", code: string): string {
  const known = (FAILURE_CODES as readonly string[]).includes(code) ? code : "other"
  return t(`drafts.runs.${kind}.${known}` as DraftMessageId)
}

/** "8 Dec, 09:14" in the display zone, which the page names once (ADR-013 D6). */
export function useShortTime() {
  const { locale } = useI18n()
  const { zone } = useDisplayTimeZone()
  const format = React.useMemo(() => new Intl.DateTimeFormat(locale, { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit", hourCycle: "h23", timeZone: zone }), [locale, zone])
  return { zone, time: (iso: string) => format.format(new Date(iso)) }
}
