// The fulfiller's queue (S48, ADR-013 D8): the tickets assigned to the caller's groups, by state, as a server-sorted,
// cursor-paged @nava/ui DataTable. Which type, states and sort are in the URL, so New ticket's Cancel and the
// browser's Back return to the same view. No field the API masked is drawn: a masked state reads "", a masked
// person or group is absent from the response, and only keys the response carries are shown.
import * as React from "react"
import { Link } from "@tanstack/react-router"
import { Button, DataTable, type ColumnDef, type SortingState } from "@nava/ui"
import { describeTotal, NavaProblem, type TotalView, type components } from "@nava/sdk"
import { HourglassIcon, InboxIcon, PlusIcon, UsersIcon } from "lucide-react"

import { signIn } from "~/auth/session"
import { useMe } from "~/hooks/useMe"
import { useDisplayTimeZone } from "~/hooks/useDisplayTimeZone"
import { usePrincipalNames } from "~/hooks/usePrincipalNames"
import { TenantDateTime } from "~/i18n/TenantDateTime"
import { useT, type Translate } from "~/i18n/i18n"
import { useRaisableTypes, useTypeSchema, summaryOf } from "~/shared/raise/data"
import { ApiErrorState, FIELD_NOT_READY_CODE, Spinner, StatePanel } from "~/states/states"
import { DEFAULT_SORT, openStates, sortingOf, sortParam, stateChoices, useFulfilTypes, useNoGroupCount, useQueuePage, type QueueView } from "./data"

type NavaRecord = components["schemas"]["Record"]

export interface QueueSearch {
  /** The entity type. */
  type?: string
  /** Comma-separated states; absent means the open ones. */
  states?: string
  sort?: string
  /** `none` is the No group view; absent (or anything else) is My groups. */
  view?: "none"
}

export function parseQueueSearch(raw: Record<string, unknown>): QueueSearch {
  const str = (v: unknown) => (typeof v === "string" && v !== "" ? v : undefined)
  const out: QueueSearch = {}
  const type = str(raw.type)
  const states = typeof raw.states === "string" ? raw.states : undefined
  const sort = str(raw.sort)
  if (type) out.type = type
  if (states !== undefined) out.states = states
  if (sort) out.sort = sort
  if (raw.view === "none") out.view = "none"
  return out
}

const personId = (r: NavaRecord, key: "assignee" | "requester"): string | undefined => {
  const v = r.data[key]
  return typeof v === "string" && v !== "" ? v : undefined
}

function countLabel(t: Translate, view: TotalView | undefined) {
  return (text: string) => t(view?.state === "capped" ? "workspace.queue.count.capped" : view?.state === "unknown" ? "workspace.queue.count.unknown" : "workspace.queue.count.exact", { text })
}

interface TableProps {
  type: string
  view: QueueView
  groupIds: readonly string[]
  states: readonly string[]
  sort: string
  tenantId: string
  /** Top-level properties the caller may read (capabilities.readable): a column of any other is not drawn. */
  readable: ReadonlySet<string>
  /** The type has states and none is ticked: nothing can match, so nothing is asked. */
  noStates: boolean
  onSort: (sort: string) => void
  onClearFilters: () => void
}

function EmptyFilter({ onClear, view }: { onClear: () => void; view: QueueView }) {
  const t = useT()
  const none = view === "none"
  return (
    <StatePanel
      testId="queue-empty"
      icon={<InboxIcon className="size-10" />}
      title={t(none ? "workspace.queue.none.empty.title" : "workspace.queue.empty.title")}
      body={t(none ? "workspace.queue.none.empty.body" : "workspace.queue.empty.body")}
    >
      <Button variant="outline" onClick={onClear}>
        {t("workspace.queue.clearFilters")}
      </Button>
    </StatePanel>
  )
}

/** One result set. The parent keys it by type, states and sort, so paging state starts fresh with each. */
function QueueTable({ type, view, groupIds, states, sort, tenantId, readable, noStates, onSort, onClearFilters }: TableProps) {
  const t = useT()
  const schema = useTypeSchema(type)
  // The cursors of the pages shown so far: `before` is how many tickets came earlier, for the count.
  const [pages, setPages] = React.useState<{ cursor: string | undefined; before: number }[]>([{ cursor: undefined, before: 0 }])
  const at = pages[pages.length - 1]!
  const q = useQueuePage({ type, view, groupIds, states, sort, cursor: at.cursor }, tenantId, (view === "none" || groupIds.length > 0) && !noStates)
  const best = React.useRef<TotalView | undefined>(undefined)
  const items = q.data?.items ?? []
  const names = usePrincipalNames(
    items.flatMap((r) => [personId(r, "assignee"), personId(r, "requester")].filter((x): x is string => x !== undefined)),
    tenantId,
  )

  const columns = React.useMemo<ColumnDef<NavaRecord, unknown>[]>(
    () => {
      const all: (ColumnDef<NavaRecord, unknown> | false)[] = [
      {
        id: "number",
        header: t("workspace.queue.col.number"),
        enableSorting: false,
        cell: ({ row }) => (
          <Link to="/workspace/tickets/$type/$id" params={{ type, id: row.original.id }} className="font-medium tabular-nums text-primary hover:underline" aria-label={t("workspace.queue.open", { number: row.original.number })}>
            {row.original.number}
          </Link>
        ),
      },
      { id: "summary", header: t("workspace.queue.col.summary"), enableSorting: false, cell: ({ row }) => <span className="block max-w-prose whitespace-normal">{summaryOf(schema.data, row.original.data)}</span> },
      // A masked state is "" and no state of the model: it is never drawn as one.
      readable.has("state") && { id: "state", accessorFn: (r) => r.state, header: t("workspace.queue.col.state"), cell: ({ row }) => row.original.state },
      readable.has("assignee") && {
        id: "assignee",
        header: t("workspace.queue.col.assignee"),
        enableSorting: false,
        cell: ({ row }) => {
          const id = personId(row.original, "assignee")
          return id ? names.nameOf(id) : <span className="italic text-muted-foreground">{t("workspace.queue.unassigned")}</span>
        },
      },
      readable.has("requester") && {
        id: "requester",
        header: t("workspace.queue.col.requester"),
        enableSorting: false,
        cell: ({ row }) => {
          const id = personId(row.original, "requester")
          return id ? names.nameOf(id) : ""
        },
      },
      { id: "updated_at", accessorFn: (r) => r.updated_at, header: t("workspace.queue.col.updated"), cell: ({ row }) => <TenantDateTime value={row.original.updated_at} /> },
      ]
      return all.filter((c): c is ColumnDef<NavaRecord, unknown> => c !== false)
    },
    [t, type, schema.data, names, readable],
  )

  if (view === "mine" && groupIds.length === 0) {
    return <StatePanel testId="queue-no-groups" icon={<UsersIcon className="size-10" />} title={t("workspace.queue.noGroups.title")} body={t("workspace.queue.noGroups.body")} />
  }
  if (noStates) return <EmptyFilter onClear={onClearFilters} view={view} />
  if (q.error) {
    const e = q.error
    if (e instanceof NavaProblem && e.code === FIELD_NOT_READY_CODE) {
      return (
        <StatePanel
          testId="queue-field-not-ready"
          icon={<HourglassIcon className="size-10" />}
          title={e.indexProgress === undefined ? t("workspace.queue.notReady.unknown") : t("workspace.queue.notReady", { percent: e.indexProgress })}
          body={t("workspace.queue.notReady.body")}
        >
          <Button variant="outline" onClick={() => void q.refetch()}>
            {t("workspace.queue.retry")}
          </Button>
        </StatePanel>
      )
    }
    return <ApiErrorState error={e} onRetry={() => void q.refetch()} onSignIn={() => void signIn("/workspace")} />
  }
  if (!q.data) return <Spinner />
  if (items.length === 0 && pages.length === 1) return <EmptyFilter onClear={onClearFilters} view={view} />
  const total = describeTotal(q.data, at.before + items.length, best.current)
  best.current = total
  const sorting = sortingOf(sort)
  return (
    <div data-testid="queue-table" data-total-state={total.state} aria-busy={q.isFetching}>
      <DataTable
        caption={t(view === "none" ? "workspace.queue.none.caption" : "workspace.queue.caption")}
        columns={columns}
        data={items}
        getRowId={(r) => r.id}
        labels={{ previous: t("workspace.queue.previous"), next: t("workspace.queue.next"), empty: t("workspace.queue.empty.title"), total: countLabel(t, total) }}
        sorting={sorting}
        onSortingChange={(updater) => onSort(sortParam(typeof updater === "function" ? updater(sorting) : updater))}
        cursor={q.data.next_cursor}
        onNextPage={(cursor) => setPages((p) => (p[p.length - 1]!.cursor === cursor ? p : [...p, { cursor, before: at.before + items.length }]))}
        onPrevPage={pages.length > 1 ? () => setPages((p) => p.slice(0, -1)) : undefined}
        total={{ text: total.text }}
      />
    </div>
  )
}

const VIEWS: readonly QueueView[] = ["mine", "none"]

/** The My groups / No group tabs (ARIA tabs pattern: one tab stop, arrows, Home and End move and select). */
function ViewTabs({ view, count, onView }: { view: QueueView; count: string | undefined; onView: (v: QueueView) => void }) {
  const t = useT()
  const refs = React.useRef<Record<QueueView, HTMLButtonElement | null>>({ mine: null, none: null })
  const move = (e: React.KeyboardEvent, from: QueueView) => {
    const at = VIEWS.indexOf(from)
    const to = e.key === "ArrowRight" ? VIEWS[(at + 1) % VIEWS.length] : e.key === "ArrowLeft" ? VIEWS[(at + VIEWS.length - 1) % VIEWS.length] : e.key === "Home" ? VIEWS[0] : e.key === "End" ? VIEWS[VIEWS.length - 1] : undefined
    if (!to) return
    e.preventDefault()
    onView(to)
    refs.current[to]?.focus()
  }
  return (
    <div role="tablist" aria-label={t("workspace.queue.views")} className="flex gap-1 border-b">
      {VIEWS.map((v) => (
        <button
          key={v}
          ref={(el) => {
            refs.current[v] = el
          }}
          type="button"
          role="tab"
          id={`queue-tab-${v}`}
          aria-selected={view === v}
          aria-controls="queue-panel"
          tabIndex={view === v ? 0 : -1}
          className={`-mb-px border-b-2 px-3 py-1.5 text-sm font-medium ${view === v ? "border-primary text-foreground" : "border-transparent text-muted-foreground hover:text-foreground"}`}
          onClick={() => onView(v)}
          onKeyDown={(e) => move(e, v)}
        >
          {v === "mine" ? t("workspace.queue.tab.mine") : count === undefined ? t("workspace.queue.tab.none") : t("workspace.queue.tab.noneCount", { count })}
        </button>
      ))}
    </div>
  )
}

/** The tabs with the No group count, which is the same first-page query the No group view runs. */
function QueueTabs({ type, states, sort, tenantId, enabled, view, onView }: { type: string; states: readonly string[]; sort: string; tenantId: string; enabled: boolean; view: QueueView; onView: (v: QueueView) => void }) {
  const count = useNoGroupCount({ type, states, sort }, tenantId, enabled)
  return <ViewTabs view={view} count={count} onView={onView} />
}

export interface QueueProps {
  search: QueueSearch
  onSearch: (next: QueueSearch) => void
}

/** The workspace home. */
export function Queue({ search, onSearch }: QueueProps) {
  const t = useT()
  const me = useMe()
  const fulfil = useFulfilTypes()
  const raisable = useRaisableTypes()
  const type = search.type && fulfil.types.some((x) => x.key === search.type) ? search.type : fulfil.types[0]?.key
  const { zone } = useDisplayTimeZone()
  const schema = useTypeSchema(type ?? "", type !== undefined)
  if (!me.data || fulfil.isPending || raisable.isPending) return <Spinner />
  if (fulfil.error) return <ApiErrorState error={fulfil.error} onRetry={fulfil.refetch} onSignIn={() => void signIn("/workspace")} />
  if (type && schema.isPending && !schema.isError) return <Spinner />
  if (!type) return <StatePanel testId="queue-no-types" icon={<InboxIcon className="size-10" />} title={t("workspace.queue.noTypes.title")} body={t("workspace.queue.noTypes.body")} />
  const readable = new Set(fulfil.types.find((x) => x.key === type)?.caps?.readable ?? [])
  // A property the caller cannot read is not a column, a filter or a sort (the API answers 400 masked_field to them).
  // Without the assignment group there is no queue to show; the page around it stays, so another type can be chosen.
  const unavailable = !readable.has("assignment_group")
  const choices = readable.has("state") ? stateChoices(schema.data) : []
  const states = search.states !== undefined ? search.states.split(",").filter((s) => s !== "") : openStates(choices)
  const sort = search.sort === undefined || (search.sort.replace(/^-/, "") === "state" && !readable.has("state")) ? DEFAULT_SORT : search.sort
  const groupIds = me.data.groups
  // Without the assignment group there is no tab bar and no count request, whatever the URL says.
  const view: QueueView = !unavailable && search.view === "none" ? "none" : "mine"
  const noStates = choices.length > 0 && states.length === 0
  // New ticket is offered only when some type's capabilities carry `create` (the server still decides).
  const canCreate = raisable.types.length > 0
  const set = (patch: Partial<QueueSearch>) => onSearch({ ...search, ...patch })
  return (
    <section data-testid="area-workspace" className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-xl font-semibold">{t("workspace.queue.title")}</h1>
        <div className="flex-1" />
        {fulfil.types.length > 1 ? (
          <label className="flex items-center gap-2 text-sm">
            {t("workspace.queue.type")}
            <select className="h-8 rounded-lg border border-input bg-transparent px-2" value={type} onChange={(e) => onSearch({ type: e.target.value, ...(search.view === "none" ? { view: "none" as const } : {}) })}>
              {fulfil.types.map((x) => (
                <option key={x.key} value={x.key}>
                  {x.name}
                </option>
              ))}
            </select>
          </label>
        ) : null}
        {canCreate ? (
          <Button render={<Link to="/workspace/new" search={search} />}>
            <PlusIcon aria-hidden="true" />
            {t("workspace.new.button")}
          </Button>
        ) : null}
      </div>
      <p className="-mt-2 text-sm text-muted-foreground">{t("time.zoneCaption", { zone })}</p>
      {unavailable ? (
        <StatePanel testId="queue-unavailable" icon={<UsersIcon className="size-10" />} title={t("workspace.queue.unavailable.title")} body={t("workspace.queue.unavailable.body")} />
      ) : null}
      {unavailable ? null : (
        <QueueTabs
          type={type}
          states={states}
          sort={sort}
          tenantId={me.data.tenant_id}
          enabled={!noStates}
          view={view}
          onView={(v) => {
            const { view: _drop, ...rest } = search
            onSearch(v === "none" ? { ...rest, view: "none" } : rest)
          }}
        />
      )}
      {unavailable ? null : (
        <div role="tabpanel" id="queue-panel" aria-labelledby={`queue-tab-${view}`} className="flex flex-col gap-4">
          {choices.length > 0 ? (
            <fieldset className="flex flex-wrap items-center gap-x-4 gap-y-1">
              <legend className="sr-only">{t("workspace.queue.states")}</legend>
              <span aria-hidden="true" className="text-sm text-muted-foreground">
                {t("workspace.queue.states")}
              </span>
              {choices.map((s) => (
                <label key={s} className="flex items-center gap-1.5 text-sm">
                  <input
                    type="checkbox"
                    className="size-4"
                    checked={states.includes(s)}
                    onChange={(e) => set({ states: choices.filter((c) => (c === s ? e.target.checked : states.includes(c))).join(",") })}
                  />
                  {s}
                </label>
              ))}
            </fieldset>
          ) : null}
          <QueueTable
            key={`${type}|${view}|${[...states].sort().join(",")}|${sort}`}
            type={type}
            view={view}
            groupIds={groupIds}
            states={states}
            sort={sort}
            tenantId={me.data.tenant_id}
            readable={readable}
            noStates={noStates}
            onSort={(next) => set({ sort: next })}
            onClearFilters={() => onSearch({ type, states: choices.join(","), ...(search.view === "none" ? { view: "none" as const } : {}) })}
          />
        </div>
      )}
    </section>
  )
}
