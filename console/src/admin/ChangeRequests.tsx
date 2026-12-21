// TICK-1429 (S55, ADR-012-A1 A1-8): the tenant's access change requests.
import * as React from "react"
import { Link } from "@tanstack/react-router"
import { useInfiniteQuery } from "@tanstack/react-query"
import { Button } from "@nava/ui"
import { InboxIcon } from "lucide-react"

import { useApi } from "~/api/context"
import { signIn } from "~/auth/session"
import { useT } from "~/i18n/i18n"
import { TenantDateTime } from "~/i18n/TenantDateTime"
import { isBlocking } from "~/states/blocking"
import { ApiErrorState, Spinner, StatePanel } from "~/states/states"
import { reasonText, statusOf } from "./approval"
import { StatusPill, useAge, useRequesterName, ZoneCaption } from "./approvalUi"
import { useTenantId } from "./common"

const TABS = ["pending", "all", "approved", "rejected", "withdrawn"] as const
type Tab = (typeof TABS)[number]

export function ChangeRequests() {
  const t = useT()
  const api = useApi()
  const tenant = useTenantId()
  const age = useAge()
  const [tab, setTab] = React.useState<Tab>("pending")
  const q = useInfiniteQuery({
    queryKey: ["admin", "access-requests", tenant, "list", tab],
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) => api.accessChangeRequests.list({ ...(tab === "all" ? {} : { state: tab }), ...(pageParam ? { cursor: pageParam } : {}) }),
    getNextPageParam: (last) => last.next_cursor ?? undefined,
  })
  const items = q.data?.pages.flatMap((p) => p.items) ?? []
  const names = useRequesterName(items.map((r) => r.requested_by))
  return (
    <div className="flex max-w-5xl flex-col gap-4">
      <h1 className="text-xl font-semibold">{t("approval.list.title")}</h1>
      <ZoneCaption />
      <div role="tablist" aria-label={t("approval.list.filter")} className="flex flex-wrap gap-2">
        {TABS.map((x) => (
          <Button key={x} type="button" role="tab" id={`req-tab-${x}`} aria-selected={tab === x} aria-controls="req-panel" variant={tab === x ? "default" : "outline"} onClick={() => setTab(x)}>
            {t(`approval.list.tab.${x}`)}
          </Button>
        ))}
      </div>
      <div role="tabpanel" id="req-panel" aria-labelledby={`req-tab-${tab}`} className="flex flex-col gap-3">
        {q.isPending ? (
          <Spinner />
        ) : isBlocking(q.error, q.data !== undefined) ? (
          <ApiErrorState error={q.error} onRetry={() => void q.refetch()} onSignIn={() => void signIn("/admin")} />
        ) : items.length === 0 ? (
          <StatePanel testId="requests-empty" icon={<InboxIcon className="size-10" />} title={t("approval.list.empty.title")} body={t("approval.list.empty.body")}>
            <Button variant="outline" render={<Link to="/admin" />}>
              {t("approval.list.empty.link")}
            </Button>
          </StatePanel>
        ) : (
          <ul className="flex flex-col gap-2" data-testid="requests-list">
            {items.map((r) => {
              const status = statusOf(r)
              const open = status === "pending"
              return (
                <li key={r.id} data-testid={`request-${r.id}`} className="flex flex-wrap items-center gap-3 rounded-md border bg-card p-3">
                  <div className="flex min-w-0 flex-1 flex-col gap-1">
                    <strong>{r.kind === "acl" ? t("approval.list.summary.acl", { type: r.entity_type ?? "", base: r.base_acl_version ?? 0 }) : t("approval.list.summary.setting")}</strong>
                    {r.reasons[0] ? <span className="text-sm" data-testid={`reason-${r.id}`}>{reasonText(t, r.reasons[0], (n) => ((r.document as { policies?: { name: string }[] } | null)?.policies ?? [])[n]?.name)}</span> : null}
                    <span className="text-sm text-muted-foreground">
                      {t("approval.list.requestedBy", { name: names.nameOf(r.requested_by) })} · {t("approval.list.age", { age: age(r.created_at) })} · {t("approval.list.expires")} <TenantDateTime value={r.expires_at} />
                    </span>
                  </div>
                  <StatusPill status={status} />
                  {status === "stale" || status === "expired" ? <span className="text-sm text-muted-foreground">{t("approval.status.notApprovable")}</span> : null}
                  <Link to="/admin/access-change-requests/$id" params={{ id: r.id }} className="text-sm underline" aria-label={`${open ? t("approval.list.review") : t("approval.list.view")}: ${r.kind === "acl" ? (r.entity_type ?? "") : t("approval.list.summary.setting")}`}>
                    {open ? t("approval.list.review") : t("approval.list.view")}
                  </Link>
                </li>
              )
            })}
          </ul>
        )}
        {q.hasNextPage ? (
          <Button variant="outline" className="self-start" disabled={q.isFetchingNextPage} onClick={() => void q.fetchNextPage()}>
            {t("approval.list.more")}
          </Button>
        ) : null}
      </div>
    </div>
  )
}
