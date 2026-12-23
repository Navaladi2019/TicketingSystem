import * as React from "react"
import { Link } from "@tanstack/react-router"
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { fieldKind, isRecord, optionsOf, type JsonSchema } from "@nava/forms-core"
import { NavaProblem } from "@nava/sdk"
import { Button, Skeleton, Textarea } from "@nava/ui"

import { useApi } from "~/api/context"
import { useIdempotencyKey } from "~/admin/common"
import { signIn } from "~/auth/session"
import { isBlocking } from "~/states/blocking"
import { useMe } from "~/hooks/useMe"
import { usePrincipalNames } from "~/hooks/usePrincipalNames"
import { TenantDateTime } from "~/i18n/TenantDateTime"
import { useI18n, useT, type Translate } from "~/i18n/i18n"
import { ACTOR, ActorSentence, CopyIdButton } from "~/shared/CopyIdButton"
import { ApiErrorState, NotFoundState, Spinner } from "~/states/states"
import { LIVE, useTypeSchema } from "./data"
import { RequestActions } from "./RequestActions"
import { labelOfProperty } from "./SchemaForm"

/** A value as text. Only keys the response carries reach here: a masked field is absent, never a placeholder. */
function ValueText({ schema, value, t }: { schema: JsonSchema | undefined; value: unknown; t: Translate }) {
  if (typeof value === "boolean") return <>{value ? t("portal.request.yes") : t("portal.request.no")}</>
  if (typeof value === "string" && schema && fieldKind(schema) === "date-time") return <TenantDateTime value={value} />
  if (schema) {
    const opt = optionsOf(schema)?.find((o) => o.value === value)
    if (opt) return <>{opt.label}</>
  }
  if (isRecord(value)) {
    const props = isRecord(schema?.properties) ? schema.properties : {}
    return (
      <dl className="ml-3 flex flex-col gap-1">
        {Object.entries(value).map(([k, v]) => (
          <div key={k}>
            <dt className="text-sm text-muted-foreground">{labelOfProperty(k, (props[k] as JsonSchema | undefined) ?? {})}</dt>
            <dd>
              <ValueText schema={isRecord(props[k]) ? props[k] : undefined} value={v} t={t} />
            </dd>
          </div>
        ))}
      </dl>
    )
  }
  return <>{typeof value === "string" || typeof value === "number" ? String(value) : JSON.stringify(value)}</>
}

/** Fixed columns of an entity type that hold a principal id: shown by name, as the history does. */
const PRINCIPAL_KEYS = ["requester", "assignee"]

function Details({ schema, data, tenantId }: { schema: JsonSchema | undefined; data: Record<string, unknown>; tenantId: string }) {
  const t = useT()
  const principalIds = PRINCIPAL_KEYS.flatMap((k) => (typeof data[k] === "string" && data[k] ? [data[k] as string] : []))
  const names = usePrincipalNames(principalIds, tenantId)
  const props = isRecord(schema?.properties) ? schema.properties : {}
  const keys = [...Object.keys(props).filter((k) => k in data), ...Object.keys(data).filter((k) => !(k in props))]
  return (
    <dl className="flex flex-col gap-3" data-testid="request-details">
      {keys.map((k) => (
        <div key={k}>
          <dt className="text-sm text-muted-foreground">{labelOfProperty(k, (props[k] as JsonSchema | undefined) ?? {})}</dt>
          <dd className="whitespace-pre-wrap break-words">
            {PRINCIPAL_KEYS.includes(k) && typeof data[k] === "string" && data[k] ? names.nameOf(data[k]) : <ValueText schema={isRecord(props[k]) ? props[k] : undefined} value={data[k]} t={t} />}
          </dd>
        </div>
      ))}
    </dl>
  )
}

function Comments({ type, id, tenantId }: { type: string; id: string; tenantId: string }) {
  const t = useT()
  const api = useApi()
  const qc = useQueryClient()
  const key = useIdempotencyKey()
  const inFlight = React.useRef(false)
  const [body, setBody] = React.useState("")
  const [failed, setFailed] = React.useState(false)
  const q = useInfiniteQuery({
    queryKey: ["request-comments", tenantId, type, id],
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) => api.records.comments.list(type, id, pageParam ? { cursor: pageParam } : {}),
    getNextPageParam: (last) => last.next_cursor ?? undefined,
    ...LIVE,
  })
  // Comments are oldest first: read through to the last page, so a new comment is on screen.
  const { hasNextPage, isFetchingNextPage, isError, fetchNextPage } = q
  React.useEffect(() => {
    if (hasNextPage && !isFetchingNextPage && !isError) void fetchNextPage()
  }, [hasNextPage, isFetchingNextPage, isError, fetchNextPage])
  // The portal shows public comments only, whatever the response carries.
  const blocked = isBlocking(q.error, q.data !== undefined)
  // A 401, 403 or 404 on this call alone: the old entries go, as the record's do.
  const items = blocked ? [] : (q.data?.pages.flatMap((p) => p.items) ?? []).filter((c) => c.visibility === "public")
  const names = usePrincipalNames(items.flatMap((c) => (c.author_id ? [c.author_id] : [])), tenantId)
  const add = useMutation({
    mutationFn: async (text: string) => {
      try {
        return await api.records.comments.add(type, id, text, { visibility: "public", idempotencyKey: key.current() })
      } finally {
        inFlight.current = false
      }
    },
    onSuccess: () => {
      key.renew()
      setBody("")
      setFailed(false)
      void qc.invalidateQueries({ queryKey: ["request-comments", tenantId, type, id] })
      void qc.invalidateQueries({ queryKey: ["request-history", tenantId, type, id] })
    },
    onError: (e) => {
      key.refused(e)
      setFailed(true)
    },
  })
  const tooLong = body.length > 65536
  return (
    <section aria-labelledby="comments-h" className="flex flex-col gap-3" data-testid="request-comments">
      <h2 id="comments-h" className="text-lg font-semibold">
        {t("portal.request.comments")}
      </h2>
      {q.isPending ? <Spinner /> : null}
      {blocked ? <ApiErrorState error={q.error} onRetry={() => void q.refetch()} onSignIn={() => void signIn("/portal")} /> : null}
      {q.isSuccess && !blocked && items.length === 0 ? <p className="text-muted-foreground">{t("portal.request.comments.empty")}</p> : null}
      <ol className="flex flex-col gap-3">
        {items.map((c) => (
          <li key={c.id} className="rounded-lg border p-3">
            <p className="text-sm text-muted-foreground">
              {c.author_id ? names.nameOf(c.author_id) : t("principal.unnamed", { shortId: "system" })}{" "}
              {c.author_id ? <CopyIdButton id={c.author_id} name={names.nameOf(c.author_id)} /> : null} · <TenantDateTime value={c.created_at} />
            </p>
            <p className="whitespace-pre-wrap break-words">{c.body}</p>
          </li>
        ))}
      </ol>
      <form
        className="flex max-w-xl flex-col gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          if (inFlight.current || body.trim() === "" || tooLong) return
          inFlight.current = true
          add.mutate(body)
        }}
      >
        <label htmlFor="comment-body" className="text-sm font-medium">
          {t("portal.request.comments.add")}
        </label>
        <Textarea
          id="comment-body"
          value={body}
          aria-invalid={tooLong || undefined}
          readOnly={add.isPending}
          onChange={(e) => {
            setBody(e.target.value)
            key.renew()
            setFailed(false)
          }}
        />
        {tooLong ? <p className="text-sm text-destructive">{t("portal.request.comments.tooLong")}</p> : null}
        {failed ? (
          <p role="alert" className="text-sm text-destructive">
            {t("portal.request.comments.failed")}
          </p>
        ) : null}
        <Button type="submit" className="self-start" disabled={add.isPending || body.trim() === "" || tooLong}>
          {add.isPending ? t("portal.request.comments.sending") : t("portal.request.comments.send")}
        </Button>
      </form>
    </section>
  )
}

function History({ type, id, tenantId, schema }: { type: string; id: string; tenantId: string; schema: JsonSchema | undefined }) {
  const t = useT()
  const api = useApi()
  const q = useInfiniteQuery({
    queryKey: ["request-history", tenantId, type, id],
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) => api.records.history(type, id, pageParam ? { cursor: pageParam } : {}),
    getNextPageParam: (last) => last.next_cursor ?? undefined,
    ...LIVE,
  })
  // Entries of the record itself; comments have their own list.
  const blocked = isBlocking(q.error, q.data !== undefined)
  const items = blocked ? [] : (q.data?.pages.flatMap((p) => p.items) ?? []).filter((c) => c.subject === undefined)
  const names = usePrincipalNames(items.flatMap((c) => (c.actor_id ? [c.actor_id] : [])), tenantId)
  const props = isRecord(schema?.properties) ? schema.properties : {}
  const fieldLabel = (pointer: string) => {
    const key = pointer.replace(/^\/data\//, "").split("/")[0] ?? pointer
    return labelOfProperty(key, (props[key] as JsonSchema | undefined) ?? {})
  }
  return (
    <section aria-labelledby="history-h" className="flex flex-col gap-3" data-testid="request-history">
      <h2 id="history-h" className="text-lg font-semibold">
        {t("portal.request.history")}
      </h2>
      {q.isPending ? <Spinner /> : null}
      {blocked ? <ApiErrorState error={q.error} onRetry={() => void q.refetch()} onSignIn={() => void signIn("/portal")} /> : null}
      {q.isSuccess && !blocked && items.length === 0 ? <p className="text-muted-foreground">{t("portal.request.history.empty")}</p> : null}
      <ol className="flex flex-col gap-2">
        {items.map((c, i) => {
          const name = c.actor_id ? names.nameOf(c.actor_id) : t("principal.unnamed", { shortId: "system" })
          const fields = [...new Set(c.changed.map(fieldLabel))].join(", ")
          return (
            <li key={`${c.at}-${i}`}>
              <ActorSentence
                text={c.action === "create" ? t("portal.request.history.created", { name: ACTOR }) : fields ? t("portal.request.history.updated", { name: ACTOR, fields }) : t("portal.request.history.changedNothing", { name: ACTOR })}
                name={name}
                id={c.actor_id ?? undefined}
              />
              {" · "}
              <TenantDateTime value={c.at} />
            </li>
          )
        })}
      </ol>
      {q.hasNextPage ? (
        <Button variant="outline" className="self-start" onClick={() => void q.fetchNextPage()}>
          {t("portal.request.history.more")}
        </Button>
      ) : null}
    </section>
  )
}

/** The request while it is first read (design: Portal / Request / Loading). */
function Loading() {
  const t = useT()
  return (
    <div className="flex flex-col gap-6" data-testid="request-loading">
      <p role="status" className="sr-only">
        {t("portal.request.loading")}
      </p>
      <Link to="/portal" className="text-sm underline">
        {t("portal.request.back")}
      </Link>
      <div aria-hidden="true" className="flex flex-col gap-6">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="flex flex-col gap-3">
            <Skeleton className="h-7 w-48" />
            <Skeleton className="h-4 w-72 max-w-full" />
          </div>
          <Skeleton className="h-8 w-32" />
        </div>
        <Skeleton className="h-28 w-full" />
        <Skeleton className="h-48 w-full" />
      </div>
    </div>
  )
}

/** Not there, or not the caller's to see: nothing of the request stays on screen. */
function NotFound() {
  const t = useT()
  return <NotFoundState home={{ to: "/portal", label: t("portal.request.notFound.home") }} />
}

/** One request: its details, the actions the server lists, public comments (with a reply box) and history. Refetches on focus and every 30 s. */
export function RequestView({ type, id }: { type: string; id: string }) {
  // Keyed, so a refusal or a not-found never carries over to another request.
  return <Request key={`${type}/${id}`} type={type} id={id} />
}

function Request({ type, id }: { type: string; id: string }) {
  const { t, locale } = useI18n()
  const api = useApi()
  const qc = useQueryClient()
  const me = useMe()
  const tenantId = me.data?.tenant_id
  const schema = useTypeSchema(type)
  const [refused, setRefused] = React.useState<403 | 412 | null>(null)
  const [gone, setGone] = React.useState(false)
  const record = useQuery({
    queryKey: ["request", tenantId, type, id],
    enabled: tenantId !== undefined,
    queryFn: () => api.records.get(type, id),
    ...LIVE,
  })
  const transitions = useQuery({
    queryKey: ["request-transitions", tenantId, type, id, locale],
    enabled: tenantId !== undefined,
    queryFn: () => api.records.transitions.list(type, id, { acceptLanguage: locale }),
    ...LIVE,
  })
  const missing = (error: unknown) => error instanceof NavaProblem && error.status === 404
  if (gone || missing(transitions.error)) return <NotFound />
  if (record.isPending || !tenantId) return <Loading />
  if (isBlocking(record.error, record.data !== undefined)) {
    if (missing(record.error)) return <NotFound />
    return <ApiErrorState error={record.error} onRetry={() => void record.refetch()} onSignIn={() => void signIn("/portal")} />
  }
  if (!record.data) return <Loading />
  const r = record.data.record
  const reread = () => {
    for (const name of ["request", "request-transitions", "request-comments", "request-history"]) void qc.invalidateQueries({ queryKey: [name, tenantId, type, id] })
  }
  return (
    <article className="flex flex-col gap-6" data-testid="request-view">
      <Link to="/portal" className="text-sm underline">
        {t("portal.request.back")}
      </Link>
      {refused ? (
        <div role="alert" className="flex items-center justify-between gap-4 rounded-lg border border-destructive px-4 py-3 text-sm text-destructive">
          <p>{refused === 412 ? t("portal.request.actions.changed") : t("portal.request.actions.forbidden")}</p>
          <Button variant="ghost" size="sm" onClick={() => setRefused(null)}>
            {t("portal.request.actions.dismiss")}
          </Button>
        </div>
      ) : null}
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex flex-col gap-1">
          <h1 className="text-xl font-semibold">{r.number}</h1>
          <p className="text-muted-foreground">
            {r.state ? `${t("portal.request.state")}: ${r.state} · ` : ""}
            {t("portal.request.raised")} <TenantDateTime value={r.created_at} /> · {t("portal.request.updated")} <TenantDateTime value={r.updated_at} />
          </p>
        </div>
        <RequestActions
          type={type}
          id={id}
          number={r.number}
          version={record.data.version}
          // A list that failed offers nothing, even when an older one is still held.
          transitions={transitions.isError ? [] : (transitions.data ?? [])}
          onStart={() => setRefused(null)}
          onDone={reread}
          onRefused={(status) => {
            setRefused(status)
            reread()
          }}
          onGone={() => setGone(true)}
        />
      </header>
      <Details schema={schema.data} data={r.data} tenantId={tenantId} />
      <Comments type={type} id={id} tenantId={tenantId} />
      <History type={type} id={id} tenantId={tenantId} schema={schema.data} />
    </article>
  )
}
