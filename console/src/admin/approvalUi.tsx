// TICK-1429: the small pieces the change-request screens share.
import { useDisplayTimeZone } from "~/hooks/useDisplayTimeZone"
import { useI18n, useT } from "~/i18n/i18n"
import { useMe } from "~/hooks/useMe"
import { usePrincipalNames } from "~/hooks/usePrincipalNames"
import { statusOf, type RequestStatus } from "./approval"
import type { AccessChangeRequest } from "@nava/sdk"

/** The design system's semantic surfaces: a subtle fill with its border (--nava-* tokens). */
const TONES = {
  warning: "border-[var(--nava-color-warning-border)] bg-[var(--nava-color-warning-subtle)]",
  success: "border-[var(--nava-color-success)] bg-[var(--nava-color-success-subtle)]",
  danger: "border-[var(--nava-color-danger)] bg-[var(--nava-color-danger-subtle)]",
  accent: "border-[var(--nava-color-accent)] bg-[var(--nava-color-accent-subtle)]",
  neutral: "border-border bg-card",
} as const
export type Tone = keyof typeof TONES
export const tone = (t: Tone) => TONES[t]

export function StatusPill({ status }: { status: RequestStatus }) {
  const t = useT()
  const kind: Tone = status === "approved" ? "success" : status === "stale" || status === "expired" ? "warning" : status === "pending" ? "accent" : "neutral"
  return <span className={`inline-flex items-center rounded-md border px-2 py-0.5 text-xs font-medium ${tone(kind)}`}>{t(`approval.status.${status}`)}</span>
}

/** "Times are shown in <zone>", under any screen that shows a time. */
export function ZoneCaption() {
  const t = useT()
  const { zone } = useDisplayTimeZone()
  return <p className="text-xs text-muted-foreground">{t("approval.tz", { zone })}</p>
}

export const statusOfRequest = (r: AccessChangeRequest) => statusOf(r)

/** "3 days ago". */
export function useAge() {
  const { locale } = useI18n()
  const rtf = new Intl.RelativeTimeFormat(locale, { numeric: "auto" })
  return (iso: string, now = Date.now()) => {
    const s = Math.round((new Date(iso).getTime() - now) / 1000)
    const abs = Math.abs(s)
    if (abs < 60) return rtf.format(s, "second")
    if (abs < 3600) return rtf.format(Math.round(s / 60), "minute")
    if (abs < 86400) return rtf.format(Math.round(s / 3600), "hour")
    return rtf.format(Math.round(s / 86400), "day")
  }
}

/** A person by name (never an address); the signed-in admin is the one who matters for "you". */
export function useRequesterName(ids: readonly string[]) {
  const me = useMe()
  return usePrincipalNames(ids, me.data?.tenant_id ?? "")
}
