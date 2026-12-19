// TICK-1429 (S55, ADR-012-A1 A1-8): one access change request, with approve, reject and withdraw.
import * as React from "react"
import { Link } from "@tanstack/react-router"
import { useQuery, useQueryClient } from "@tanstack/react-query"
import { NavaProblem, type AccessChangeRequest, type AccessEvaluation, type AccessPolicy } from "@nava/sdk"
import { Button } from "@nava/ui"

import { useApi } from "~/api/context"
import { signIn } from "~/auth/session"
import { useMe } from "~/hooks/useMe"
import { useT } from "~/i18n/i18n"
import { TenantDateTime } from "~/i18n/TenantDateTime"
import { isBlocking } from "~/states/blocking"
import { ApiErrorState, Spinner, StatePanel } from "~/states/states"
import { canDecide, canWithdraw, diffAccess, reasonText, refusalId, statusOf } from "./approval"
import { AdminNav, StatusPill, useRequesterName } from "./approvalUi"
import { useIdempotencyKey, useTenantId } from "./common"
import { ImpactPanel } from "./ImpactPanel"

export function ChangeRequestDetail({ id }: { id: string }) {
  const t = useT()
  const api = useApi()
  const tenant = useTenantId()
  const me = useMe()
  const qc = useQueryClient()
  const idem = useIdempotencyKey()
  const [error, setError] = React.useState<string | null>(null)
  const [working, setWorking] = React.useState(false)
  const errRef = React.useRef<HTMLDivElement>(null)
  const q = useQuery<AccessChangeRequest>({ queryKey: ["admin", "access-requests", tenant, "one", id], enabled: tenant !== "", queryFn: () => api.accessChangeRequests.get(id) })
  const r = q.data
  const status = r ? statusOf(r) : null
  const names = useRequesterName([r?.requested_by ?? "", r?.decided_by ?? ""].filter(Boolean))
  const evaluable = r !== undefined && r.kind === "acl" && status === "pending" && r.document !== null && r.entity_type !== null
  // The impact is asked again now, against the version the request was filed from; never read from the request.
  const impact = useQuery<AccessEvaluation>({
    queryKey: ["admin", "access-requests", tenant, "impact", id],
    enabled: evaluable,
    staleTime: 0,
    retry: false,
    queryFn: () => api.access.evaluate(r!.entity_type!, { document: r!.document, masks: r!.masks ?? [] }, { version: r!.base_acl_version ?? 0 }),
  })
  const current = useQuery<AccessPolicy | null>({
    queryKey: ["admin", "access-requests", tenant, "current", r?.entity_type ?? ""],
    enabled: r?.kind === "acl" && r.entity_type !== null,
    queryFn: async () => {
      try {
        return await api.access.get(r!.entity_type!)
      } catch (e) {
        if (e instanceof NavaProblem && e.status === 404) return null
        throw e
      }
    },
  })
  React.useEffect(() => {
    if (error) errRef.current?.focus()
  }, [error])

  async function act(verb: "approve" | "reject" | "withdraw") {
    setWorking(true)
    setError(null)
    try {
      await api.accessChangeRequests[verb](id, { idempotencyKey: idem.current() })
      idem.renew()
      await Promise.all([q.refetch(), qc.invalidateQueries({ queryKey: ["admin", "access-requests"] }), qc.invalidateQueries({ queryKey: ["admin", "access"] }), qc.invalidateQueries({ queryKey: ["admin", "access-masks"] })])
    } catch (e) {
      idem.refused(e)
      const mid = e instanceof NavaProblem ? refusalId(e.code) : null
      setError(mid ? t(mid) : t("approval.error.other", { detail: e instanceof Error ? e.message : String(e) }))
      // The request may have moved on meanwhile (expired, decided): show its state.
      void q.refetch()
    } finally {
      setWorking(false)
    }
  }

  const back = (
    <Link to="/admin/access-change-requests" className="w-fit text-sm underline">
      {t("approval.detail.back")}
    </Link>
  )
  let body: React.ReactNode
  if (q.isPending) body = <Spinner />
  else if (q.error instanceof NavaProblem && q.error.status === 404 && !r) body = <StatePanel alert testId="request-missing" icon={null} title={t("approval.detail.notFound")} body="" />
  else if (isBlocking(q.error, r !== undefined) || !r) body = <ApiErrorState error={q.error} onRetry={() => void q.refetch()} onSignIn={() => void signIn("/admin")} />
  else {
    const mine = me.data?.user_id ?? ""
    const policyNames = ((r.document as { policies?: { name: string }[] } | null)?.policies ?? []).map((p) => p.name)
    const diff = r.kind === "acl" && status === "pending" && current.data !== undefined && r.document ? diffAccess(current.data, { document: r.document, masks: r.masks }) : null
    body = (
      <div className="flex flex-col gap-4">
        <div className="flex flex-wrap items-center gap-3">
          <h1 className="text-xl font-semibold">{r.kind === "acl" ? t("approval.list.summary.acl", { type: r.entity_type ?? "", base: r.base_acl_version ?? 0 }) : t("approval.list.summary.setting")}</h1>
          {status ? <StatusPill status={status} /> : null}
        </div>
        {error ? (
          <div ref={errRef} tabIndex={-1} role="alert" data-testid="decision-error" className="rounded-md border border-destructive/40 p-3 text-sm text-destructive">
            {error}
          </div>
        ) : null}
        {status === "approved" ? (
          <p role="status" className="rounded-md border border-green-600 p-3" data-testid="approved-banner">
            {t("approval.detail.approved")} {r.applied_version !== null ? t("approval.detail.applied", { version: r.applied_version }) : ""}
          </p>
        ) : null}
        {status === "rejected" ? <p role="status" className="rounded-md border p-3">{t("approval.detail.rejected")}</p> : null}
        {status === "withdrawn" ? <p role="status" className="rounded-md border p-3">{t("approval.detail.withdrawn")}</p> : null}
        {status === "stale" ? <p role="status" data-testid="stale-banner" className="rounded-md border border-amber-600 p-3">{t("approval.detail.stale")}</p> : null}
        {status === "expired" ? <p role="status" data-testid="expired-banner" className="rounded-md border border-amber-600 p-3">{t("approval.detail.expired")}</p> : null}
        {status === "pending" && canWithdraw(r, mine) ? <p role="status" className="rounded-md border p-3">{t("approval.detail.own")}</p> : null}
        <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 text-sm">
          <dt className="text-muted-foreground">{t("approval.detail.requester")}</dt>
          <dd>{names.nameOf(r.requested_by)}</dd>
          <dt className="text-muted-foreground">{t("approval.detail.filed")}</dt>
          <dd><TenantDateTime value={r.created_at} /></dd>
          <dt className="text-muted-foreground">{t("approval.detail.expires")}</dt>
          <dd><TenantDateTime value={r.expires_at} /></dd>
          {r.state === "approved" && r.decided_by ? (
            <>
              <dt className="text-muted-foreground">{t("approval.detail.publisher")}</dt>
              <dd>{names.nameOf(r.decided_by)}</dd>
            </>
          ) : null}
        </dl>
        {r.kind === "setting" ? <p>{t("approval.detail.settingBody")}</p> : null}
        {r.reasons.length > 0 ? (
          <section className="flex flex-col gap-1" aria-label={t("approval.detail.reasons")}>
            <h2 className="text-lg font-semibold">{t("approval.detail.reasons")}</h2>
            <ul className="list-disc pl-5 text-sm">
              {r.reasons.map((x, i) => (
                <li key={i}>{reasonText(t, x, (n) => policyNames[n])}</li>
              ))}
            </ul>
          </section>
        ) : null}
        {r.kind === "acl" ? (
          <section className="flex flex-col gap-1" aria-label={t("approval.detail.diff")}>
            <h2 className="text-lg font-semibold">{t("approval.detail.diff")}</h2>
            {diff === null ? (
              <ul className="list-disc pl-5 text-sm">{policyNames.map((n) => <li key={n}>{n}</li>)}</ul>
            ) : diff.length === 0 ? (
              <p className="text-sm">{t("approval.detail.diff.none")}</p>
            ) : (
              <ul className="list-disc pl-5 text-sm" data-testid="diff">
                {diff.map((d) => (
                  <li key={`${d.of}-${d.name}`}>{t(`approval.detail.diff.${d.kind}.${d.of}`, { name: d.name })}</li>
                ))}
              </ul>
            )}
          </section>
        ) : null}
        {evaluable ? (
          impact.isPending ? <Spinner /> : <ImpactPanel status={impact.isError ? "failed" : "ok"} evaluation={impact.data ?? null} policyName={(n) => policyNames[n]} />
        ) : r.kind === "acl" && status === "pending" ? null : status === "stale" || status === "expired" ? (
          <p className="text-sm text-muted-foreground" data-testid="not-evaluated">{t("approval.detail.notEvaluated")}</p>
        ) : null}
        <div className="flex gap-2">
          {status === "pending" && canDecide(r, mine) ? (
            <Button type="button" disabled={working} onClick={() => void act("approve")}>
              {t("approval.detail.approve")}
            </Button>
          ) : null}
          {(r.state === "pending" && r.requested_by !== mine) ? (
            <Button type="button" variant="outline" disabled={working} onClick={() => void act("reject")}>
              {t("approval.detail.reject")}
            </Button>
          ) : null}
          {canWithdraw(r, mine) ? (
            <Button type="button" variant="outline" disabled={working} onClick={() => void act("withdraw")}>
              {t("approval.detail.withdraw")}
            </Button>
          ) : null}
        </div>
      </div>
    )
  }
  return (
    <div className="flex max-w-4xl flex-col gap-4">
      <AdminNav current="requests" />
      {back}
      {body}
    </div>
  )
}
