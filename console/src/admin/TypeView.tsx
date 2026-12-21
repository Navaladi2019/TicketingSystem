import * as React from "react"
import { Link } from "@tanstack/react-router"
import { useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/react-query"
import { Button } from "@nava/ui"

import { useApi } from "~/api/context"
import { signIn } from "~/auth/session"
import { TenantDateTime } from "~/i18n/TenantDateTime"
import { useT } from "~/i18n/i18n"
import { isBlocking } from "~/states/blocking"
import { ApiErrorState, Spinner } from "~/states/states"
import { CategoriesTab } from "./CategoriesTab"
import { LayoutTab } from "./LayoutTab"
import { tagClass, useTenantId, useType } from "./common"
import { kindOf, maskedFields, properties, requiredOf, TAGS, type Obj } from "./model"
import { NavaProblem, type BackfillStatus, type EntityTypeVersion } from "@nava/sdk"

function Banner({ typeKey, status }: { typeKey: string; status: BackfillStatus | undefined }) {
  const t = useT()
  const api = useApi()
  const tenant = useTenantId()
  const failed = status?.state === "failed_records"
  const failures = useInfiniteQuery({
    queryKey: ["admin", "failures", tenant, typeKey],
    enabled: failed,
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) => api.entityTypes.backfillFailures(typeKey, { limit: 50, ...(pageParam ? { cursor: pageParam } : {}) }),
    getNextPageParam: (l) => l.next_cursor ?? undefined,
  })
  if (!status) return null
  if (status.state === "done" || status.state === "superseded") return null
  const remaining = status.remaining > 1000 ? t("admin.backfill.moreThan") : String(status.remaining)
  if (failed) {
    const items = failures.data?.pages.flatMap((p) => p.items) ?? []
    return (
      <section role="status" data-testid="backfill-banner" className="flex flex-col gap-2 rounded-md border p-3">
        <p className="font-medium">{t("admin.backfill.failed", { rewritten: status.rewritten, remaining })}</p>
        <ul className="text-sm">
          {items.map((f) => (
            <li key={f.record_id}>
              <code>{f.record_id}</code> {f.code}
            </li>
          ))}
        </ul>
        {failures.hasNextPage ? (
          <Button type="button" variant="outline" className="self-start" disabled={failures.isFetchingNextPage} onClick={() => void failures.fetchNextPage()}>
            {t("admin.loadMore")}
          </Button>
        ) : null}
      </section>
    )
  }
  return (
    <p role="status" data-testid="backfill-banner" className="rounded-md border p-3">
      {t("admin.backfill.running", { rewritten: status.rewritten, remaining })}
    </p>
  )
}

function FieldsTab({ v, masked }: { v: EntityTypeVersion; masked: Set<string> }) {
  const t = useT()
  const props = properties(v.schema as Obj)
  const req = requiredOf(v.schema as Obj)
  return (
    <ul className="flex flex-col gap-2" aria-label={t("admin.fields.title")}>
      {Object.entries(props).map(([k, p]) => {
        const o = p as Obj
        const kind = kindOf(o)
        return (
          <li key={k} className="flex flex-wrap items-center gap-2 rounded-md border p-3">
            <span className="font-medium">{typeof o.title === "string" && o.title ? o.title : k}</span>
            <code className="text-xs text-muted-foreground">{k}</code>
            <span className={tagClass}>{kind ? t(`admin.kind.${kind}`) : t("admin.kind.other")}</span>
            {req.includes(k) ? <span className={tagClass}>{t("admin.tag.required")}</span> : null}
            {TAGS.filter((x) => o[x] === true).map((x) => (
              <span key={x} className={tagClass}>
                {t(`admin.tag.${x}`)}
              </span>
            ))}
            {masked.has(k) ? <span className={tagClass}>{t("admin.tag.masked")}</span> : null}
          </li>
        )
      })}
    </ul>
  )
}

function StatesTab({ v }: { v: EntityTypeVersion }) {
  const t = useT()
  const s = v.states as { initial?: string; states?: string[]; transitions?: { from: string; to: string }[] }
  return (
    <div className="flex flex-col gap-3">
      <p>{t("admin.states.initial", { state: s.initial ?? "" })}</p>
      <ul className="flex flex-wrap gap-2" aria-label={t("admin.states.list")}>
        {(s.states ?? []).map((x) => (
          <li key={x} className={tagClass}>
            {x}
          </li>
        ))}
      </ul>
      <ul className="flex flex-col gap-1" aria-label={t("admin.states.transitions")}>
        {(s.transitions ?? []).map((x, i) => (
          <li key={i}>{t("admin.states.transition", { from: x.from, to: x.to })}</li>
        ))}
      </ul>
    </div>
  )
}

function VersionRow({ typeKey, n }: { typeKey: string; n: number }) {
  const t = useT()
  const api = useApi()
  const tenant = useTenantId()
  const [open, setOpen] = React.useState(false)
  const q = useQuery({ queryKey: ["admin", "version", tenant, typeKey, n], enabled: open, queryFn: () => api.entityTypes.version(typeKey, n) })
  return (
    <li className="rounded-md border p-3">
      <Button type="button" variant="outline" aria-expanded={open} onClick={() => setOpen(!open)}>
        {t("admin.versions.version", { n })}
      </Button>
      {open ? (
        <div className="mt-2 text-sm" data-testid={`version-${n}`}>
          {q.isPending ? (
            <Spinner />
          ) : q.data ? (
            <>
              <p>
                {t("admin.versions.published")} <TenantDateTime value={q.data.published_at} />
              </p>
              <p>{t("admin.versions.compat", { compat: q.data.compat })}</p>
              <p>{t("admin.versions.fields", { fields: Object.keys(properties(q.data.schema as Obj)).join(", ") })}</p>
            </>
          ) : (
            <p role="alert">{t("admin.versions.failed")}</p>
          )}
        </div>
      ) : null}
    </li>
  )
}

type DraftTab = "categories" | "layout"
type Tab = "fields" | "categories" | "layout" | "states" | "versions"

export function TypeView({ typeKey }: { typeKey: string }) {
  const t = useT()
  const api = useApi()
  const tenant = useTenantId()
  const qc = useQueryClient()
  const q = useType(typeKey)
  const [tab, setTab] = React.useState<Tab>("fields")
  // The Categories tab keeps its draft while another tab shows, so it stays mounted once opened.
  const [opened, setOpened] = React.useState(false)
  const [layoutOpened, setLayoutOpened] = React.useState(false)
  const [layoutDone, setLayoutDone] = React.useState<number | null>(null)
  // Categories and Layout each keep the whole version they opened with while they hold unsaved edits (so a publish
  // sends its own If-Match and gets the 412 if someone else published). A tab with no edits follows the newest version.
  const [base, setBase] = React.useState<Partial<Record<DraftTab, EntityTypeVersion>>>({})
  const [dirty, setDirty] = React.useState<Record<DraftTab, boolean>>({ categories: false, layout: false })
  const [waiting, setWaiting] = React.useState<Record<DraftTab, boolean>>({ categories: false, layout: false })
  const [gens, setGens] = React.useState<Record<DraftTab, number>>({ categories: 0, layout: 0 })
  const mark = (x: DraftTab) => (d: boolean) => setDirty((o) => (o[x] === d ? o : { ...o, [x]: d }))
  const adopt = (x: DraftTab, to: EntityTypeVersion) => {
    setBase((b) => ({ ...b, [x]: to }))
    setDirty((o) => ({ ...o, [x]: false }))
    setWaiting((o) => ({ ...o, [x]: false }))
    setGens((g) => ({ ...g, [x]: g[x] + 1 }))
  }
  // A publish answer is not a full read (no `form_schema`): Categories may start over on it, Layout only on a full read.
  const latest = q.data
  const isAnswer = !!latest && (latest as { answer?: boolean }).answer === true
  React.useEffect(() => {
    if (!latest) return
    for (const [x, on] of [["categories", opened], ["layout", layoutOpened]] as const) {
      if (x === "layout" && isAnswer) continue
      const b = base[x]
      if (on && !b) setBase((o) => ({ ...o, [x]: latest }))
      else if (b && b.version !== latest.version && !dirty[x]) adopt(x, latest)
    }
  }, [latest, isAnswer, dirty, opened, layoutOpened])
  const access = useQuery({
    queryKey: ["admin", "access-masks", tenant, typeKey],
    queryFn: async () => {
      try {
        return (await api.access.get(typeKey)).masks
      } catch (e) {
        // Never published is no masks. Any other failure is an error: the Layout tab must not draw an unmasked preview.
        if (e instanceof NavaProblem && e.status === 404) return []
        throw e
      }
    },
  })
  if (q.isPending) return <Spinner />
  if (q.error && !q.data) return <ApiErrorState error={q.error} onRetry={() => void q.refetch()} onSignIn={() => void signIn("/admin")} />
  if (!q.data) return <Spinner />
  const v = q.data
  const tabs: Tab[] = ["fields", "categories", "layout", "states", "versions"]
  const select = (x: Tab) => {
    setTab(x)
    if (x === "categories") setOpened(true)
    if (x === "layout") setLayoutOpened(true)
  }
  const arrows = (e: React.KeyboardEvent<HTMLDivElement>) => {
    const step = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0
    if (step === 0) return
    e.preventDefault()
    const next = tabs[(tabs.indexOf(tab) + step + tabs.length) % tabs.length]!
    select(next)
    e.currentTarget.querySelector<HTMLElement>(`#tab-${next}`)?.focus()
  }
  // "Load the latest version": the draft goes only once the newer version has been read.
  const reload = (x: DraftTab) => void q.refetch().then((r) => (r.isError || !r.data ? undefined : adopt(x, r.data)))
  // After a publish the tab starts over on a full read of the type: the publish answer has no `form_schema` or `backfill`,
  // so it is never used to draw a tab. Until that read lands the publishing tab offers no Publish.
  const published = async (x: DraftTab, saved: EntityTypeVersion) => {
    setDirty((o) => ({ ...o, [x]: false }))
    setWaiting((o) => ({ ...o, [x]: true }))
    const queryKey = ["admin", "type", tenant, typeKey]
    await qc.cancelQueries({ queryKey })
    qc.setQueryData(queryKey, { ...saved, answer: true })
    await q.refetch()
  }
  const catV = base.categories ?? v
  // The Layout tab is never drawn from a publish answer. It waits for a full read (a spinner, or the error with its retry),
  // unless it holds edits: that draft stays, on the version it opened with.
  const layoutWaits = !base.layout || (!dirty.layout && (isAnswer || waiting.layout))
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-xl font-semibold">{v.name}</h1>
        <code className="text-sm text-muted-foreground">{v.key}</code>
        <span className={tagClass}>{t("admin.versions.version", { n: v.version })}</span>
        <div className="ml-auto flex gap-2">
          <Button variant="outline" render={<Link to="/admin/types/$key/edit" params={{ key: typeKey }} />}>
            {t("admin.type.edit")}
          </Button>
          <Button variant="outline" render={<Link to="/admin/types/$key/access" params={{ key: typeKey }} />}>
            {t("admin.type.access")}
          </Button>
        </div>
      </div>
      <Banner typeKey={typeKey} status={v.backfill} />
      <div role="tablist" aria-label={t("admin.type.tabs")} className="flex flex-wrap gap-2" onKeyDown={arrows}>
        {tabs.map((x) => (
          <Button key={x} role="tab" id={`tab-${x}`} aria-selected={tab === x} aria-controls={`panel-${x}`} tabIndex={tab === x ? 0 : -1} variant={tab === x ? "default" : "outline"} onClick={() => select(x)}>
            {t(`admin.tab.${x}`)}
          </Button>
        ))}
      </div>
      {opened ? (
        <div role="tabpanel" id="panel-categories" aria-labelledby="tab-categories" hidden={tab !== "categories"}>
          <CategoriesTab key={gens.categories} typeKey={typeKey} version={catV} onReload={() => reload("categories")} onDirty={mark("categories")} onPublished={(saved) => void published("categories", saved)} />
        </div>
      ) : null}
      {layoutOpened ? (
        <div role="tabpanel" id="panel-layout" aria-labelledby="tab-layout" hidden={tab !== "layout"}>
          {access.isPending ? (
            <Spinner />
          ) : isBlocking(access.error, access.data !== undefined) ? (
            <ApiErrorState error={access.error} onRetry={() => void access.refetch()} onSignIn={() => void signIn("/admin")} />
          ) : layoutWaits ? (
            <>
              <div role="status" aria-live="polite" data-testid="layout-status" className={layoutDone !== null ? "rounded-md border bg-card p-3 text-sm" : "sr-only"}>
                {layoutDone !== null ? t("admin.layout.published", { n: layoutDone }) : ""}
              </div>
              {q.isError ? <ApiErrorState error={q.error} onRetry={() => void q.refetch()} onSignIn={() => void signIn("/admin")} /> : <Spinner />}
            </>
          ) : (
          <LayoutTab key={gens.layout} typeKey={typeKey} version={base.layout!} masked={maskedFields(access.data)} onDirty={mark("layout")} onPublished={(saved) => { setLayoutDone(saved.version); void published("layout", saved) }} notice={layoutDone} onEdit={() => setLayoutDone(null)} />
          )}
        </div>
      ) : null}
      {tab !== "categories" && tab !== "layout" ? (
        <div role="tabpanel" id={`panel-${tab}`} aria-labelledby={`tab-${tab}`}>
          {tab === "fields" ? <FieldsTab v={v} masked={maskedFields(access.data)} /> : null}
          {tab === "states" ? <StatesTab v={v} /> : null}
          {tab === "versions" ? (
            <ul className="flex flex-col gap-2" aria-label={t("admin.tab.versions")}>
              {Array.from({ length: v.version }, (_, i) => v.version - i).map((n) => (
                <VersionRow key={n} typeKey={typeKey} n={n} />
              ))}
            </ul>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}
