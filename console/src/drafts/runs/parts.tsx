// The run page's failure sentences and short time.
import * as React from "react"

import { useDisplayTimeZone } from "~/hooks/useDisplayTimeZone"
import { useI18n } from "~/i18n/i18n"
import type { DraftMessageId, DraftTranslate } from "../i18n"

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
