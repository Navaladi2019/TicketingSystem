// TICK-1429: the small pieces the change-request screens share.
import { Link } from "@tanstack/react-router"

import { useI18n, useT } from "~/i18n/i18n"
import { useMe } from "~/hooks/useMe"
import { usePrincipalNames } from "~/hooks/usePrincipalNames"
import { statusOf, type RequestStatus } from "./approval"
import { openCount, usePendingRequests } from "./requests"
import type { AccessChangeRequest } from "@nava/sdk"

/** The admin's second-level links, with the number of requests waiting. */
export function AdminNav({ current }: { current: "types" | "requests" | "setting" }) {
  const t = useT()
  const pending = usePendingRequests()
  const n = pending.data ? openCount(pending.data.items) : 0
  const link = "rounded-md px-2 py-1 text-sm underline-offset-4 hover:underline aria-[current=page]:font-semibold aria-[current=page]:underline"
  return (
    <nav aria-label={t("admin.nav.label")} className="flex flex-wrap items-center gap-3 border-b pb-2">
      <Link to="/admin" className={link} aria-current={current === "types" ? "page" : undefined}>
        {t("approval.nav.types")}
      </Link>
      <Link to="/admin/access-change-requests" className={link} aria-current={current === "requests" ? "page" : undefined}>
        {t("approval.nav.requests")}
        {n > 0 ? (
          <span className="ml-2 rounded-full border px-2 text-xs" data-testid="pending-count">
            {pending.data?.more ? t("approval.nav.pendingMore", { n }) : t("approval.nav.pending", { n })}
          </span>
        ) : null}
      </Link>
      <Link to="/admin/settings/two-person" className={link} aria-current={current === "setting" ? "page" : undefined}>
        {t("approval.nav.setting")}
      </Link>
    </nav>
  )
}

export function StatusPill({ status }: { status: RequestStatus }) {
  const t = useT()
  const tone = status === "pending" ? "border-border" : status === "approved" ? "border-green-600 text-green-800" : status === "stale" || status === "expired" ? "border-amber-600 text-amber-900" : "border-border text-muted-foreground"
  return <span className={`inline-flex items-center rounded-md border px-2 py-0.5 text-xs ${tone}`}>{t(`approval.status.${status}`)}</span>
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
