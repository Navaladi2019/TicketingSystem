import * as React from "react"
import { Link } from "@tanstack/react-router"
import { useInfiniteQuery } from "@tanstack/react-query"
import { Button, Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@nava/ui"
import { InboxIcon } from "lucide-react"

import { useApi } from "~/api/context"
import { useMe } from "~/hooks/useMe"
import { TenantDateTime } from "~/i18n/TenantDateTime"
import { useT } from "~/i18n/i18n"
import { ApiErrorState, Spinner, StatePanel } from "~/states/states"
import { signIn } from "~/auth/session"
import { isBlocking } from "~/states/blocking"
import { LIVE, summaryOf, useRaisableTypes, useTypeSchema } from "./data"

function RequestsOfType({ type, userId, tenantId }: { type: string; userId: string; tenantId: string }) {
  const t = useT()
  const api = useApi()
  const schema = useTypeSchema(type)
  const q = useInfiniteQuery({
    queryKey: ["my-requests", tenantId, type, userId],
    initialPageParam: undefined as string | undefined,
    // `requester` is a fixed column of the entity type, filterable without a field index.
    queryFn: ({ pageParam }) => api.records.listPage(type, { filter: { requester: userId }, pageSize: 25, ...(pageParam ? { cursor: pageParam } : {}) }),
    getNextPageParam: (last) => last.next_cursor ?? undefined,
    ...LIVE,
  })
  if (q.isPending) return <Spinner />
  if (isBlocking(q.error, q.data !== undefined)) return <ApiErrorState error={q.error} onRetry={() => void q.refetch()} onSignIn={() => void signIn("/portal")} />
  if (!q.data) return <Spinner />
  const items = q.data.pages.flatMap((p) => p.items)
  if (items.length === 0) {
    return (
      <StatePanel testId="my-requests-empty" icon={<InboxIcon className="size-10" />} title={t("portal.myRequests.empty.title")} body={t("portal.myRequests.empty.body")}>
        <Button render={<Link to="/portal/raise" />}>{t("portal.myRequests.raise")}</Button>
      </StatePanel>
    )
  }
  return (
    <div className="flex flex-col gap-3">
      <Table aria-label={t("portal.myRequests.list")} data-testid="my-requests">
        <TableHeader>
          <TableRow>
            <TableHead>{t("portal.myRequests.col.number")}</TableHead>
            <TableHead>{t("portal.myRequests.col.summary")}</TableHead>
            <TableHead>{t("portal.myRequests.col.state")}</TableHead>
            <TableHead>{t("portal.myRequests.col.updated")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {items.map((r) => (
            <TableRow key={r.id}>
              <TableCell>
                <Link to="/portal/requests/$type/$id" params={{ type, id: r.id }} className="font-medium underline">
                  {r.number}
                </Link>
              </TableCell>
              <TableCell>{summaryOf(schema.data, r.data)}</TableCell>
              <TableCell>{r.state}</TableCell>
              <TableCell>
                <TenantDateTime value={r.updated_at} />
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
      {q.hasNextPage ? (
        <Button variant="outline" className="self-start" disabled={q.isFetchingNextPage} onClick={() => void q.fetchNextPage()}>
          {t("portal.myRequests.more")}
        </Button>
      ) : null}
    </div>
  )
}

/** The portal home: the caller's own requests (`filter[requester]`), cursor-paged, refreshed on focus and every 30 s. */
export function MyRequests() {
  const t = useT()
  const me = useMe()
  const { types, isPending, error, refetch } = useRaisableTypes()
  const [picked, setPicked] = React.useState<string | undefined>()
  if (!me.data || isPending) return <Spinner />
  // A failed load is not "nothing you can raise".
  if (error) return <ApiErrorState error={error} onRetry={refetch} onSignIn={() => void signIn("/portal")} />
  if (types.length === 0) {
    return <StatePanel testId="portal-no-types" icon={<InboxIcon className="size-10" />} title={t("portal.myRequests.noTypes.title")} body={t("portal.myRequests.noTypes.body")} />
  }
  const type = picked ?? types[0]!.key
  return (
    <section data-testid="area-portal" className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-xl font-semibold">{t("portal.myRequests.title")}</h1>
        <div className="flex-1" />
        {types.length > 1 ? (
          <label className="flex items-center gap-2 text-sm">
            {t("portal.myRequests.type")}
            <select className="h-8 rounded-lg border border-input bg-transparent px-2" value={type} onChange={(e) => setPicked(e.target.value)}>
              {types.map((x) => (
                <option key={x.key} value={x.key}>
                  {x.name}
                </option>
              ))}
            </select>
          </label>
        ) : null}
        <Button render={<Link to="/portal/raise" />}>{t("portal.myRequests.raise")}</Button>
      </div>
      <RequestsOfType key={type} type={type} userId={me.data.user_id} tenantId={me.data.tenant_id} />
    </section>
  )
}
