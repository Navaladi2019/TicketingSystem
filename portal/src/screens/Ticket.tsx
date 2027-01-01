import * as React from "react"
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { isRecord, type JsonSchema } from "@nava/forms-core"
import { NavaProblem } from "@nava/sdk"
import { Label, Textarea } from "@nava/ui"
import { labelOfProperty, ValueText } from "@nava/ui/forms"

import { useServices, useSession } from "../context"
import { LIVE, useKey, useTypeQueries, type TypeDetail } from "../data"
import { detailKeys, stateSchema, statusLabel, summaryOf } from "../format"
import { dateTime, t } from "../i18n"
import { BackLink, Bone, BusyButton, CARD, ErrorText, isGuest, Loading, LoadError, StateCard, Title, useTabName } from "../ui"
import { Zone } from "./Tickets"

const is404 = (e: unknown) => e instanceof NavaProblem && e.status === 404
function TicketTab() {
  useTabName(() => t("ticket.tab"))
  return null
}
const refused = (e: unknown) => e instanceof NavaProblem && [401, 403, 404].includes(e.status)

export function TicketPage({ type, id }: { type: string; id: string }) {
  const { api } = useServices()
  const key = useKey()
  const detail = useTypeQueries([type])[0]!
  const record = useQuery({ queryKey: ["ticket", ...key, type, id], queryFn: () => api.records.get(type, id), ...LIVE })
  const comments = useInfiniteQuery({
    queryKey: ["replies", ...key, type, id],
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) => api.records.comments.list(type, id, pageParam ? { cursor: pageParam } : {}),
    getNextPageParam: (last) => last.next_cursor ?? undefined,
    ...LIVE,
  })
  // Replies are oldest first: read to the end, so the newest is on screen.
  const { hasNextPage, isFetchingNextPage, isError, fetchNextPage } = comments
  React.useEffect(() => {
    if (hasNextPage && !isFetchingNextPage && !isError) void fetchNextPage()
  }, [hasNextPage, isFetchingNextPage, isError, fetchNextPage])

  const all = [detail, record, comments]
  // A ticket that isn't there and one that is someone else's answer alike, and nothing of it stays on screen.
  if (all.some((q) => is404(q.error))) {
    return (
      <div className="flex flex-col gap-4">
        <BackLink />
        <StateCard page alert title={t("ticket.notFound.title")} body={t("ticket.notFound.body")} />
      </div>
    )
  }
  // A failed refresh keeps what is on screen; a refusal doesn't.
  if (all.some((q) => q.isError && (q.data === undefined || refused(q.error)))) {
    return (
      <div className="flex flex-col gap-4">
        <BackLink />
        <LoadError title={t("ticket.error.title")} onRetry={() => all.forEach((q) => q.isError && void q.refetch())} />
      </div>
    )
  }
  if (!detail.data || !record.data || !comments.data) {
    return (
      <div className="flex flex-col gap-4">
        <BackLink />
        <TicketTab />
        <Loading label={t("ticket.loading")}>
          <div className="flex flex-col gap-2">
            <Bone className="h-7 w-3/5" />
            <Bone className="h-4 w-1/3" />
          </div>
          <div className="mt-4 grid grid-cols-1 items-start gap-8 md:grid-cols-3">
            <div className="flex flex-col gap-4 md:col-span-2">
              {[0, 1].map((i) => (
                <div key={i} className={`${CARD} flex flex-col gap-3 p-4`}>
                  <Bone className="h-4 w-2/5" />
                  <Bone className="h-4 w-5/6" />
                </div>
              ))}
            </div>
            <div className={`${CARD} flex flex-col gap-4 p-4`}>
              <Bone className="h-5 w-2/5" />
              <Bone className="h-4 w-3/5" />
              <Bone className="h-4 w-1/2" />
              <Bone className="h-4 w-4/5" />
            </div>
          </div>
        </Loading>
      </div>
    )
  }
  return <Loaded type={type} id={id} detail={detail.data} record={record.data.record} comments={comments.data.pages.flatMap((p) => p.items)} />
}

function Loaded({ type, id, detail, record, comments }: { type: string; id: string; detail: TypeDetail; record: Awaited<ReturnType<ReturnType<typeof useServices>["api"]["records"]["get"]>>["record"]; comments: Awaited<ReturnType<ReturnType<typeof useServices>["api"]["records"]["comments"]["list"]>>["items"] }) {
  const { me, config, zone } = useSession()
  // The support page shows public replies only, whatever the response carries.
  const replies = comments.filter((c) => c.visibility === "public")
  const props = isRecord(detail.schema.properties) ? detail.schema.properties : {}
  const support = config.tenant_name || t("ticket.support")
  return (
    <article className="flex flex-col gap-8">
      <header>
        <BackLink />
        {/* The tab stays in the browser's history after sign-out: it carries the number, never the summary. */}
        <Title tab={record.number}>{summaryOf(detail, record.data) || record.number}</Title>
        <p className="mt-1 text-sm text-muted-foreground tabular-nums">{t("ticket.raised", { number: record.number, when: dateTime(record.created_at, zone) })}</p>
      </header>
      <div className="grid grid-cols-1 items-start gap-8 md:grid-cols-3">
        <section aria-labelledby="replies" className="min-w-0 md:col-span-2">
          <h2 id="replies" className="text-lg font-semibold">
            {t("ticket.replies")}
          </h2>
          {isGuest(me) ? <p className="mt-2 text-sm text-pretty text-muted-foreground">{t("ticket.guestNote")}</p> : null}
          {replies.length === 0 ? <p className="mt-4 text-muted-foreground">{t("ticket.none")}</p> : null}
          <ol className="mt-4 flex flex-col gap-3">
            {replies.map((c) => (
              <li key={c.id} className={`${CARD} p-4`}>
                <p className="flex flex-wrap items-baseline justify-between gap-x-4">
                  {/* Staff are never named: the server sends their tenant's support name (ADR-017-E1 E1-7). */}
                  <span className="font-semibold">{c.author_id === me.user_id ? t("ticket.you") : (c.author_label ?? support)}</span>
                  <time dateTime={c.created_at} className="text-sm text-muted-foreground tabular-nums">
                    {dateTime(c.created_at, zone)}
                  </time>
                </p>
                <p className="mt-2 break-words whitespace-pre-wrap">{c.body}</p>
              </li>
            ))}
          </ol>
          <Reply type={type} id={id} />
        </section>
        <aside aria-labelledby="details" className={`${CARD} min-w-0 p-4`}>
          <h2 id="details" className="text-lg font-semibold">
            {t("ticket.details")}
          </h2>
          <dl className="mt-4 flex flex-col gap-4">
            {record.state === "" ? null : (
              <div>
                <dt className="text-sm text-muted-foreground">{t("ticket.status")}</dt>
                <dd>{statusLabel(record.state, stateSchema(detail))}</dd>
              </div>
            )}
            {detailKeys(detail, record.data).map((k) => (
              <div key={k}>
                <dt className="text-sm text-muted-foreground">{labelOfProperty(k, props[k] as JsonSchema)}</dt>
                <dd className="break-words whitespace-pre-wrap">
                  <ValueText schema={props[k] as JsonSchema} value={record.data[k]} yes={t("ticket.yes")} no={t("ticket.no")} dateTime={(v) => dateTime(v, zone)} />
                </dd>
              </div>
            ))}
          </dl>
        </aside>
      </div>
      <Zone />
    </article>
  )
}

function Reply({ type, id }: { type: string; id: string }) {
  const { api } = useServices()
  const key = useKey()
  const queryClient = useQueryClient()
  const [body, setBody] = React.useState("")
  const [failed, setFailed] = React.useState(false)
  const [empty, setEmpty] = React.useState(false)
  const box = React.useRef<HTMLTextAreaElement>(null)
  const idempotency = React.useRef<string | null>(null)
  const inFlight = React.useRef(false)
  const add = useMutation({
    mutationFn: (text: string) => api.records.comments.add(type, id, text, { visibility: "public", idempotencyKey: (idempotency.current ??= globalThis.crypto.randomUUID()) }),
    onSettled: () => (inFlight.current = false),
    onSuccess: async () => {
      idempotency.current = null
      setBody("")
      await queryClient.invalidateQueries({ queryKey: ["replies", ...key, type, id] })
    },
    onError: (error) => {
      // An answered refusal stored nothing; no answer, a 5xx or "the first send is still running" keeps the key.
      if (error instanceof NavaProblem && error.status < 500 && error.code !== "idempotency_in_flight") idempotency.current = null
      if (is404(error)) void queryClient.invalidateQueries({ queryKey: ["ticket", ...key, type, id] })
      setFailed(true)
    },
  })
  return (
    <form
      className="mt-6 flex flex-col gap-2"
      onSubmit={(e) => {
        e.preventDefault()
        if (inFlight.current) return
        if (body.trim() === "") {
          setEmpty(true)
          box.current?.focus()
          return
        }
        inFlight.current = true
        setFailed(false)
        add.mutate(body)
      }}
    >
      <Label htmlFor="reply">{t("ticket.reply")}</Label>
      <Textarea
        id="reply"
        ref={box}
        rows={4}
        maxLength={65536}
        value={body}
        readOnly={add.isPending}
        aria-invalid={empty || undefined}
        aria-describedby={empty || failed ? "reply-error" : undefined}
        onChange={(e) => {
          setBody(e.target.value)
          idempotency.current = null
          setFailed(false)
          setEmpty(false)
        }}
      />
      {empty || failed ? <ErrorText id="reply-error">{t(empty ? "ticket.empty" : "ticket.failed")}</ErrorText> : null}
      <BusyButton type="submit" className="mt-2 self-start px-5" busy={add.isPending} busyText={t("ticket.sending")}>
        {t("ticket.send")}
      </BusyButton>
      <p role="status" className="sr-only">
        {add.isPending ? t("ticket.sending") : ""}
      </p>
    </form>
  )
}
