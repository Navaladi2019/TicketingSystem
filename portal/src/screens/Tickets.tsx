import * as React from "react"
import { useInfiniteQuery } from "@tanstack/react-query"
import type { NavaRecord } from "@nava/sdk"
import { Button, Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@nava/ui"

import { useServices, useSession } from "../context"
import { canRaise, inTurn, LIVE, useKey, useTypeQueries, useTypes } from "../data"
import { merge, type Lane } from "../feed"
import { stateSchema, statusLabel, summaryKey, summaryOf } from "../format"
import { dateTime, t } from "../i18n"
import { Link, paths } from "../router"
import { Bone, CARD, ErrorText, Loading, LoadError, StateCard, Title } from "../ui"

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
  const { config } = useSession()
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
          const page = await inTurn(() => api.records.listPage(type, { pageSize: 25, ...(cursor ? { cursor } : {}) }))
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

  const root = React.useRef<HTMLDivElement>(null)
  // What was on screen when "Show more" was pressed, to find the first new ticket once the button has gone.
  const before = React.useRef<Set<string> | null>(null)
  const { isFetchingNextPage, isFetchNextPageError, hasNextPage } = q
  React.useEffect(() => {
    if (!before.current || isFetchingNextPage) return
    if (!hasNextPage && !isFetchNextPageError) {
      const first = rows.find((r) => !before.current!.has(r.id))
      root.current?.querySelector<HTMLElement>(first ? `[data-ticket="${CSS.escape(first.id)}"] a` : "h1")?.focus()
    }
    before.current = null
  }, [q.data, isFetchingNextPage, isFetchNextPageError, hasNextPage])

  let content: React.ReactNode
  if (broken) {
    content = (
      <LoadError
        page={false}
        title={t("tickets.error.title")}
        onRetry={() => {
          // The button goes with the error: focus stays on the screen.
          root.current?.querySelector("h1")?.focus()
          retry()
          details.forEach((d) => d.isError && void d.refetch())
          if (q.isError) void q.refetch()
        }}
      />
    )
  } else if (loading) {
    content = (
      <Loading label={t("tickets.loading")}>
        <div className={`${CARD} divide-y`}>
          {["w-64", "w-48", "w-72", "w-56"].map((width) => (
            /* A narrow screen stacks a row in three lines, and shows three rows. */
            <div key={width} className="flex h-14 items-center gap-4 px-4 max-sm:h-auto max-sm:flex-col max-sm:items-start max-sm:gap-2 max-sm:py-3 max-sm:last:hidden">
              <Bone className="h-4 w-16 shrink-0 max-sm:w-4/5" />
              <div className="min-w-0 flex-1 max-sm:w-1/2 max-sm:flex-none">
                <Bone className={`h-4 max-w-full ${width}`} />
              </div>
              <Bone className="h-5 w-20 shrink-0 rounded-full max-sm:h-4 max-sm:w-3/5 max-sm:rounded-md" />
              <Bone className="h-4 w-24 shrink-0 max-sm:hidden" />
            </div>
          ))}
        </div>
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
    <div ref={root} className="flex flex-col gap-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <Title>{t("tickets.title")}</Title>
        {mayRaise && !empty ? <RaiseLink /> : null}
      </div>
      {content}
      {rows.length > 0 && q.hasNextPage ? (
        <div className="flex flex-col items-start gap-2">
          {isFetchNextPageError ? <ErrorText>{t("tickets.more.failed")}</ErrorText> : null}
          <Button
            variant="outline"
            className="bg-card px-5"
            aria-disabled={isFetchingNextPage || undefined}
            onClick={() => {
              if (isFetchingNextPage) return
              before.current = new Set(rows.map((r) => r.id))
              void q.fetchNextPage()
            }}
          >
            {t("tickets.more")}
          </Button>
        </div>
      ) : null}
      {config.guest && !broken && !loading ? (
        <p className="flex flex-wrap items-center gap-x-2 text-sm text-muted-foreground">
          {t("claim.link.lead")}
          <Link to={paths.claim()} className="inline-flex min-h-11 items-center text-nava-accent-text underline">
            {t("claim.link")}
          </Link>
        </p>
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
          <li key={r.id} data-ticket={r.id} className="px-4 py-3 break-words">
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
          <TableRow className="h-14 [&>th]:px-4">
            <TableHead>{t("tickets.number")}</TableHead>
            {hasSummary ? <TableHead>{t("tickets.summary")}</TableHead> : null}
            {hasStatus ? <TableHead>{t("tickets.status")}</TableHead> : null}
            <TableHead>{t("tickets.updated")}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {rows.map((r) => (
            <TableRow key={r.id} data-ticket={r.id} className="h-14 [&>td]:px-4">
              <TableCell className="text-base">{number(r)}</TableCell>
              {hasSummary ? <TableCell className="text-base break-words whitespace-normal">{summary(r)}</TableCell> : null}
              {hasStatus ? <TableCell className="text-base">{status(r)}</TableCell> : null}
              <TableCell className="text-sm text-muted-foreground tabular-nums">{dateTime(r.updated_at, zone)}</TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  )
}
