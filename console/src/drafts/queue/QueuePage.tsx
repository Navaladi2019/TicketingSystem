// Draft 1 (S57-T1): Workspace / Queue with search (jump to record), counts and bulk select.
// Provisional: it runs on a QueueClient, which the route gives it; the M1 queue that S48 builds is not touched.
import * as React from "react"
import {
  Button,
  Checkbox,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Input,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@nava/ui"
import { CheckIcon, InfoIcon, RefreshCwIcon, SearchIcon, XIcon } from "lucide-react"

import { StatePanel } from "~/states/states"
import { DraftTag } from "../DraftTag"
import { useDraftT, type DraftMessageId, type DraftTranslate } from "../i18n"
import type { QueueColumn, QueueCount, QueueFilter, QueuePerson, QueueRow, QueueSort, QueueState, QueueTab, QueueView } from "../provisional"
import type { QueueClient } from "./client"

const HEAD = "text-[11px] font-semibold uppercase tracking-wider text-muted-foreground"
const TABS: QueueTab[] = ["all", "unassigned", "high_urgency", "on_hold"]
const DEFAULT_STATES: QueueState[] = ["new", "in_progress", "on_hold"]
const ALL_STATES: QueueState[] = ["new", "in_progress", "on_hold", "resolved"]
const DEFAULT_GROUPS = ["Network", "Service desk"]
const ALL_GROUPS = ["Network", "Service desk", "Facilities"]
const SORTS: QueueSort[] = ["updated", "number", "urgency"]
const COLUMNS: QueueColumn[] = ["summary", "state", "urgency", "assignee", "requester", "updated"]

const isEditable = (el: EventTarget | null) => el instanceof HTMLElement && (el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName))

function count(t: DraftTranslate, c: QueueCount) {
  return t(c.capped ? "drafts.queue.countCapped" : "drafts.queue.count", { value: c.value })
}

function ago(t: DraftTranslate, minutes: number) {
  return minutes < 60 ? t("drafts.queue.agoMinutes", { n: minutes }) : t("drafts.queue.agoHours", { n: Math.floor(minutes / 60) })
}

const URGENCY_TONE = {
  high: { text: "text-destructive", bar: "bg-destructive" },
  medium: { text: "text-[var(--nava-color-warning)]", bar: "bg-[var(--nava-color-warning)]" },
  low: { text: "text-muted-foreground", bar: "bg-muted-foreground" },
} as const

const STATE_DOT: Record<QueueState, string> = {
  new: "bg-[var(--nava-color-accent)]",
  in_progress: "bg-[var(--nava-color-accent)]",
  on_hold: "bg-[var(--nava-color-warning)]",
  resolved: "bg-[var(--nava-color-success)]",
}

function Urgency({ t, row }: { t: DraftTranslate; row: QueueRow }) {
  const level = row.urgency === "high" ? 3 : row.urgency === "medium" ? 2 : 1
  const tone = URGENCY_TONE[row.urgency]
  return (
    <span className={`inline-flex items-center gap-2 ${tone.text}`}>
      <span aria-hidden="true" className="inline-flex items-end gap-0.5">
        {(["h-1.5", "h-2", "h-3"] as const).map((h, i) => (
          <span key={h} className={`w-1 rounded-sm ${h} ${i < level ? tone.bar : "bg-muted"}`} />
        ))}
      </span>
      {t(`drafts.queue.urgency.${row.urgency}`)}
    </span>
  )
}

function Avatar({ name }: { name: string }) {
  const letters = name.split(/\s+/).filter(Boolean).slice(0, 2).map((w) => Array.from(w)[0] ?? "").join("").toUpperCase()
  return (
    <span aria-hidden="true" className="grid size-5 place-items-center rounded-full bg-accent text-[10px] font-semibold text-accent-foreground">
      {letters}
    </span>
  )
}

export function QueuePage({ client }: { client: QueueClient }) {
  const t = useDraftT()
  const [filter, setFilterState] = React.useState<QueueFilter>({ tab: "all", states: DEFAULT_STATES, groups: DEFAULT_GROUPS })
  const [chips, setChips] = React.useState({ state: true, group: true })
  const [sort, setSort] = React.useState<QueueSort>("updated")
  const [columns, setColumns] = React.useState<Set<QueueColumn>>(new Set(COLUMNS))
  const [view, setView] = React.useState<QueueView | null>(null)
  const [failed, setFailed] = React.useState(false)
  const [reload, setReload] = React.useState(0)
  const [selected, setSelected] = React.useState<Set<string>>(new Set())
  const [people, setPeople] = React.useState<QueuePerson[]>([])
  const [activeId, setActiveId] = React.useState<string | null>(null)
  const [message, setMessage] = React.useState<{ text: string; undo?: () => void; alert?: boolean } | null>(null)
  const [jumpValue, setJumpValue] = React.useState("")
  const jumpRef = React.useRef<HTMLInputElement>(null)
  const anchor = React.useRef<string | null>(null)
  const shift = React.useRef(false)

  // A filter change clears the selection (a sort does not).
  const setFilter = (next: QueueFilter) => {
    setFilterState(next)
    setSelected(new Set())
    anchor.current = null
  }

  React.useEffect(() => {
    let live = true
    setFailed(false)
    client.list({ filter, sort }).then(
      (v) => live && setView(v),
      () => live && setFailed(true),
    )
    return () => {
      live = false
    }
  }, [client, filter, sort, reload])
  React.useEffect(() => {
    let live = true
    void client.assignees().then((p) => live && setPeople(p), () => {})
    return () => {
      live = false
    }
  }, [client])

  const rows = view?.rows ?? []

  // Ctrl K focuses jump-to; J / K move the active row, Enter opens it.
  const latest = React.useRef({ rows, activeId })
  latest.current = { rows, activeId }
  React.useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const { rows, activeId } = latest.current
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
        e.preventDefault()
        jumpRef.current?.focus()
        return
      }
      if (e.ctrlKey || e.metaKey || e.altKey || isEditable(e.target)) return
      const at = rows.findIndex((r) => r.id === activeId)
      if (e.key === "j" || e.key === "k") {
        const next = rows[Math.max(0, Math.min(rows.length - 1, e.key === "j" ? at + 1 : at < 0 ? 0 : at - 1))]
        if (next) {
          setActiveId(next.id)
          document.querySelector(`[data-row-id="${CSS.escape(next.id)}"]`)?.scrollIntoView?.({ block: "nearest" })
        }
      } else if (e.key === "Enter" && at >= 0 && (e.target === document.body || (e.target instanceof HTMLElement && e.target.closest("tr[data-row-id]")))) {
        const row = rows[at]
        if (row) open(row.number)
      }
    }
    document.addEventListener("keydown", onKey)
    return () => document.removeEventListener("keydown", onKey)
    // Bound once: reads rows and activeId through `latest`; open() only sets state
  }, [])

  function open(number: string) {
    setMessage({ text: t("drafts.queue.jumpOpened", { number }) })
  }

  async function jump(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const number = jumpValue.trim()
    if (!number) return
    const found = await client.findByNumber(number).catch(() => null)
    if (found) {
      setActiveId(found.id)
      open(found.number)
    } else setMessage({ text: t("drafts.queue.jumpNone", { number }), alert: true })
  }

  function toggle(id: string, checked: boolean) {
    const next = new Set(selected)
    const from = anchor.current ? rows.findIndex((r) => r.id === anchor.current) : -1
    const to = rows.findIndex((r) => r.id === id)
    if (shift.current && from >= 0 && to >= 0) {
      for (const r of rows.slice(Math.min(from, to), Math.max(from, to) + 1)) {
        if (checked) next.add(r.id)
        else next.delete(r.id)
      }
    } else if (checked) next.add(id)
    else next.delete(id)
    anchor.current = id
    setSelected(next)
  }

  async function assign(to: QueuePerson) {
    const ids = [...selected]
    try {
      const done = await client.assign(ids, to)
      setSelected(new Set())
      setReload((n) => n + 1)
      setMessage({
        text: t("drafts.queue.assigned", { n: done.rows.length, name: to.name }),
        undo: () => {
          void done.undo().then(() => {
            setReload((n) => n + 1)
            setMessage({ text: t("drafts.queue.undone") })
          })
        },
      })
    } catch {
      setMessage({ text: t("drafts.queue.assignFailed"), alert: true })
    }
  }

  const removed = [...(chips.state ? [] : (["state"] as const)), ...(chips.group ? [] : (["group"] as const))]
  const allSelected = rows.length > 0 && rows.every((r) => selected.has(r.id))
  const col = (c: QueueColumn) => columns.has(c)

  return (
    <section aria-labelledby="drafts-queue-title" className="flex flex-col gap-4">
      <div>
        <p className="text-sm text-muted-foreground">{t("drafts.queue.breadcrumb")}</p>
        <div className="flex flex-wrap items-center gap-3">
          <h1 id="drafts-queue-title" className="text-xl font-semibold">
            {t("drafts.queue.title")}
          </h1>
          <DraftTag />
          {view ? <span className="rounded-full bg-muted px-2 py-0.5 text-sm tabular-nums text-muted-foreground">{t("drafts.queue.open", { n: view.counts.all.value })}</span> : null}
          <div className="flex-1" />
          <form onSubmit={(e) => void jump(e)} role="search" className="flex items-center gap-2">
            <label className="relative flex items-center">
              <span className="sr-only">{t("drafts.queue.jumpLabel")}</span>
              <SearchIcon aria-hidden="true" className="pointer-events-none absolute left-2 size-4 text-muted-foreground" />
              <Input ref={jumpRef} value={jumpValue} onChange={(e) => setJumpValue(e.target.value)} placeholder={t("drafts.queue.jump")} autoComplete="off" className="h-8 w-64 pl-8" />
            </label>
            <kbd className="rounded border px-1.5 py-0.5 text-xs text-muted-foreground">{t("drafts.queue.jumpHint")}</kbd>
          </form>
          <Button variant="outline" size="sm" onClick={() => setReload((n) => n + 1)}>
            <RefreshCwIcon aria-hidden="true" />
            {t("drafts.queue.refresh")}
          </Button>
        </div>
      </div>

      <div role="group" aria-label={t("drafts.queue.tabs")} className="flex gap-4 border-b">
        {TABS.map((tab) => (
          <button
            key={tab}
            type="button"
            aria-pressed={filter.tab === tab}
            onClick={() => filter.tab !== tab && setFilter({ ...filter, tab })}
            className={`-mb-px flex items-center gap-2 border-b-2 px-1 py-2 text-sm ${filter.tab === tab ? "border-primary font-semibold text-primary" : "border-transparent text-muted-foreground"}`}
          >
            {t(`drafts.queue.tab.${tab}`)}
            <span className="text-xs tabular-nums" data-testid={`count-${tab}`}>
              {view ? count(t, view.counts[tab]) : null}
            </span>
          </button>
        ))}
      </div>

      <div className="flex flex-wrap items-center gap-2">
        {selected.size > 0 ? (
          <div className="flex items-center gap-3 rounded-lg border bg-muted px-3 py-1" data-testid="selection-bar">
            <span className="font-medium">{t("drafts.queue.selected", { n: selected.size })}</span>
            <span aria-hidden="true">·</span>
            <DropdownMenu>
              <DropdownMenuTrigger render={<Button variant="outline" size="sm" />}>{t("drafts.queue.assignTo")}</DropdownMenuTrigger>
              <DropdownMenuContent>
                {people.map((p) => (
                  <DropdownMenuItem key={p.id} onSelect={() => void assign(p)}>
                    {p.name}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuContent>
            </DropdownMenu>
            <span aria-hidden="true">·</span>
            <Button variant="ghost" size="sm" onClick={() => setSelected(new Set())}>
              {t("drafts.queue.clear")}
            </Button>
          </div>
        ) : (
          <div role="group" aria-label={t("drafts.queue.filters")} className="flex flex-wrap items-center gap-2">
          {chips.state ? (
            <Chip
              label={t("drafts.queue.filter.state", { value: filter.states.map((s) => t(`drafts.queue.state.${s}`)).join(", ") })}
              remove={t("drafts.queue.filter.remove", { name: t("drafts.queue.filter.stateName") })}
              onRemove={() => {
                setChips({ ...chips, state: false })
                setFilter({ ...filter, states: ALL_STATES })
              }}
            />
          ) : null}
          {chips.group ? (
            <Chip
              label={t("drafts.queue.filter.group", { value: filter.groups.join(", ") })}
              remove={t("drafts.queue.filter.remove", { name: t("drafts.queue.filter.groupName") })}
              onRemove={() => {
                setChips({ ...chips, group: false })
                setFilter({ ...filter, groups: ALL_GROUPS })
              }}
            />
          ) : null}
          {view?.indexing ? (
            <span className="inline-flex items-center gap-1 rounded-full border border-[var(--nava-color-warning-border)] bg-[var(--nava-color-warning-subtle)] px-2 py-0.5 text-sm text-[var(--nava-color-warning)]" title={t("drafts.queue.indexingHint")}>
              {t("drafts.queue.indexing", { field: view.indexing.field, percent: view.indexing.percent })}
              <InfoIcon aria-hidden="true" className="size-3.5" />
            </span>
          ) : null}
          <DropdownMenu>
            <DropdownMenuTrigger render={<Button variant="outline" size="sm" disabled={removed.length === 0} />}>{t("drafts.queue.filter.add")}</DropdownMenuTrigger>
            <DropdownMenuContent>
              {removed.map((name) => (
                <DropdownMenuItem
                  key={name}
                  onSelect={() => {
                    setChips({ ...chips, [name]: true })
                    setFilter(name === "state" ? { ...filter, states: DEFAULT_STATES } : { ...filter, groups: DEFAULT_GROUPS })
                  }}
                >
                  {t(`drafts.queue.filter.addNamed.${name}`)}
                </DropdownMenuItem>
              ))}
            </DropdownMenuContent>
          </DropdownMenu>
          </div>
        )}
        <div className="flex-1" />
        <DropdownMenu>
          <DropdownMenuTrigger render={<Button variant="outline" size="sm" />}>{t("drafts.queue.sort", { by: t(`drafts.queue.sortBy.${sort}`) })}</DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            {SORTS.map((s) => (
              <DropdownMenuItem key={s} onSelect={() => setSort(s)}>
                {sort === s ? <CheckIcon aria-hidden="true" /> : null}
                {t(`drafts.queue.sortBy.${s}`)}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
        <DropdownMenu>
          <DropdownMenuTrigger render={<Button variant="outline" size="sm" />}>{t("drafts.queue.columns")}</DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            {COLUMNS.map((c) => (
              <DropdownMenuItem
                key={c}
                onSelect={() => {
                  const next = new Set(columns)
                  if (next.has(c)) next.delete(c)
                    else next.add(c)
                  setColumns(next)
                }}
              >
                {col(c) ? <CheckIcon aria-hidden="true" /> : null}
                {t(`drafts.queue.col.${c}`)}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      </div>

      <div role="status" aria-live="polite" data-testid="queue-status" className={message ? "flex items-center gap-3 rounded-lg border bg-card px-3 py-2 text-sm" : "sr-only"}>
        {message ? (
          <>
            <span className={message.alert ? "text-destructive" : ""}>{message.text}</span>
            {message.undo ? (
              <Button variant="outline" size="sm" onClick={message.undo}>
                {t("drafts.queue.undo")}
              </Button>
            ) : null}
          </>
        ) : null}
      </div>

      {failed ? (
        <StatePanel
          testId="drafts-queue-error"
          icon={<XIcon className="size-10" />}
          title={t("drafts.queue.error.title")}
          body={t("drafts.queue.error.body")}
          alert
        >
          <Button onClick={() => setReload((n) => n + 1)}>{t("drafts.queue.error.retry")}</Button>
        </StatePanel>
      ) : !view ? (
        <p data-testid="drafts-queue-loading" className="p-6 text-center text-muted-foreground">
          {t("drafts.queue.loading")}
        </p>
      ) : rows.length === 0 ? (
        <StatePanel testId="drafts-queue-empty" icon={<SearchIcon className="size-10" />} title={t("drafts.queue.empty.title")} body={t("drafts.queue.empty.body")} />
      ) : (
        <div className="rounded-lg border bg-card">
          <Table aria-label={t("drafts.queue.table")}>
            <TableHeader className="bg-muted/60">
              <TableRow>
                <TableHead className={`${HEAD} w-10`}>
                  <Checkbox
                    aria-label={t("drafts.queue.selectAll")}
                    checked={allSelected ? true : selected.size > 0 ? "indeterminate" : false}
                    onCheckedChange={(next) => {
                      anchor.current = null
                      setSelected(next === true ? new Set(rows.map((r) => r.id)) : new Set())
                    }}
                  />
                </TableHead>
                <TableHead className={HEAD}>{t("drafts.queue.col.number")}</TableHead>
                {col("summary") ? <TableHead className={HEAD}>{t("drafts.queue.col.summary")}</TableHead> : null}
                {col("state") ? <TableHead className={HEAD}>{t("drafts.queue.col.state")}</TableHead> : null}
                {col("urgency") ? <TableHead className={HEAD}>{t("drafts.queue.col.urgency")}</TableHead> : null}
                {col("assignee") ? <TableHead className={HEAD}>{t("drafts.queue.col.assignee")}</TableHead> : null}
                {col("requester") ? <TableHead className={HEAD}>{t("drafts.queue.col.requester")}</TableHead> : null}
                {col("updated") ? <TableHead className={`${HEAD} text-right`}>{t("drafts.queue.col.updated")}</TableHead> : null}
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((r) => (
                <TableRow key={r.id} data-row-id={r.id} data-active={activeId === r.id ? "" : undefined} aria-current={activeId === r.id ? "true" : undefined} data-state={selected.has(r.id) ? "selected" : undefined} onClick={() => setActiveId(r.id)} className={activeId === r.id ? "border-l-[3px] border-l-primary bg-accent/50" : ""}>
                  <TableCell>
                    <Checkbox
                      aria-label={t("drafts.queue.selectRow", { number: r.number })}
                      checked={selected.has(r.id)}
                      onClickCapture={(e: React.MouseEvent) => {
                        shift.current = e.shiftKey
                      }}
                      onCheckedChange={(next) => toggle(r.id, next === true)}
                    />
                  </TableCell>
                  <TableCell className={`tabular-nums ${activeId === r.id ? "font-semibold text-primary" : "font-medium"}`}>{r.number}</TableCell>
                  {col("summary") ? (
                    <TableCell>
                      <div>{r.summary}</div>
                      <div className="text-xs text-muted-foreground">{r.group}</div>
                    </TableCell>
                  ) : null}
                  {col("state") ? (
                    <TableCell>
                      <span className="inline-flex items-center gap-2">
                        <span aria-hidden="true" className={`size-2 rounded-full ${STATE_DOT[r.state]}`} />
                        {t(`drafts.queue.state.${r.state}` as DraftMessageId)}
                      </span>
                    </TableCell>
                  ) : null}
                  {col("urgency") ? (
                    <TableCell>
                      <Urgency t={t} row={r} />
                    </TableCell>
                  ) : null}
                  {col("assignee") ? (
                    <TableCell>
                      {r.assignee ? (
                        <span className="inline-flex items-center gap-2">
                          <Avatar name={r.assignee.name} />
                          {r.assignee.name}
                        </span>
                      ) : (
                        <span className="italic text-muted-foreground">{t("drafts.queue.unassigned")}</span>
                      )}
                    </TableCell>
                  ) : null}
                  {col("requester") ? <TableCell>{r.requester}</TableCell> : null}
                  {col("updated") ? <TableCell className="text-right tabular-nums text-muted-foreground">{ago(t, r.updated_minutes_ago)}</TableCell> : null}
                </TableRow>
              ))}
            </TableBody>
          </Table>
          <div className="flex justify-between border-t px-4 py-2 text-sm text-muted-foreground">
            <span>{t("drafts.queue.showing", { n: rows.length, total: count(t, view.total) })}</span>
            <span>{t("drafts.queue.keys")}</span>
          </div>
        </div>
      )}
    </section>
  )
}

function Chip({ label, remove, onRemove }: { label: string; remove: string; onRemove: () => void }) {
  return (
    <span className="inline-flex items-center gap-1 rounded-full border bg-card py-0.5 pr-0.5 pl-3 text-sm">
      {label}
      <Button variant="ghost" size="icon-sm" aria-label={remove} onClick={onRemove}>
        <XIcon aria-hidden="true" />
      </Button>
    </span>
  )
}
