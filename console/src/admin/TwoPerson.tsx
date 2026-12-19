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
import { AdminNav } from "./approvalUi"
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
      <AdminNav current="setting" />
      <h1 className="text-xl font-semibold">{t("approval.setting.title")}</h1>
      {q.isPending ? (
        <Spinner />
      ) : isBlocking(q.error, q.data !== undefined) ? (
        <ApiErrorState error={q.error} onRetry={() => void q.refetch()} onSignIn={() => void signIn("/admin")} />
      ) : (
        <div className="flex flex-col gap-3">
          <p className="text-sm">{t("approval.setting.help")}</p>
          {conflict ? (
            <div role="alert" className="flex flex-col gap-2 rounded-md border border-destructive/40 p-3">
              <p>{t("approval.setting.conflict")}</p>
              <Button type="button" variant="outline" className="self-start" onClick={() => { setConflict(false); void q.refetch() }}>
                {t("approval.setting.reload")}
              </Button>
            </div>
          ) : null}
          {error ? <p role="alert" className="text-sm text-destructive">{error}</p> : null}
          <div className="flex items-center gap-3">
            <button
              type="button"
              role="switch"
              id="two-person-switch"
              aria-checked={enabled === true}
              aria-describedby="two-person-note"
              disabled={busy || (enabled === true && pendingId !== null)}
              onClick={() => void toggle()}
              className="inline-flex h-11 min-w-11 items-center rounded-full border px-1 disabled:opacity-60 aria-checked:bg-primary"
            >
              <span aria-hidden="true" className={`block size-8 rounded-full bg-background shadow transition-transform motion-reduce:transition-none ${enabled ? "translate-x-4" : ""}`} />
            </button>
            <label htmlFor="two-person-switch">{t("approval.setting.switch")}</label>
            <strong data-testid="two-person-state">{enabled ? t("approval.setting.on") : t("approval.setting.off")}</strong>
          </div>
          <p id="two-person-note" className="text-sm text-muted-foreground">{enabled ? t("approval.setting.turnOffNote") : ""}</p>
          {pendingId && enabled ? (
            <div role="status" data-testid="setting-pending" className="flex flex-col gap-1 rounded-md border border-amber-600 p-3">
              <p>{t("approval.setting.pending")}</p>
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
