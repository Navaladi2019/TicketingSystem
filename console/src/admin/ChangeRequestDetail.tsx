// TICK-1429 (S55, ADR-012-A1 A1-8): one access change request, with approve, reject and withdraw.
import * as React from "react"
import { Link } from "@tanstack/react-router"
import { useQuery, useQueryClient } from "@tanstack/react-query"
import { NavaProblem, type AccessChangeRequest, type AccessEvaluation, type AccessPolicy } from "@nava/sdk"
import { Button } from "@nava/ui"
import { formSchemaOf } from "@nava/forms-core"

import { useApi } from "~/api/context"
import { signIn } from "~/auth/session"
import { useMe } from "~/hooks/useMe"
import { useT } from "~/i18n/i18n"
import { TenantDateTime } from "~/i18n/TenantDateTime"
import { isBlocking } from "~/states/blocking"
import { ApiErrorState, Spinner, StatePanel } from "~/states/states"
import { canDecide, canWithdraw, reasonText, refusalId, statusOf } from "./approval"
import { DiffView, Snapshot } from "./AccessView"
import { StatusPill, tone, useRequesterName, ZoneCaption } from "./approvalUi"
import { useIdempotencyKey, useTenantId } from "./common"
import { properties } from "./model"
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
  // The type's field titles, so the impact reads "Salary (salary)"; the key alone stands in when the type cannot be read.
  const typeKey = r?.kind === "acl" ? (r.entity_type ?? "") : ""
  const type = useQuery({ queryKey: ["admin", "type", tenant, typeKey], enabled: typeKey !== "", staleTime: 60_000, retry: false, queryFn: () => api.entityTypes.get(typeKey) })
  const titles: Record<string, string> = Object.fromEntries(
    Object.entries(properties(formSchemaOf(type.data) as Record<string, unknown>)).flatMap(([k, p]) => {
      const title = (p as { title?: unknown } | null)?.title
      return typeof title === "string" && title ? [[k, title]] : []
    }),
  )
  const names = useRequesterName([r?.requested_by ?? "", r?.decided_by ?? ""].filter(Boolean))
  // What the approver reads against: only a pending, not stale request is compared with the published version.
  const comparing = r !== undefined && r.kind === "acl" && r.state === "pending" && !r.stale && r.document !== null && r.entity_type !== null
  // The impact is asked again now, against the version the request was filed from; never read from the request.
  const evaluable = comparing && status === "pending"
  const impact = useQuery<AccessEvaluation>({
    queryKey: ["admin", "access-requests", tenant, "impact", id],
    enabled: evaluable,
    staleTime: 0,
    retry: false,
    queryFn: () => api.access.evaluate(r!.entity_type!, { document: r!.document, masks: r!.masks ?? [] }, { version: r!.base_acl_version ?? 0 }),
  })
  // The published policy is read fresh: the cache may hold an older version than the one the request was filed against.
  const current = useQuery<AccessPolicy | null>({
    queryKey: ["admin", "access-requests", tenant, "current", r?.entity_type ?? ""],
    enabled: comparing,
    staleTime: 0,
    refetchOnMount: "always",
    queryFn: async () => {
      try {
        return await api.access.get(r!.entity_type!)
      } catch (e) {
        if (e instanceof NavaProblem && e.status === 404) return null
        throw e
      }
    },
  })
  const publishedVersion = current.isSuccess ? (current.data?.version ?? 0) : null
  const versionMatches = publishedVersion !== null && publishedVersion === (r?.base_acl_version ?? 0)
  const refetched = React.useRef(false)
  React.useEffect(() => {
    // A mismatch may be a cached read: ask once more before treating the request as not comparable.
    if (comparing && current.isSuccess && !current.isFetching && !versionMatches && !refetched.current) {
      refetched.current = true
      void current.refetch()
    }
  }, [comparing, current, versionMatches])
  const diffReady = current.isSuccess && !current.isFetching && versionMatches
  const diffFailed = comparing && !current.isFetching && (current.isError || (current.isSuccess && !versionMatches && refetched.current))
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
    // Approve needs the whole picture: the diff and the impact (an acl request); a setting request has neither.
    const ready = r.kind === "setting" || (diffReady && (!evaluable || (impact.isSuccess && impact.data.problems.length === 0)))
    const notReady = r.kind === "acl" && !ready
    const banner = (kind: Parameters<typeof tone>[0], testId: string | undefined, text: string, role: "status" | "alert" = "status") => (
      <p role={role} data-testid={testId} className={`rounded-md border p-3 text-sm ${tone(kind)}`}>
        {text}
      </p>
    )
    body = (
      <div className="flex flex-col gap-4">
        <div className="flex flex-wrap items-center gap-3">
          <h1 className="text-xl font-semibold">{r.kind === "acl" ? t("approval.list.summary.acl", { type: r.entity_type ?? "", base: r.base_acl_version ?? 0 }) : t("approval.list.summary.setting")}</h1>
          {status ? <StatusPill status={status} /> : null}
          <div className="ml-auto flex flex-wrap gap-2">
            {status === "pending" && canDecide(r, mine) ? (
              <Button type="button" disabled={working || notReady} aria-describedby={notReady ? "approve-wait" : undefined} onClick={() => void act("approve")}>
                {t("approval.detail.approve")}
              </Button>
            ) : null}
            {r.state === "pending" && r.requested_by !== mine ? (
              <Button type="button" variant="outline" className="border-[var(--nava-color-danger)] text-[var(--nava-color-danger)]" disabled={working} onClick={() => void act("reject")}>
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
        {status === "pending" && canDecide(r, mine) && notReady ? (
          <p id="approve-wait" className="text-sm text-muted-foreground" data-testid="approve-wait">
            {diffFailed || impact.isError || (impact.isSuccess && impact.data.problems.length > 0) ? t("approval.detail.cannotCheck") : t("approval.detail.waiting")}
          </p>
        ) : null}
        {error ? (
          <div ref={errRef} tabIndex={-1} role="alert" data-testid="decision-error" className={`rounded-md border p-3 text-sm ${tone("danger")}`}>
            {error}
          </div>
        ) : null}
        {status === "approved" ? banner("success", "approved-banner", `${t("approval.detail.approved")} ${r.applied_version !== null ? t("approval.detail.applied", { version: r.applied_version }) : ""}`) : null}
        {status === "rejected" ? banner("neutral", undefined, t("approval.detail.rejected")) : null}
        {status === "withdrawn" ? banner("neutral", undefined, t("approval.detail.withdrawn")) : null}
        {status === "stale" ? banner("warning", "stale-banner", t("approval.detail.stale")) : null}
        {status === "expired" ? banner("warning", "expired-banner", t("approval.detail.expired")) : null}
        {status === "pending" && canWithdraw(r, mine) ? banner("accent", undefined, t("approval.detail.own")) : null}
        <div className="grid gap-6 lg:grid-cols-12">
          <div className="flex min-w-0 flex-col gap-4 lg:col-span-7">
            <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 rounded-md border bg-card p-3 text-sm">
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
            <ZoneCaption />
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
              <section className="flex flex-col gap-2" aria-label={t("approval.detail.diff")}>
                <h2 className="text-lg font-semibold">{t("approval.detail.diff")}</h2>
                {comparing ? (
                  diffReady ? (
                    <DiffView current={current.data ?? null} document={r.document} masks={r.masks ?? []} />
                  ) : diffFailed ? (
                    <>
                      <p role="alert" className="text-sm" data-testid="diff-unavailable">{t("approval.detail.diff.unavailable")}</p>
                      <Snapshot document={r.document} masks={r.masks ?? []} title={t("approval.detail.proposed")} />
                    </>
                  ) : (
                    <Spinner />
                  )
                ) : (
                  <>
                    {r.state === "pending" ? <p className="text-sm text-muted-foreground">{t("approval.detail.diff.stale")}</p> : null}
                    <Snapshot document={r.document} masks={r.masks ?? []} title={t(r.state === "approved" ? "approval.detail.publishedRules" : "approval.detail.proposed")} />
                  </>
                )}
              </section>
            ) : null}
          </div>
          <div className="min-w-0 lg:sticky lg:top-6 lg:col-span-5 lg:self-start">
            {evaluable ? (
              impact.isPending ? <Spinner /> : <ImpactPanel status={impact.isError ? "failed" : "ok"} evaluation={impact.data ?? null} policyName={(n) => policyNames[n]} titles={titles} />
            ) : r.kind === "acl" && (status === "stale" || status === "expired") ? (
              <p className="text-sm text-muted-foreground" data-testid="not-evaluated">{t("approval.detail.notEvaluated")}</p>
            ) : null}
          </div>
        </div>
      </div>
    )
  }
  return (
    <div className="flex max-w-6xl flex-col gap-4">
      {back}
      {body}
    </div>
  )
}
