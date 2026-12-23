import * as React from "react"
import { useInfiniteQuery } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import { Button, buttonVariants, Input, Skeleton } from "@nava/ui"
import { PlusIcon } from "lucide-react"

import { useApi } from "~/api/context"
import type { TenantState, TenantSummary } from "~/api/operator"
import { useT } from "~/i18n/i18n"
import { formatAge, formatUtc, nameOrNull, shortId } from "~/lib/format"
import { CopyButton } from "~/shared/CopyButton"
import { Panel } from "~/shared/Panel"
import { isForbidden } from "~/shared/query"
import { StateBadge } from "~/shared/StateBadge"

export interface TenantsFilter {
  state?: TenantState
  domain?: string
}

const STATES: Array<TenantState> = ["active", "suspended", "provisioning", "abandoned"]

export function Tenants({ filter, onFilter, onSuspend, onReactivate, now = Date.now }: {
  filter: TenantsFilter
  onFilter: (f: TenantsFilter) => void
  onSuspend: (id: string) => void
  onReactivate: (id: string) => void
  now?: () => number
}) {
  const t = useT()
  const api = useApi()
  const [state, setState] = React.useState<string>(filter.state ?? "")
  const [domain, setDomain] = React.useState(filter.domain ?? "")
  const q = useInfiniteQuery({
    queryKey: ["tenants", filter.state ?? "", filter.domain ?? ""],
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) => api.listTenants({ ...filter, ...(pageParam ? { after: pageParam } : {}) }),
    getNextPageParam: (last) => last.next_after,
  })
  const forbidden = isForbidden(q.error)

  const rows: TenantSummary[] = q.data?.pages.flatMap((p) => p.tenants) ?? []
  const filtered = Boolean(filter.state || filter.domain)

  const apply = (e: React.FormEvent) => {
    e.preventDefault()
    onFilter({ ...(state ? { state: state as TenantState } : {}), ...(domain.trim() ? { domain: domain.trim().toLowerCase() } : {}) })
  }

  return (
    <div className="flex flex-col gap-6">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <h1 className="text-3xl font-semibold">{t("tenants.title")}</h1>
          <p className="text-[var(--nava-color-text-2)]">{t("tenants.subtitle")}</p>
        </div>
        <Link to="/onboard" className={buttonVariants({ size: "lg" })}>
          <PlusIcon aria-hidden="true" />
          {t("tenants.onboard")}
        </Link>
      </header>

      <form onSubmit={apply} className="flex flex-wrap items-end gap-4 rounded-xl border border-[var(--nava-color-border)] p-4" role="search">
        <div className="flex flex-col gap-1">
          <label htmlFor="filter-state" className="text-sm font-medium">{t("tenants.filter.state")}</label>
          <select id="filter-state" value={state} onChange={(e) => setState(e.target.value)} className="h-9 min-w-48 rounded-lg border border-input bg-transparent px-2.5 text-sm">
            <option value="">{t("tenants.filter.all")}</option>
            {STATES.map((s) => (
              <option key={s} value={s}>{t(`state.${s}`)}</option>
            ))}
          </select>
        </div>
        <div className="flex min-w-64 flex-1 flex-col gap-1">
          <label htmlFor="filter-domain" className="text-sm font-medium">{t("tenants.filter.domain")}</label>
          <Input id="filter-domain" value={domain} maxLength={253} placeholder={t("tenants.filter.domainPlaceholder")} onChange={(e) => setDomain(e.target.value)} />
        </div>
        <Button type="submit" variant="outline">{t("tenants.filter.apply")}</Button>
      </form>

      {q.isPending ? (
        <div role="status" aria-busy="true" data-testid="tenants-loading" className="flex flex-col gap-3">
          <span className="sr-only">{t("app.loading")}</span>
          {[0, 1, 2, 3].map((i) => <Skeleton key={i} className="h-14 w-full" />)}
        </div>
      ) : q.isError ? (
        forbidden ? null : (
          <Panel testId="tenants-error" alert title={t("tenants.error.title")} body={t("tenants.error.body")}>
            <Button type="button" variant="outline" onClick={() => void q.refetch()}>{t("tenants.error.retry")}</Button>
          </Panel>
        )
      ) : rows.length === 0 ? (
        filtered ? (
          <Panel testId="tenants-nomatch" title={t("tenants.nomatch.title")} body={t("tenants.nomatch.body")}>
            <Button type="button" variant="outline" onClick={() => { setState(""); setDomain(""); onFilter({}) }}>{t("tenants.filter.clear")}</Button>
          </Panel>
        ) : (
          <Panel testId="tenants-empty" title={t("tenants.empty.title")} body={t("tenants.empty.body")}>
            <Link to="/onboard" className={buttonVariants()}>{t("tenants.onboard")}</Link>
          </Panel>
        )
      ) : (
        <div className="overflow-x-auto rounded-xl border border-[var(--nava-color-border)]">
          <table aria-label={t("tenants.table")} className="w-full text-left">
            <thead className="bg-[var(--nava-color-surface-sunken)] text-xs uppercase tracking-wide">
              <tr>
                {(["customer", "domains", "state", "created", "id", "actions"] as const).map((c) => (
                  <th key={c} scope="col" className="px-4 py-3 font-semibold">{t(`tenants.col.${c}`)}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.map((row) => (
                <TenantRow key={row.id} row={row} now={now()} onSuspend={onSuspend} onReactivate={onReactivate} />
              ))}
            </tbody>
          </table>
          <div className="flex items-center justify-between gap-4 border-t border-[var(--nava-color-border)] p-4">
            <span aria-live="polite">{t("tenants.showing", { count: rows.length })}</span>
            {q.isFetchNextPageError ? <span role="alert" className="text-[var(--nava-color-danger)]">{t("tenants.moreFailed")}</span> : null}
            {q.hasNextPage ? (
              <Button type="button" variant="outline" disabled={q.isFetchingNextPage} onClick={() => void q.fetchNextPage()}>
                {q.isFetchingNextPage ? t("tenants.moreLoading") : t("tenants.more")}
              </Button>
            ) : null}
          </div>
        </div>
      )}
    </div>
  )
}

function TenantRow({ row, now, onSuspend, onReactivate }: { row: TenantSummary; now: number; onSuspend: (id: string) => void; onReactivate: (id: string) => void }) {
  const t = useT()
  const name = nameOrNull(row.display_name)
  const label = name ?? t("tenants.unnamed")
  const hintId = `no-suspend-${row.id}`
  return (
    <tr className="border-t border-[var(--nava-color-border)] align-top">
      <th scope="row" className="px-4 py-3 font-normal">
        {/* Plain text: React escapes the name; nothing here is parsed as markup. */}
        <Link to="/tenants/$id" params={{ id: row.id }} className={name ? "font-medium text-[var(--nava-color-accent-text)] underline-offset-2 hover:underline" : "italic text-[var(--nava-color-accent-text)] underline-offset-2 hover:underline"}>
          {label}
        </Link>
      </th>
      <td className="px-4 py-3">
        <ul className="flex flex-wrap items-start gap-1">
          {row.domains.length === 0 ? <li className="text-[var(--nava-color-text-3)]">{t("tenants.noDomains")}</li> : row.domains.map((d) => (
            <li key={d} className="rounded border border-[var(--nava-color-border)] bg-[var(--nava-color-surface-sunken)] px-2 py-0.5 text-sm whitespace-nowrap">{d}</li>
          ))}
        </ul>
      </td>
      <td className="px-4 py-3">
        <StateBadge state={row.state} />
        {row.state === "provisioning" ? <div className="mt-1 text-sm text-[var(--nava-color-text-2)]">{t("tenants.age", { age: formatAge(row.created_at, now) })}</div> : null}
        {row.cleanup_pending ? <div className="mt-1 text-sm text-[var(--nava-color-text-2)]">{t("tenants.cleanupPending")}</div> : null}
      </td>
      <td className="px-4 py-3 whitespace-nowrap">{formatUtc(row.created_at)}</td>
      <td className="px-4 py-3">
        <span className="font-mono text-sm" title={row.id}>{shortId(row.id)}</span>
        <CopyButton value={row.id} label={t("copy.idOf", { name: label })} />
      </td>
      <td className="px-4 py-3 text-right">
        {row.state === "active" ? (
          <Button type="button" variant="destructive" aria-label={`${t("tenants.suspend")} ${label}`} onClick={() => onSuspend(row.id)}>{t("tenants.suspend")}</Button>
        ) : row.state === "suspended" ? (
          <Button type="button" variant="outline" aria-label={`${t("tenants.reactivate")} ${label}`} onClick={() => onReactivate(row.id)}>{t("tenants.reactivate")}</Button>
        ) : (
          <div className="flex flex-col items-end gap-1">
            <Button type="button" variant="outline" disabled aria-disabled="true" aria-describedby={hintId}>{t("tenants.suspend")}</Button>
            <span id={hintId} className="text-sm text-[var(--nava-color-text-2)]">{t(row.state === "abandoned" ? "tenants.cancelled" : "tenants.finishFirst")}</span>
          </div>
        )}
      </td>
    </tr>
  )
}
