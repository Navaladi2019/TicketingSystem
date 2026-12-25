// The ticket's conversation (public replies and work notes) and its history, with people's names.
// A work note is drawn only when the response carries it (the API lists it only to a caller holding `internal`)
// and the caller's capabilities say so; a masked field is absent from the history, never a placeholder.
import * as React from "react"
import { useInfiniteQuery, useMutation, useQueryClient } from "@tanstack/react-query"
import { isRecord, type JsonSchema } from "@nava/forms-core"
import { NavaProblem } from "@nava/sdk"
import { Button, Textarea } from "@nava/ui"
import { LockIcon } from "lucide-react"
import { Timeline, TimelineDescription, TimelineItem, TimelineMarker, TimelineTitle } from "@nava/ui"

import { useApi } from "~/api/context"
import { useIdempotencyKey } from "~/admin/common"
import { signIn } from "~/auth/session"
import { usePrincipalNames } from "~/hooks/usePrincipalNames"
import { TenantDateTime } from "~/i18n/TenantDateTime"
import { useT } from "~/i18n/i18n"
import { labelOfProperty } from "~/portal/SchemaForm"
import { ACTOR, ActorSentence, CopyIdButton } from "~/shared/CopyIdButton"
import { LIVE } from "~/shared/raise/data"
import { isBlocking } from "~/states/blocking"
import { ApiErrorState, Spinner } from "~/states/states"
import { formatValue, PERSON_KEYS } from "./data"

// Work notes are tinted with the warning tokens (the Tailwind palette is not emitted: tokens/dist/tailwind.css resets it).
const NOTE_BOX = "border-[var(--nava-color-warning-border)] bg-[var(--nava-color-warning-subtle)]"

const MAX_BODY = 65536
export const commentsKey = (tenantId: string, type: string, id: string) => ["ticket-comments", tenantId, type, id] as const
export const historyKey = (tenantId: string, type: string, id: string) => ["ticket-history", tenantId, type, id] as const

interface Scope {
  type: string
  id: string
  tenantId: string
}

export function Conversation({ type, id, tenantId, canInternal, onDirty }: Scope & { canInternal: boolean; onDirty: (dirty: boolean) => void }) {
  const t = useT()
  const api = useApi()
  const qc = useQueryClient()
  const key = useIdempotencyKey()
  const inFlight = React.useRef(false)
  const [body, setBody] = React.useState("")
  const [kind, setKind] = React.useState<"public" | "internal">("public")
  const [failed, setFailed] = React.useState(false)
  const q = useInfiniteQuery({
    queryKey: commentsKey(tenantId, type, id),
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) => api.records.comments.list(type, id, pageParam ? { cursor: pageParam } : {}),
    getNextPageParam: (last) => last.next_cursor ?? undefined,
    ...LIVE,
  })
  // Oldest first: read through to the last page, so a new comment is on screen.
  const { hasNextPage, isFetchingNextPage, isError, fetchNextPage } = q
  React.useEffect(() => {
    if (hasNextPage && !isFetchingNextPage && !isError) void fetchNextPage()
  }, [hasNextPage, isFetchingNextPage, isError, fetchNextPage])
  const blocked = isBlocking(q.error, q.data !== undefined)
  // A caller without `internal` is shown public replies only, whatever the response carries.
  const items = blocked ? [] : (q.data?.pages.flatMap((p) => p.items) ?? []).filter((c) => c.visibility === "public" || (canInternal && c.visibility === "internal"))
  const names = usePrincipalNames(items.flatMap((c) => (c.author_id ? [c.author_id] : [])), tenantId)
  React.useEffect(() => onDirty(body.trim() !== ""), [body, onDirty])
  React.useEffect(() => () => onDirty(false), [onDirty])
  const add = useMutation({
    mutationFn: async (v: { text: string; visibility: "public" | "internal" }) => {
      try {
        return await api.records.comments.add(type, id, v.text, { visibility: v.visibility, idempotencyKey: key.current() })
      } finally {
        inFlight.current = false
      }
    },
    onSuccess: () => {
      key.renew()
      setBody("")
      setFailed(false)
      void qc.invalidateQueries({ queryKey: commentsKey(tenantId, type, id) })
      void qc.invalidateQueries({ queryKey: historyKey(tenantId, type, id) })
    },
    onError: (e) => {
      key.refused(e)
      setFailed(true)
    },
  })
  const send = () => {
    // A note stays a note: losing `internal` never turns it into a public reply (the draft is kept and Send is off).
    if (inFlight.current || body.trim() === "" || body.length > MAX_BODY || (kind === "internal" && !canInternal)) return
    inFlight.current = true
    add.mutate({ text: body, visibility: kind })
  }
  const note = kind === "internal"
  const noteDenied = note && !canInternal
  return (
    <section aria-label={t("workspace.ticket.conversation")} className="flex flex-col gap-4" data-testid="ticket-conversation">
      {q.isPending ? <Spinner /> : null}
      {blocked ? <ApiErrorState error={q.error} onRetry={() => void q.refetch()} onSignIn={() => void signIn("/workspace")} /> : null}
      {q.isSuccess && !blocked && items.length === 0 ? <p className="text-muted-foreground">{t("workspace.ticket.conversation.empty")}</p> : null}
      <ol className="flex flex-col gap-3">
        {items.map((c) => (
          <li key={c.id} data-visibility={c.visibility} className={c.visibility === "internal" ? `rounded-lg border p-3 ${NOTE_BOX}` : "rounded-lg border bg-card p-3"}>
            <p className="flex flex-wrap items-center gap-2 text-sm">
              <span className="font-medium">{c.author_id ? names.nameOf(c.author_id) : t("principal.unnamed", { shortId: "system" })}</span>
              {c.author_id ? <CopyIdButton id={c.author_id} name={names.nameOf(c.author_id)} surface={c.visibility === "internal" ? "warning" : "default"} /> : null}
              {c.visibility === "internal" ? (
                <span className="flex items-center gap-1 rounded bg-[var(--nava-color-warning-subtle)] px-1.5 py-0.5 text-xs font-medium text-[var(--nava-color-warning)]">
                  <LockIcon className="size-3.5" aria-hidden="true" />
                  {t("workspace.ticket.workNote.label")}
                </span>
              ) : null}
              <span className="ml-auto text-muted-foreground">
                <TenantDateTime value={c.created_at} />
              </span>
            </p>
            <p className="whitespace-pre-wrap break-words">{c.body}</p>
          </li>
        ))}
      </ol>
      <form
        className={`flex flex-col gap-2 rounded-lg border p-3 ${note ? NOTE_BOX : "bg-card"}`}
        onSubmit={(e) => {
          e.preventDefault()
          send()
        }}
      >
        {canInternal ? (
          <fieldset className="inline-flex w-fit gap-0.5 rounded-lg bg-muted p-0.5">
            <legend className="sr-only">{t("workspace.ticket.composer.kind")}</legend>
            {(["public", "internal"] as const).map((k) => (
              <label key={k} className={`flex items-center gap-1.5 rounded-md px-3 py-1 text-sm has-[:checked]:bg-card has-[:checked]:font-medium has-[:checked]:shadow-sm ${k === "internal" ? "has-[:checked]:text-[var(--nava-color-warning)]" : ""}`}>
                <input
                  type="radio"
                  name="composer-kind"
                  checked={kind === k}
                  onChange={() => {
                    setKind(k)
                    key.renew()
                  }}
                />
                {k === "public" ? t("workspace.ticket.composer.public") : t("workspace.ticket.composer.note")}
              </label>
            ))}
          </fieldset>
        ) : null}
        <label htmlFor="ticket-composer" className="text-sm font-medium">
          {note ? t("workspace.ticket.composer.noteLabel") : t("workspace.ticket.composer.publicLabel")}
        </label>
        {noteDenied ? (
          <p role="alert" className="text-sm text-destructive">
            {t("workspace.ticket.composer.noteDenied")}
          </p>
        ) : null}
        <Textarea
          id="ticket-composer"
          value={body}
          aria-invalid={body.length > MAX_BODY || undefined}
          readOnly={add.isPending}
          onChange={(e) => {
            setBody(e.target.value)
            key.renew()
            setFailed(false)
          }}
          onKeyDown={(e) => {
            if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
              e.preventDefault()
              send()
            }
          }}
        />
        <p className="text-sm text-muted-foreground">{note ? t("workspace.ticket.composer.noteHint") : t("workspace.ticket.composer.publicHint")}</p>
        {body.length > MAX_BODY ? <p className="text-sm text-destructive">{t("portal.request.comments.tooLong")}</p> : null}
        {failed ? (
          <p role="alert" className="text-sm text-destructive">
            {t("portal.request.comments.failed")}
          </p>
        ) : null}
        <Button type="submit" className="self-end" disabled={add.isPending || body.trim() === "" || body.length > MAX_BODY || noteDenied}>
          {add.isPending ? t("portal.request.comments.sending") : note ? t("workspace.ticket.composer.sendNote") : t("workspace.ticket.composer.send")}
        </Button>
      </form>
    </section>
  )
}

export function History({ type, id, tenantId, schema, groups }: Scope & { schema: JsonSchema | undefined; groups: readonly { id: string; path: string }[] }) {
  const t = useT()
  const api = useApi()
  const q = useInfiniteQuery({
    queryKey: historyKey(tenantId, type, id),
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) => api.records.history(type, id, pageParam ? { cursor: pageParam } : {}),
    getNextPageParam: (last) => last.next_cursor ?? undefined,
    ...LIVE,
  })
  const tooLong = q.error instanceof NavaProblem && q.error.code === "history_too_long"
  const blocked = !tooLong && isBlocking(q.error, q.data !== undefined)
  const items = blocked || tooLong ? [] : (q.data?.pages.flatMap((p) => p.items) ?? [])
  const keyOf = (pointer: string) => pointer.replace(/^\/data\//, "").replace(/^\//, "").split("/")[0] ?? pointer
  // People named in a changed value (assignee, requester) are resolved with the actors, so no id is shown.
  const ids = items.flatMap((c) => [
    ...(c.actor_id ? [c.actor_id] : []),
    ...PERSON_KEYS.flatMap((k) => [c.before?.[k], c.after[k]].filter((v): v is string => typeof v === "string" && v !== "")),
  ])
  const names = usePrincipalNames(ids, tenantId)
  const props = isRecord(schema?.properties) ? schema.properties : {}
  const label = (key: string) => (key === "state" ? t("workspace.queue.col.state") : labelOfProperty(key, (props[key] as JsonSchema | undefined) ?? {}))
  const fmt = { schema, t, nameOf: names.nameOf, groups }
  return (
    <section aria-label={t("workspace.ticket.history")} className="flex flex-col gap-3" data-testid="ticket-history">
      {q.isPending ? <Spinner /> : null}
      {blocked ? <ApiErrorState error={q.error} onRetry={() => void q.refetch()} onSignIn={() => void signIn("/workspace")} /> : null}
      {tooLong ? <p role="status">{t("workspace.ticket.history.tooLong")}</p> : null}
      {q.isSuccess && items.length === 0 ? <p className="text-muted-foreground">{t("portal.request.history.empty")}</p> : null}
      <Timeline>
        {items.map((c, i) => {
          if (c.subject !== undefined && c.subject !== "comment") return null
          const name = c.actor_id ? names.nameOf(c.actor_id) : t("principal.unnamed", { shortId: "system" })
          let title: string
          if (c.subject === "comment") title = t(c.after.visibility === "internal" ? "workspace.ticket.history.note" : "workspace.ticket.history.reply", { name: ACTOR })
          else if (c.action === "create") title = t("portal.request.history.created", { name: ACTOR })
          else {
            const keys = [...new Set(c.changed.map(keyOf))]
            title =
              keys.length === 0
                ? t("portal.request.history.changedNothing", { name: ACTOR })
                : keys.map((k) => t("workspace.ticket.history.changed", { name: ACTOR, field: label(k), from: formatValue(fmt, k, c.before?.[k]), to: formatValue(fmt, k, c.after[k]) })).join("; ")
          }
          return (
            <TimelineItem key={`${c.at}-${i}`}>
              <TimelineMarker />
              <TimelineTitle>
                <ActorSentence text={title} name={name} id={c.actor_id ?? undefined} />
              </TimelineTitle>
              <TimelineDescription>
                <TenantDateTime value={c.at} />
              </TimelineDescription>
            </TimelineItem>
          )
        })}
      </Timeline>
      {q.hasNextPage ? (
        <Button variant="outline" className="self-start" onClick={() => void q.fetchNextPage()}>
          {t("portal.request.history.more")}
        </Button>
      ) : null}
      <p className="text-sm text-muted-foreground">{t("workspace.ticket.history.footnote")}</p>
    </section>
  )
}
