import { Link } from "@tanstack/react-router"
import { useInfiniteQuery } from "@tanstack/react-query"
import { Button, Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@nava/ui"
import { ShapesIcon } from "lucide-react"

import { useApi } from "~/api/context"
import { signIn } from "~/auth/session"
import { useT } from "~/i18n/i18n"
import { isBlocking } from "~/states/blocking"
import { ApiErrorState, Spinner, StatePanel } from "~/states/states"
import { AdminNav } from "./approvalUi"
import { useTenantId } from "./common"

export function TypesList() {
  const t = useT()
  const api = useApi()
  const tenant = useTenantId()
  const q = useInfiniteQuery({
    queryKey: ["admin", "types", tenant],
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) => api.entityTypes.list({ limit: 50, ...(pageParam ? { cursor: pageParam } : {}) }),
    getNextPageParam: (last) => last.next_cursor ?? undefined,
  })
  const newButton = (
    <Button render={<Link to="/admin/types/new" />}>{t("admin.types.new")}</Button>
  )
  if (q.isPending) return <Spinner />
  if (isBlocking(q.error, q.data !== undefined)) return <ApiErrorState error={q.error} onRetry={() => void q.refetch()} onSignIn={() => void signIn("/admin")} />
  const items = q.data?.pages.flatMap((p) => p.items) ?? []
  return (
    <div className="flex flex-col gap-4">
      <AdminNav current="types" />
      <div className="flex items-center justify-between">
        <h1 className="text-xl font-semibold">{t("admin.types.title")}</h1>
        {newButton}
      </div>
      {items.length === 0 ? (
        <StatePanel testId="types-empty" icon={<ShapesIcon className="size-10" />} title={t("admin.types.empty.title")} body={t("admin.types.empty.body")} />
      ) : (
        <Table aria-label={t("admin.types.title")} data-testid="types-list">
          <TableHeader>
            <TableRow>
              <TableHead>{t("admin.types.col.name")}</TableHead>
              <TableHead>{t("admin.types.col.key")}</TableHead>
              <TableHead>{t("admin.types.col.prefix")}</TableHead>
              <TableHead>{t("admin.types.col.version")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {items.map((i) => (
              <TableRow key={i.key}>
                <TableCell>
                  <Link to="/admin/types/$key" params={{ key: i.key }} className="font-medium underline">
                    {i.name}
                  </Link>
                </TableCell>
                <TableCell>{i.key}</TableCell>
                <TableCell>{i.number_prefix}</TableCell>
                <TableCell>{i.current_version}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
      {q.hasNextPage ? (
        <Button variant="outline" className="self-start" disabled={q.isFetchingNextPage} onClick={() => void q.fetchNextPage()}>
          {t("admin.loadMore")}
        </Button>
      ) : null}
    </div>
  )
}
