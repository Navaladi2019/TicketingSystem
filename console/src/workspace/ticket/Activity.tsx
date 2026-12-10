// The ticket's conversation (public replies and work notes) and its history, with people's names.
// A work note is drawn only when the response carries it (the API lists it only to a caller holding `internal`)
// and the caller's capabilities say so; a masked field is absent from the history, never a placeholder.
import * as React from "react"
import { useInfiniteQuery, useMutation, useQueryClient } from "@tanstack/react-query"
import { isRecord, type JsonSchema } from "@nava/forms-core"
import { NavaProblem } from "@nava/sdk"
import { Button, Textarea } from "@nava/ui"
import { LockIcon } from "lucide-react"

import { useApi } from "~/api/context"
import { signIn } from "~/auth/session"
import { usePrincipalNames } from "~/hooks/usePrincipalNames"
import { TenantDateTime } from "~/i18n/TenantDateTime"
import { useT } from "~/i18n/i18n"
import { labelOfProperty } from "~/portal/SchemaForm"
import { LIVE } from "~/shared/raise/data"
import { isBlocking } from "~/states/blocking"
import { ApiErrorState, Spinner } from "~/states/states"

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
  const key = React.useRef<string | null>(null)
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
  const names = usePrincipalNames(items.map((c) => c.author_id), tenantId)
  React.useEffect(() => onDirty(body.trim() !== ""), [body, onDirty])
  const add = useMutation({
    mutationFn: async (v: { text: string; visibility: "public" | "internal" }) => {
      key.current ??= globalThis.crypto.randomUUID()
      try {
        return await api.records.comments.add(type, id, v.text, { visibility: v.visibility, idempotencyKey: key.current })
      } finally {
        inFlight.current = false
      }
    },
    onSuccess: () => {
      key.current = null
      setBody("")
      setFailed(false)
      void qc.invalidateQueries({ queryKey: commentsKey(tenantId, type, id) })
      void qc.invalidateQueries({ queryKey: historyKey(tenantId, type, id) })
    },
    onError: () => setFailed(true),
  })
  const send = () => {
    if (inFlight.current || body.trim() === "" || body.length > MAX_BODY) return
    inFlight.current = true
    add.mutate({ text: body, visibility: canInternal ? kind : "public" })
  }
  const note = canInternal && kind === "internal"
  return (
    <section aria-label={t("workspace.ticket.conversation")} className="flex flex-col gap-4" data-testid="ticket-conversation">
      {q.isPending ? <Spinner /> : null}
      {blocked ? <ApiErrorState error={q.error} onRetry={() => void q.refetch()} onSignIn={() => void signIn("/workspace")} /> : null}
      {q.isSuccess && !blocked && items.length === 0 ? <p className="text-muted-foreground">{t("workspace.ticket.conversation.empty")}</p> : null}
      <ol className="flex flex-col gap-3">
        {items.map((c) => (
          <li key={c.id} data-visibility={c.visibility} className={c.visibility === "internal" ? "rounded-lg border border-amber-300 bg-amber-50 p-3 text-amber-950 dark:bg-amber-950/30 dark:text-amber-100" : "rounded-lg border p-3"}>
            <p className="flex flex-wrap items-center gap-2 text-sm">
              <span className="font-medium">{names.nameOf(c.author_id)}</span>
              {c.visibility === "internal" ? (
                <span className="flex items-center gap-1">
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
        className={`flex flex-col gap-2 rounded-lg border p-3 ${note ? "border-amber-300 bg-amber-50 text-amber-950 dark:bg-amber-950/30 dark:text-amber-100" : ""}`}
        onSubmit={(e) => {
          e.preventDefault()
          send()
        }}
      >
        {canInternal ? (
          <fieldset className="flex gap-4">
            <legend className="sr-only">{t("workspace.ticket.composer.kind")}</legend>
            {(["public", "internal"] as const).map((k) => (
              <label key={k} className="flex items-center gap-1.5 text-sm">
                <input
                  type="radio"
                  name="composer-kind"
                  checked={kind === k}
                  onChange={() => {
                    setKind(k)
                    key.current = null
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
        <Textarea
          id="ticket-composer"
          value={body}
          aria-invalid={body.length > MAX_BODY || undefined}
          readOnly={add.isPending}
          onChange={(e) => {
            setBody(e.target.value)
            key.current = null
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
        <Button type="submit" className="self-end" disabled={add.isPending || body.trim() === "" || body.length > MAX_BODY}>
          {add.isPending ? t("portal.request.comments.sending") : note ? t("workspace.ticket.composer.sendNote") : t("workspace.ticket.composer.send")}
        </Button>
      </form>
    </section>
  )
}

const show = (v: unknown): string => (v === undefined || v === null || v === "" ? "—" : typeof v === "string" ? v : JSON.stringify(v))

export function History({ type, id, tenantId, schema }: Scope & { schema: JsonSchema | undefined }) {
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
  const names = usePrincipalNames(items.flatMap((c) => (c.actor_id ? [c.actor_id] : [])), tenantId)
  const props = isRecord(schema?.properties) ? schema.properties : {}
  const keyOf = (pointer: string) => pointer.replace(/^\/data\//, "").replace(/^\//, "").split("/")[0] ?? pointer
  const label = (key: string) => (key === "state" ? t("workspace.queue.col.state") : labelOfProperty(key, (props[key] as JsonSchema | undefined) ?? {}))
  return (
    <section aria-label={t("workspace.ticket.history")} className="flex flex-col gap-3" data-testid="ticket-history">
      {q.isPending ? <Spinner /> : null}
      {blocked ? <ApiErrorState error={q.error} onRetry={() => void q.refetch()} onSignIn={() => void signIn("/workspace")} /> : null}
      {tooLong ? <p role="status">{t("workspace.ticket.history.tooLong")}</p> : null}
      {q.isSuccess && items.length === 0 ? <p className="text-muted-foreground">{t("portal.request.history.empty")}</p> : null}
      <ol className="flex flex-col gap-2">
        {items.map((c, i) => {
          const name = c.actor_id ? names.nameOf(c.actor_id) : t("principal.unnamed", { shortId: "system" })
          const when = <TenantDateTime value={c.at} />
          if (c.subject === "comment") {
            const note = c.after.visibility === "internal"
            return (
              <li key={`${c.at}-${i}`}>
                {t(note ? "workspace.ticket.history.note" : "workspace.ticket.history.reply", { name })} · {when}
              </li>
            )
          }
          if (c.subject !== undefined) return null
          if (c.action === "create") {
            return (
              <li key={`${c.at}-${i}`}>
                {t("portal.request.history.created", { name })} · {when}
              </li>
            )
          }
          const keys = [...new Set(c.changed.map(keyOf))]
          return (
            <li key={`${c.at}-${i}`}>
              {keys.length === 0 ? t("portal.request.history.changedNothing", { name }) : null}
              {keys.map((k, n) => (
                <span key={k}>
                  {n > 0 ? "; " : ""}
                  {t("workspace.ticket.history.changed", { name, field: label(k), from: show(c.before?.[k]), to: show(c.after[k]) })}
                </span>
              ))}
              {" · "}
              {when}
            </li>
          )
        })}
      </ol>
      {q.hasNextPage ? (
        <Button variant="outline" className="self-start" onClick={() => void q.fetchNextPage()}>
          {t("portal.request.history.more")}
        </Button>
      ) : null}
      <p className="text-sm text-muted-foreground">{t("workspace.ticket.history.footnote")}</p>
    </section>
  )
}
