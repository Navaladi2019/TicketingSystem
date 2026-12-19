// TICK-1429 (S55, ADR-012-A1 A1-7): the "Two-person approval" setting.
import * as React from "react"
import { Link } from "@tanstack/react-router"
import { useQuery, useQueryClient } from "@tanstack/react-query"
import { NavaProblem, VersionConflict, type TenantAccessTwoPerson } from "@nava/sdk"
import { Button } from "@nava/ui"

import { useApi } from "~/api/context"
import { signIn } from "~/auth/session"
import { useT } from "~/i18n/i18n"
import { isBlocking } from "~/states/blocking"
import { ApiErrorState, Spinner } from "~/states/states"
import { pendingSetting } from "./approval"
import { TenantDateTime } from "~/i18n/TenantDateTime"
import { tone, ZoneCaption } from "./approvalUi"
import { problemOf, useIdempotencyKey, useTenantId } from "./common"
import { usePendingRequests } from "./requests"

export function TwoPerson() {
  const t = useT()
  const api = useApi()
  const qc = useQueryClient()
  const tenant = useTenantId()
  const idem = useIdempotencyKey()
  const [busy, setBusy] = React.useState(false)
  const [error, setError] = React.useState<string | null>(null)
  const [conflict, setConflict] = React.useState(false)
  const [filedNow, setFiledNow] = React.useState<string | null>(null)
  const q = useQuery<TenantAccessTwoPerson>({ queryKey: ["admin", "two-person", tenant], enabled: tenant !== "", queryFn: () => api.tenantSettings.getAccessTwoPerson() })
  // Every pending page is read: the list has no `kind` filter and holds 50 a page.
  const pending = usePendingRequests()
  const open = pendingSetting(pending.data?.items ?? [])
  const pendingId = open?.id ?? filedNow
  const enabled = q.data?.enabled

  async function toggle() {
    if (!q.data) return
    setBusy(true)
    setError(null)
    try {
      if (!q.data.enabled) {
        // On: at once.
        const out = await api.tenantSettings.setAccessTwoPerson(true, { etag: q.data.etag, idempotencyKey: idem.current() })
        qc.setQueryData(["admin", "two-person", tenant], out)
        idem.renew()
      } else {
        // Off: a request another admin approves. A PUT of false would only answer 409 and write nothing.
        const req = await api.accessChangeRequests.fileSetting({ idempotencyKey: idem.current() })
        idem.renew()
        setFiledNow(req.id)
        await qc.invalidateQueries({ queryKey: ["admin", "access-requests"] })
      }
    } catch (e) {
      idem.refused(e)
      if (e instanceof VersionConflict) setConflict(true)
      else setError(problemOf(e).detail)
      if (e instanceof NavaProblem && e.status === 409) void Promise.all([q.refetch(), pending.refetch()])
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="flex max-w-3xl flex-col gap-4">
      <h1 className="text-xl font-semibold">{t("approval.setting.title")}</h1>
      {q.isPending ? (
        <Spinner />
      ) : isBlocking(q.error, q.data !== undefined) ? (
        <ApiErrorState error={q.error} onRetry={() => void q.refetch()} onSignIn={() => void signIn("/admin")} />
      ) : (
        <div className="flex flex-col gap-3">
          <p className="text-sm">{t("approval.setting.help")}</p>
          {conflict ? (
            <div role="alert" className={`flex flex-col gap-2 rounded-md border p-3 ${tone("danger")}`}>
              <p>{t("approval.setting.conflict")}</p>
              <Button type="button" variant="outline" className="self-start" onClick={() => { setConflict(false); void q.refetch() }}>
                {t("approval.setting.reload")}
              </Button>
            </div>
          ) : null}
          {error ? <p role="alert" className="text-sm text-destructive">{error}</p> : null}
          <div className="flex flex-col gap-2 rounded-md border bg-card p-4">
            <div className="flex min-h-11 items-center gap-3">
              <button
                type="button"
                role="switch"
                id="two-person-switch"
                aria-checked={enabled === true}
                aria-describedby="two-person-note"
                disabled={busy || (enabled === true && pendingId !== null)}
                onClick={() => void toggle()}
                // The track is a pill (44 x 24); the button is taller so the hit area is 44 px.
                className="group relative inline-flex h-11 w-14 shrink-0 cursor-pointer items-center justify-center disabled:cursor-not-allowed disabled:opacity-60"
              >
                <span aria-hidden="true" className={`flex h-6 w-11 items-center rounded-full border px-0.5 transition-colors motion-reduce:transition-none ${enabled ? "border-[var(--nava-color-accent)] bg-[var(--nava-color-accent)]" : "border-border bg-secondary"}`}>
                  <span className={`block size-5 rounded-full bg-background shadow transition-transform motion-reduce:transition-none ${enabled ? "translate-x-5" : ""}`} />
                </span>
                <span className="absolute inset-0 rounded-md group-focus-visible:outline group-focus-visible:outline-2 group-focus-visible:outline-offset-2 group-focus-visible:outline-[var(--nava-color-focus)]" aria-hidden="true" />
              </button>
              <label htmlFor="two-person-switch">{t("approval.setting.switch")}</label>
              <strong data-testid="two-person-state">{enabled ? t("approval.setting.on") : t("approval.setting.off")}</strong>
            </div>
            <p id="two-person-note" className="text-sm text-muted-foreground">{enabled ? t("approval.setting.turnOffNote") : ""}</p>
          </div>
          {pendingId && enabled ? (
            <div role="status" data-testid="setting-pending" className={`flex flex-col gap-1 rounded-md border p-3 ${tone("warning")}`}>
              <p>{t("approval.setting.pending")}</p>
              {open ? (
                <>
                  <p className="text-sm">{t("approval.list.expires")} <TenantDateTime value={open.expires_at} /></p>
                  <ZoneCaption />
                </>
              ) : null}
              <Link to="/admin/access-change-requests/$id" params={{ id: pendingId }} className="w-fit text-sm underline">
                {t("approval.setting.view")}
              </Link>
            </div>
          ) : null}
        </div>
      )}
    </div>
  )
}
