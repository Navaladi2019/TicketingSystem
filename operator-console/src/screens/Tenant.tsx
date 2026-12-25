import * as React from "react"
import { useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import { Button, Skeleton } from "@nava/ui"
import { BanIcon, InfoIcon, TriangleAlertIcon } from "lucide-react"

import { useApi } from "~/api/context"
import { isTenantState, type AuditEntry } from "~/api/operator"
import { useT, type MessageId } from "~/i18n/i18n"
import { actorHasId, formatAge, formatUtc, nameOrNull } from "~/lib/format"
import { CopyButton } from "~/shared/CopyButton"
import { Panel } from "~/shared/Panel"
import { isForbidden, isNotFound } from "~/shared/query"
import { StateBadge } from "~/shared/StateBadge"
import { ReactivateDialog, SuspendDialog } from "./ChangeDialog"

export const tenantKey = (id: string) => ["tenant", id] as const
const auditKey = (id: string) => ["tenant-audit", id] as const

export function Tenant({ id, initialAction, now = Date.now }: { id: string; initialAction?: "suspend" | "reactivate" | undefined; now?: () => number }) {
  const t = useT()
  const api = useApi()
  const qc = useQueryClient()
  const [dialog, setDialog] = React.useState<null | "suspend" | "reactivate">(initialAction ?? null)
  const q = useQuery({ queryKey: tenantKey(id), queryFn: () => api.getTenant(id) })
  const forbidden = isForbidden(q.error)

  const reload = async () => {
    await Promise.all([qc.invalidateQueries({ queryKey: tenantKey(id) }), qc.invalidateQueries({ queryKey: auditKey(id) }), qc.invalidateQueries({ queryKey: ["tenants"] })])
    await qc.refetchQueries({ queryKey: tenantKey(id) })
  }

  if (q.isPending) {
    return (
      <div role="status" aria-busy="true" data-testid="tenant-loading" className="flex flex-col gap-4">
        <span className="sr-only">{t("app.loading")}</span>
        <Skeleton className="h-10 w-72" />
        <Skeleton className="h-28 w-full" />
        <Skeleton className="h-48 w-full" />
      </div>
    )
  }
  if (q.isError) {
    if (forbidden) return null
    return isNotFound(q.error) ? (
      <Panel testId="tenant-notfound" title={t("tenant.notfound.title")} body={t("tenant.notfound.body")}>
        <Link to="/tenants" className="underline">{t("tenant.back")}</Link>
      </Panel>
    ) : (
      <Panel testId="tenant-error" alert title={t("tenant.error.title")} body={t("tenant.error.body")}>
        <Button type="button" variant="outline" onClick={() => void q.refetch()}>{t("tenant.error.retry")}</Button>
      </Panel>
    )
  }

  const { tenant, etag } = q.data
  const name = nameOrNull(tenant.display_name)
  const label = name ?? t("tenant.unnamed")
  return (
    <div className="flex flex-col gap-6">
      <nav aria-label={t("tenant.breadcrumb")} className="text-sm text-[var(--nava-color-text-2)]">
        <Link to="/tenants" className="hover:underline">{t("nav.tenants")}</Link> <span aria-hidden="true">/</span> <span aria-current="page" className="text-[var(--nava-color-text)]">{label}</span>
      </nav>
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div className="flex flex-col gap-2">
          <h1 className="flex flex-wrap items-center gap-3 text-3xl font-semibold">
            <span className={name ? "" : "italic"}>{label}</span>
            <StateBadge state={tenant.state} />
          </h1>
          <div className="flex items-center gap-2">
            <code className="rounded border border-[var(--nava-color-border)] bg-[var(--nava-color-surface-sunken)] px-2 py-1 font-mono text-sm">{tenant.id}</code>
            <CopyButton value={tenant.id} label={t("copy.idOf", { name: label })} text={t("copy.id")} />
          </div>
        </div>
        {tenant.state === "active" ? (
          <Button type="button" variant="destructive" size="lg" onClick={() => setDialog("suspend")}>
            <BanIcon aria-hidden="true" />
            {t("tenant.suspend")}
          </Button>
        ) : tenant.state === "suspended" ? (
          <Button type="button" variant="outline" size="lg" onClick={() => setDialog("reactivate")}>{t("tenant.reactivate")}</Button>
        ) : tenant.state === "abandoned" ? null : (
          <div className="flex flex-col items-end gap-1">
            <Button type="button" variant="outline" size="lg" disabled aria-describedby="finish-first">{t("tenant.suspend")}</Button>
            <span id="finish-first" className="text-sm text-[var(--nava-color-text-2)]">{t("tenant.finishFirst")}</span>
          </div>
        )}
      </header>

      {tenant.state === "provisioning" ? (
        <p role="status" className="rounded-lg border border-[var(--nava-color-warning-border)] bg-[var(--nava-color-warning-subtle)] p-3 text-[var(--nava-color-warning)]">
          {t("tenants.age", { age: formatAge(tenant.created_at, now()) })}. {t("tenant.provisioningNote")}
        </p>
      ) : tenant.state === "abandoned" ? (
        <CancelledNote id={tenant.id} cleanupPending={tenant.cleanup_pending} />
      ) : null}

      <dl className="grid gap-6 rounded-xl border border-[var(--nava-color-border)] p-6 sm:grid-cols-3">
        <div>
          <dt className="text-sm text-[var(--nava-color-text-2)]">{t("tenant.domains")}</dt>
          <dd className="mt-1 flex flex-wrap gap-2">
            {tenant.domains.length === 0 ? t("tenants.noDomains") : tenant.domains.map((d) => (
              <span key={d} className="rounded-full border border-[var(--nava-color-border)] bg-[var(--nava-color-surface-sunken)] px-3 py-0.5 text-sm whitespace-nowrap">{d}</span>
            ))}
          </dd>
        </div>
        <div>
          <dt className="text-sm text-[var(--nava-color-text-2)]">{t("tenant.created")}</dt>
          <dd className="mt-1">{t("tenant.createdValue", { time: formatUtc(tenant.created_at) })}</dd>
        </div>
        <div>
          <dt className="text-sm text-[var(--nava-color-text-2)]">{t("tenant.version")}</dt>
          <dd className="mt-1">{t("tenant.versionValue", { version: tenant.state_version })}</dd>
        </div>
      </dl>

      <History id={id} />

      {dialog === "suspend" && tenant.state === "active" ? <SuspendDialog tenant={tenant} etag={etag} label={label} onClose={() => setDialog(null)} onReload={reload} /> : null}
      {dialog === "reactivate" && tenant.state === "suspended" ? <ReactivateDialog tenant={tenant} etag={etag} label={label} onClose={() => setDialog(null)} onReload={reload} /> : null}
    </div>
  )
}

/** A cancelled setup is final. While its clean-up is pending the note names the command that finishes it; this page never runs it. */
function CancelledNote({ id, cleanupPending }: { id: string; cleanupPending: boolean }) {
  const t = useT()
  if (!cleanupPending) {
    return (
      <div role="status" className="flex gap-3 rounded-lg border border-[var(--nava-color-border)] bg-[var(--nava-color-surface-sunken)] p-3 text-[var(--nava-color-text-2)]">
        <InfoIcon className="mt-0.5 size-5 shrink-0" aria-hidden="true" />
        <div className="min-w-0">
          <p className="font-semibold">{t("tenant.cancelled.title")}</p>
          <p>{t("tenant.cancelled.body")}</p>
        </div>
      </div>
    )
  }
  return (
    <div role="status" className="flex gap-3 rounded-lg border border-[var(--nava-color-warning-border)] bg-[var(--nava-color-warning-subtle)] p-3 text-[var(--nava-color-warning)]">
      <TriangleAlertIcon className="mt-0.5 size-5 shrink-0" aria-hidden="true" />
      <div className="min-w-0">
        <p className="font-semibold">{t("tenant.cleanup.title")}</p>
        <p>{t("tenant.cleanup.body")}</p>
        <code className="mt-2 inline-block max-w-full rounded border border-[var(--nava-color-warning-border)] bg-[var(--nava-color-surface)] px-3 py-2 font-mono text-sm break-words">{`nava-operator tenant abandon ${id} --reason other`}</code>
      </div>
    </div>
  )
}

function change(t: ReturnType<typeof useT>, e: AuditEntry): string {
  const states = (s: string | undefined) => (isTenantState(s) ? t(`state.${s}`) : (s ?? ""))
  if (e.before_state && e.after_state) return t("tenant.history.arrow", { from: states(e.before_state), to: states(e.after_state) })
  if (e.after_state) return t("tenant.history.arrow", { from: t(`tenant.history.${e.action === "create" ? "created" : "updated"}`), to: states(e.after_state) })
  return t(`tenant.history.${e.action === "create" ? "created" : e.action === "delete" ? "deleted" : "updated"}`)
}

function History({ id }: { id: string }) {
  const t = useT()
  const api = useApi()
  const q = useInfiniteQuery({
    queryKey: auditKey(id),
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) => api.listAudit(id, pageParam ? { after: pageParam } : {}),
    getNextPageParam: (last) => last.next_after,
  })
  const forbidden = isForbidden(q.error)
  const entries = q.data?.pages.flatMap((p) => p.entries) ?? []
  const dash = t("tenant.history.none")
  return (
    <section aria-labelledby="history-title" className="rounded-xl border border-[var(--nava-color-border)]">
      <div className="p-6">
        <h2 id="history-title" className="text-xl font-semibold">{t("tenant.history.title")}</h2>
        <p className="text-[var(--nava-color-text-2)]">{t("tenant.history.subtitle")}</p>
      </div>
      {q.isPending ? (
        <div role="status" aria-busy="true" className="p-6 pt-0"><span className="sr-only">{t("app.loading")}</span><Skeleton className="h-24 w-full" /></div>
      ) : q.isError ? (
        <Panel testId="history-error" alert title={t("tenant.history.error")} body="">
          <Button type="button" variant="outline" onClick={() => void q.refetch()}>{t("tenant.history.retry")}</Button>
        </Panel>
      ) : entries.length === 0 ? (
        <Panel testId="history-empty" title={t("tenant.history.empty.title")} body={t("tenant.history.empty.body")} />
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-left">
            <thead className="border-y border-[var(--nava-color-border)] bg-[var(--nava-color-surface-sunken)] text-sm">
              <tr>
                {(["when", "change", "who", "why", "reference"] as const).map((c) => <th key={c} scope="col" className="px-6 py-3 font-semibold">{t(`tenant.history.${c}`)}</th>)}
              </tr>
            </thead>
            <tbody>
              {entries.map((e) => (
                <tr key={e.id} className="border-b border-[var(--nava-color-border)] last:border-b-0">
                  <td className="px-6 py-3 whitespace-nowrap">{formatUtc(e.occurred_at)}</td>
                  <td className="px-6 py-3">
                    <span className="mr-2">{change(t, e)}</span>
                    {isTenantState(e.after_state) ? <StateBadge state={e.after_state} /> : null}
                  </td>
                  <td className="px-6 py-3">
                    {/* The stored actor as it is: the audit log holds no names (ADR-004-A3, A3-13). */}
                    <code className="font-mono text-sm">{e.actor}</code>
                    {actorHasId(e.actor) ? <CopyButton value={e.actor} label={t("copy.actor", { actor: e.actor })} /> : null}
                  </td>
                  <td className="px-6 py-3">{e.reason_code ? reasonText(t, e.reason_code) : dash}</td>
                  <td className="px-6 py-3">{e.reference ? <code className="font-mono text-sm">{e.reference}</code> : dash}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {q.hasNextPage ? (
            <div className="p-4 text-right">
              <Button type="button" variant="outline" disabled={q.isFetchingNextPage} onClick={() => void q.fetchNextPage()}>{t("tenant.history.more")}</Button>
            </div>
          ) : null}
        </div>
      )}
    </section>
  )
}

const KNOWN_REASONS = ["nonpayment", "security", "customer_request", "other", "payment_received", "incident_resolved", "onboarded", "wrong_details", "customer_withdrew", "duplicate"]

/** A known reason code in words; an unknown one as the stored text. */
export function reasonText(t: ReturnType<typeof useT>, code: string): string {
  return KNOWN_REASONS.includes(code) ? t(`reason.${code}` as MessageId) : code
}
