import * as React from "react"
import { useInfiniteQuery } from "@tanstack/react-query"
import type { NavaRecord } from "@nava/sdk"
import { Button, Skeleton, Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@nava/ui"

import { useServices, useSession } from "../context"
import { canRaise, LIVE, useKey, useTypeQueries, useTypes } from "../data"
import { merge, type Lane } from "../feed"
import { stateSchema, statusLabel, summaryKey, summaryOf } from "../format"
import { dateTime, t } from "../i18n"
import { Link, paths } from "../router"
import { CARD, Loading, LoadError, StateCard, Title } from "../ui"

type Cursors = Record<string, string | undefined>
type Page = Lane<NavaRecord>[]

/** Every page read so far, per type. */
function lanesOf(pages: readonly Page[]): Page {
  const out = new Map<string, Lane<NavaRecord>>()
  for (const lane of pages.flat()) out.set(lane.type, { type: lane.type, items: [...(out.get(lane.type)?.items ?? []), ...lane.items], next: lane.next })
  return [...out.values()]
}

function useNarrow() {
  return React.useSyncExternalStore(
    (onChange) => {
      const m = window.matchMedia("(max-width: 639px)")
      m.addEventListener("change", onChange)
      return () => m.removeEventListener("change", onChange)
    },
    () => window.matchMedia("(max-width: 639px)").matches,
  )
}

export function TicketsPage() {
  const { api } = useServices()
  const key = useKey()
  const { types, ready, failed, retry } = useTypes()
  const keys = types.map((x) => x.key)
  const details = useTypeQueries(keys)
  // The server lists only the customer's own tickets (ADR-017 D8): the page asks for no filter.
  const q = useInfiniteQuery({
    queryKey: ["tickets", ...key, keys],
    enabled: ready,
    initialPageParam: Object.fromEntries(keys.map((k) => [k, undefined])) as Cursors,
    queryFn: ({ pageParam }): Promise<Page> =>
      Promise.all(
        Object.entries(pageParam).map(async ([type, cursor]) => {
          const page = await api.records.listPage(type, { pageSize: 25, ...(cursor ? { cursor } : {}) })
          return { type, items: page.items, next: page.next_cursor ?? undefined }
        }),
      ),
    getNextPageParam: (_, pages) => {
      const lanes = lanesOf(pages)
      const { more } = merge(lanes)
      return more.length > 0 ? (Object.fromEntries(more.map((type) => [type, lanes.find((l) => l.type === type)!.next])) as Cursors) : undefined
    },
    ...LIVE,
  })

  const broken = failed || details.some((d) => d.isError) || (q.isError && !q.isFetchNextPageError)
  const loading = !broken && (!ready || !q.data || details.some((d) => !d.data))
  const mayRaise = types.some((x) => canRaise(x.caps))
  const rows = broken || loading ? [] : merge(lanesOf(q.data!.pages)).rows

  let content: React.ReactNode
  if (broken) {
    content = (
      <LoadError
        page={false}
        title={t("tickets.error.title")}
        onRetry={() => {
          retry()
          details.forEach((d) => d.isError && void d.refetch())
          if (q.isError) void q.refetch()
        }}
      />
    )
  } else if (loading) {
    content = (
      <Loading label={t("tickets.loading")}>
        <Skeleton className="h-14 w-full" />
        <Skeleton className="h-14 w-full" />
        <Skeleton className="h-14 w-full" />
      </Loading>
    )
  } else if (rows.length === 0 && !q.hasNextPage) {
    content = (
      <StateCard title={t("tickets.empty.title")} {...(mayRaise ? { body: t("tickets.empty.body") } : {})}>
        {mayRaise ? <RaiseLink /> : null}
      </StateCard>
    )
  } else {
    const detail = new Map(keys.map((k, i) => [k, details[i]!.data!]))
    content = <List rows={rows} detail={detail} />
  }
  const empty = !broken && !loading && rows.length === 0 && !q.hasNextPage

  return (
    <div className="flex flex-col gap-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <Title>{t("tickets.title")}</Title>
        {mayRaise && !empty ? <RaiseLink /> : null}
      </div>
      {content}
      {rows.length > 0 && q.hasNextPage ? (
        <Button variant="outline" className="self-start" aria-disabled={q.isFetchingNextPage || undefined} onClick={() => void (q.isFetchingNextPage || q.fetchNextPage())}>
          {t("tickets.more")}
        </Button>
      ) : null}
      {rows.length > 0 ? <Zone /> : null}
    </div>
  )
}

export function Zone() {
  const { zone } = useSession()
  return <p className="text-sm text-muted-foreground">{t("times", { zone })}</p>
}

const RaiseLink = () => (
  <Link to={paths.raise()} className="inline-flex min-h-11 items-center justify-center rounded-lg bg-primary px-5 text-sm font-medium text-primary-foreground">
    {t("tickets.raise")}
  </Link>
)

type Row = NavaRecord & { type: string }
type Detail = NonNullable<ReturnType<typeof useTypeQueries>[number]["data"]>

function List({ rows, detail }: { rows: Row[]; detail: Map<string, Detail> }) {
  const { zone } = useSession()
  const narrow = useNarrow()
  // A column the customer may not see in any ticket is left out, header and all.
  const hasSummary = [...detail.values()].some((d) => summaryKey(d) !== undefined)
  const hasStatus = rows.some((r) => r.state !== "")
  const status = (r: Row) => (r.state === "" ? "" : statusLabel(r.state, stateSchema(detail.get(r.type)!)))
  const summary = (r: Row) => summaryOf(detail.get(r.type), r.data)
  const number = (r: Row) => (
    <Link to={paths.ticket(r.type, r.id)} className="inline-flex min-h-11 items-center text-nava-accent-text underline tabular-nums">
      {r.number}
    </Link>
  )

  if (narrow) {
    return (
      <ul className={`${CARD} divide-y`}>
        {rows.map((r) => (
          <li key={r.id} className="px-4 py-3 break-words">
            {summary(r) ? <p>{summary(r)}</p> : null}
            <p className="flex flex-wrap items-center gap-x-3 text-sm text-muted-foreground">
              {number(r)}
              <span>{status(r)}</span>
            </p>
            <p className="text-sm text-muted-foreground">{t("tickets.updatedAt", { when: dateTime(r.updated_at, zone) })}</p>
          </li>
        ))}
      </ul>
    )
  }
  return (
    <div className={`${CARD} overflow-hidden`}>
      <Table aria-label={t("tickets.title")}>
        <TableHeader>
          <TableRow>
            <TableHead>{t("tickets.number")}</TableHead>
            {hasSummary ? <TableHead>{t("tickets.summary")}</TableHead> : null}
            {hasStatus ? <TableHead>{t("tickets.status")}</TableHead> : null}
            <TableHead>{t("tickets.updated")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((r) => (
            <TableRow key={r.id}>
              <TableCell>{number(r)}</TableCell>
              {hasSummary ? <TableCell className="break-words whitespace-normal">{summary(r)}</TableCell> : null}
              {hasStatus ? <TableCell>{status(r)}</TableCell> : null}
              <TableCell className="text-sm text-muted-foreground tabular-nums">{dateTime(r.updated_at, zone)}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  )
}
