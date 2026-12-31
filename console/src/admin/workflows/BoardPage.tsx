// Admin / Workflow board (Stitch: Step selected ffeafd5ac8364c92a068ace76c7d6f3c, Failed selected
// 65b1f133316549e58a82efb75d1a3d62, Hidden and older steps c22d07321a044ea2b9baea4da78e2f08, No runs
// fb2f01885d15493e84045e88166f3b5c, Loading 35c8753265f5483f98679d15bd1a9293, Could not load
// 793b96b2b86645a2ad690a457790bf53). Runs on a BoardClient. Mount it with key={workflowKey}.
//
// The selected entry and the version live in the address, which the route passes in.
import * as React from "react"
import { Link } from "@tanstack/react-router"
import { Button, Skeleton } from "@nava/ui"
import { ChevronRightIcon, CircleAlertIcon, EyeOffIcon, InfoIcon } from "lucide-react"
import { NavaProblem, type WorkflowBoard, type WorkflowBoardCard, type WorkflowRunCount } from "@nava/sdk"

import { useT, type Translate } from "~/i18n/i18n"
import { StatusPill, useShortTime } from "~/runs/parts"
import { NotFoundState } from "~/states/states"
import type { BoardClient } from "./board"

export interface BoardSelection {
  runs?: string | undefined
  version?: number | undefined
}

interface Props {
  client: BoardClient
  workflowKey: string
  selection: BoardSelection
  onSelect(next: BoardSelection): void
  /** A link into the builder, for a tenant admin on a wide screen. */
  builder: boolean
  /** A link to the ticket, for a reader who can open the workspace. */
  workspace: boolean
  /** Shown when the API refuses the board: the caller is no tenant admin or auditor. */
  denied?: React.ReactNode
}

const card = "rounded-xl border bg-card"
const link = "text-primary hover:underline"
const WORKFLOWS = "/admin/workflows"

const capped = (c: WorkflowRunCount) => c.not_all_counted || c.count === null
const none = (c: WorkflowRunCount | null) => c === null || (!capped(c) && c.count === 0)
const countText = (t: Translate, c: WorkflowRunCount) => (capped(c) ? t("admin.wf.failed.capped") : t("admin.wf.failed.count", { n: c.count! }))

interface Entry {
  id: string
  name: string
  count: WorkflowRunCount
  group: "failed" | "current" | "old"
  version?: number
}

function entries(t: Translate, board: WorkflowBoard): Entry[] {
  const step = (s: WorkflowBoard["steps"][number]): Entry => ({ id: s.id, name: s.label ?? s.key, count: s.runs, group: s.in_current_version ? "current" : "old", ...(s.in_current_version ? {} : { version: s.version }) })
  return [
    { id: "failed", name: t("admin.wf.board.failed"), count: board.failed, group: "failed" },
    ...board.steps.filter((s) => s.in_current_version).map(step),
    ...(board.hidden ? [{ id: "hidden", name: t("admin.wf.board.hidden"), count: board.hidden, group: "current" } satisfies Entry] : []),
    ...board.steps.filter((s) => !s.in_current_version).map(step),
  ]
}

const tabId = (id: string) => `board-tab-${id}`
const PANEL = "board-panel"

/** The entries as vertical tabs: arrows move, Enter selects (specs 6). */
function EntryList({ t, list, selected, onSelect }: { t: Translate; list: Entry[]; selected: string; onSelect(id: string): void }) {
  const tabs = React.useRef(new Map<string, HTMLButtonElement>())
  const [focused, setFocused] = React.useState<string | null>(null)
  const stop = focused !== null && list.some((e) => e.id === focused) ? focused : selected
  const move = (event: React.KeyboardEvent, from: number) => {
    const to = { ArrowDown: from + 1, ArrowUp: from - 1, Home: 0, End: list.length - 1 }[event.key]
    if (to === undefined) return
    event.preventDefault()
    tabs.current.get(list[(to + list.length) % list.length]!.id)?.focus()
  }
  const heading = (text: string) => (
    <div role="presentation" className="border-t px-5 pt-4 pb-1 text-xs font-medium text-muted-foreground">
      {text}
    </div>
  )
  return (
    <div role="tablist" aria-orientation="vertical" aria-label={t("admin.wf.board.list")} className={`${card} self-start overflow-hidden`} onBlur={(e) => !e.currentTarget.contains(e.relatedTarget) && setFocused(null)}>
      {list.map((entry, i) => {
        const chosen = entry.id === selected
        const failed = entry.group === "failed"
        const some = !none(entry.count)
        return (
          <React.Fragment key={entry.id}>
            {i === 1 ? heading(t("admin.wf.board.open")) : null}
            {entry.group === "old" && list[i - 1]?.group !== "old" ? heading(t("admin.wf.board.old")) : null}
            <button
              type="button"
              role="tab"
              id={tabId(entry.id)}
              aria-selected={chosen}
              aria-controls={PANEL}
              tabIndex={entry.id === stop ? 0 : -1}
              ref={(el) => void (el ? tabs.current.set(entry.id, el) : tabs.current.delete(entry.id))}
              onFocus={() => setFocused(entry.id)}
              onKeyDown={(e) => move(e, i)}
              onClick={() => onSelect(entry.id)}
              className={`flex min-h-14 w-full items-center gap-3 border-b px-5 py-3 text-left text-sm last:border-b-0 focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset ${chosen ? "bg-accent font-semibold text-accent-foreground" : "hover:bg-muted"} ${failed ? "font-semibold" : ""}`}
            >
              {failed ? <CircleAlertIcon aria-hidden="true" className={`size-5 shrink-0 ${some ? "text-nava-danger" : "text-muted-foreground"}`} /> : null}
              {entry.id === "hidden" ? <EyeOffIcon aria-hidden="true" className="size-5 shrink-0" /> : null}
              <span className="grid min-w-0 flex-1 [overflow-wrap:anywhere]">
                {entry.name}
                {entry.version === undefined ? null : <span className="text-xs font-normal text-muted-foreground">{t("admin.wf.board.version", { n: entry.version })}</span>}
              </span>
              <span className={`shrink-0 ${failed && some ? "text-nava-danger" : ""}`}>{countText(t, entry.count)}</span>
            </button>
          </React.Fragment>
        )
      })}
    </div>
  )
}

function Line({ t, run }: { t: Translate; run: WorkflowBoardCard }) {
  const { time } = useShortTime()
  if (run.state !== "failed") return <>{run.since ? t(`admin.wf.board.since.${run.state}`, { time: time(run.since) }) : t(`runs.state.${run.state}`)}</>
  const when = run.ended_at ? t("admin.wf.board.failedAt", { time: time(run.ended_at) }) : t("runs.state.failed")
  if (!run.failure) return <>{when}</>
  return <>{`${when} ${t(run.failure.exact ? "admin.wf.board.at" : "admin.wf.board.after", { step: run.failure.label ?? run.failure.step })}`}</>
}

function Card({ t, run, workspace }: { t: Translate; run: WorkflowBoardCard; workspace: boolean }) {
  const { number, title, entity, id } = run.record
  return (
    <li className="flex items-center justify-between gap-4 py-3">
      <div className="grid min-w-0 gap-1">
        <p className="flex flex-wrap items-center gap-x-3 gap-y-1 [overflow-wrap:anywhere]">
          {workspace ? (
            <Link to={`/workspace/tickets/${entity}/${id}` as never} className={`font-semibold ${link}`}>
              {number}
            </Link>
          ) : (
            <span className="font-semibold">{number}</span>
          )}
          {title === null ? null : <span className="font-medium">{title}</span>}
          {run.needs_attention ? <StatusPill state="needs_attention" text={t("runs.state.needs_attention")} /> : null}
        </p>
        <p className="text-sm text-muted-foreground">
          <Line t={t} run={run} />
        </p>
      </div>
      <Link to={`/admin/workflow-runs/${encodeURIComponent(run.id)}` as never} data-run={run.id} aria-label={t("admin.wf.board.viewRunOf", { number })} className={`inline-flex min-h-11 shrink-0 items-center text-sm font-medium ${link}`}>
        {t("admin.wf.board.viewRun")}
      </Link>
    </li>
  )
}

/** `focus` when this follows a Try again that failed too: the button that had the focus is a new one. */
function CouldNotLoad({ t, title, focus, onRetry }: { t: Translate; title: string; focus: boolean; onRetry(): void }) {
  const button = React.useRef<HTMLButtonElement>(null)
  React.useEffect(() => {
    if (focus) button.current?.focus()
  }, [focus])
  return (
    <div role="alert" className={`${card} grid justify-items-start gap-3 p-8`}>
      <h2 className="font-semibold">{title}</h2>
      <p className="text-sm text-muted-foreground">{t("admin.wf.board.error.text")}</p>
      <Button ref={button} className="h-11" onClick={onRetry}>
        {t("admin.wf.retry")}
      </Button>
    </div>
  )
}

function CardSkeletons() {
  return (
    <div className="grid divide-y">
      {[0, 1, 2, 3].map((i) => (
        <div key={i} className="grid gap-2 py-4">
          <Skeleton className="h-5 w-2/3 motion-reduce:animate-none" />
          <Skeleton className="h-4 w-1/3 motion-reduce:animate-none" />
        </div>
      ))}
    </div>
  )
}

/** The runs behind the selected entry. Mount it with a key of the entry and the version. */
function Runs({ t, client, workflowKey, entry, version, nothingOpen, workspace, retried }: { t: Translate; client: BoardClient; workflowKey: string; entry: Entry; version: number | undefined; nothingOpen: boolean; workspace: boolean; retried: React.RefObject<boolean> }) {
  const [items, setItems] = React.useState<WorkflowBoardCard[] | null>(null)
  const [next, setNext] = React.useState<string>()
  const [failed, setFailed] = React.useState(false)
  const [loading, setLoading] = React.useState(false)
  const left = React.useRef<AbortController>(null)
  const sending = React.useRef(false)
  const panel = React.useRef<HTMLDivElement>(null)
  const heading = React.useRef<HTMLHeadingElement>(null)
  /** The first run of the page Load more brought, "" when it brought none. */
  const [brought, setBrought] = React.useState<string | null>(null)
  React.useEffect(() => {
    if (brought === null) return
    const link = [...(panel.current?.querySelectorAll<HTMLElement>("a[data-run]") ?? [])].find((a) => a.dataset.run === brought)
    ;(link ?? heading.current)?.focus()
    setBrought(null)
  }, [brought])
  // After Try again, of the board or of these runs, the focus goes to the list's heading.
  React.useEffect(() => {
    if (!retried.current || !heading.current) return
    heading.current.focus()
    if (items !== null) retried.current = false
  })

  const read = React.useCallback(
    (cursor?: string) => {
      const { signal } = left.current!
      if (sending.current) return
      sending.current = true
      setLoading(true)
      setFailed(false)
      client.runs(workflowKey, entry.id, { version, cursor }, signal).then(
        (page) => {
          if (signal.aborted) return
          sending.current = false
          setLoading(false)
          setItems((had) => (cursor === undefined ? page.items : [...(had ?? []), ...page.items]))
          setNext(page.next_cursor)
          if (cursor !== undefined) setBrought(page.items[0]?.id ?? "")
        },
        () => {
          if (signal.aborted) return
          sending.current = false
          setLoading(false)
          setFailed(true)
        },
      )
    },
    [client, workflowKey, entry.id, version],
  )
  React.useEffect(() => {
    const open = (left.current = new AbortController())
    sending.current = false
    read()
    return () => open.abort()
  }, [read])

  if (failed && items === null) {
    return (
      <CouldNotLoad
        t={t}
        title={t("admin.wf.board.error.runs")}
        focus={retried.current}
        onRetry={() => {
          retried.current = true
          read()
        }}
      />
    )
  }

  const empty = items?.length === 0 && next === undefined
  const title = entry.id === "failed" ? (empty ? t("admin.wf.board.noFailed") : t("admin.wf.board.failedRuns")) : entry.name
  return (
    <div ref={panel} className={`${card} grid content-start gap-3 p-6`}>
      <h2 ref={heading} tabIndex={-1} className="text-lg font-semibold [overflow-wrap:anywhere]">
        {title}
      </h2>
      {entry.id === "hidden" && !empty ? <Info text={t("admin.wf.board.hiddenNote")} /> : null}
      {capped(entry.count) && items !== null && items.length > 0 ? (
        <Info text={[t(entry.id === "failed" ? "admin.wf.board.cappedFailed" : entry.id === "hidden" ? "admin.wf.board.cappedHidden" : "admin.wf.board.capped"), ...(next === undefined ? [] : [t("admin.wf.board.rest")])].join(" ")} />
      ) : null}
      {items === null ? (
        <div role="status" aria-label={t("admin.wf.board.loading")}>
          <CardSkeletons />
        </div>
      ) : empty ? (
        entry.id !== "failed" ? (
          <p className="text-sm text-muted-foreground">{t(entry.id === "hidden" ? "admin.wf.board.noRunsHidden" : "admin.wf.board.noRunsHere")}</p>
        ) : nothingOpen ? (
          <p className="text-sm text-muted-foreground">{t("admin.wf.board.nothingOpen")}</p>
        ) : null
      ) : (
        <>
          <p className="text-xs font-medium text-muted-foreground">{t("admin.wf.board.oldest")}</p>
          <ul className="divide-y border-t">
            {items.map((run) => (
              <Card key={run.id} t={t} run={run} workspace={workspace} />
            ))}
          </ul>
          {failed ? (
            <p role="alert" className="text-sm text-destructive">
              {t("admin.wf.board.moreFailed")}
            </p>
          ) : null}
          {/* Not `disabled` while it loads: that would drop the focus. */}
          {next === undefined ? null : (
            <Button variant="outline" className="h-11 aria-disabled:opacity-60" aria-disabled={loading} onClick={() => read(next)}>
              {t("admin.wf.board.more")}
            </Button>
          )}
        </>
      )}
    </div>
  )
}

function Info({ text }: { text: string }) {
  return (
    <p className="flex gap-3 rounded-lg bg-muted p-4 text-sm">
      <InfoIcon aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
      {text}
    </p>
  )
}

type View = WorkflowBoard | "notFound" | "forbidden" | "error"

export function BoardPage({ client, workflowKey, selection, onSelect, builder, workspace, denied }: Props) {
  const t = useT()
  const { zone } = useShortTime()
  const { version } = selection
  const [attempt, setAttempt] = React.useState(0)
  const [read, setRead] = React.useState<{ of: string; view: View } | null>(null)
  /** The last board read, for the heading and the version list while another version loads. */
  const [workflow, setWorkflow] = React.useState<WorkflowBoard["workflow"] | null>(null)
  const retried = React.useRef(false)
  const title = React.useRef<HTMLHeadingElement>(null)
  const of = `${version ?? "all"}:${attempt}`
  const view = read?.of === of ? read.view : "loading"

  React.useEffect(() => {
    const page = new AbortController()
    client.board(workflowKey, version, page.signal).then(
      (board) => {
        if (page.signal.aborted) return
        setWorkflow(board.workflow)
        setRead({ of, view: board })
      },
      (error: unknown) => {
        if (page.signal.aborted) return
        const status = error instanceof NavaProblem ? error.status : 0
        setRead({ of, view: status === 404 ? "notFound" : status === 403 ? "forbidden" : "error" })
      },
    )
    return () => page.abort()
  }, [client, workflowKey, version, of])

  // A version the workflow doesn't have answers like an unknown workflow: show all versions then.
  const badVersion = view === "notFound" && version !== undefined
  React.useEffect(() => {
    if (badVersion) onSelect({ runs: selection.runs })
  }, [badVersion, onSelect, selection.runs])

  // Another list is another choice: a Try again that failed before it no longer moves the focus.
  const choose = (next: BoardSelection) => {
    retried.current = false
    onSelect(next)
  }

  if (view === "forbidden") return <>{denied}</>
  if (view === "notFound" && !badVersion) return <NotFoundState home={{ to: WORKFLOWS as never, label: t("admin.wf.board.back") }} />

  const board = typeof view === "string" ? null : view
  const name = workflow ? (workflow.name ?? workflowKey) : workflowKey
  const list = board ? entries(t, board) : []
  const selected = list.find((e) => e.id === selection.runs) ?? list[0]
  const nothingOpen = board !== null && board.steps.every((s) => none(s.runs)) && none(board.hidden)
  const crumb = "inline-flex min-h-11 items-center hover:underline"

  return (
    <div className="mx-auto grid w-full max-w-5xl content-start gap-4 p-4 md:p-8">
      <nav aria-label={t("runs.page.breadcrumb")} className="text-sm text-muted-foreground">
        <ol className="flex flex-wrap items-center gap-2">
          <li>
            <Link to={WORKFLOWS as never} className={crumb}>
              {t("runs.page.workflows")}
            </Link>
          </li>
          <li className="flex items-center gap-2">
            <ChevronRightIcon aria-hidden="true" className="size-4" />
            {builder ? (
              <Link to={`${WORKFLOWS}/${encodeURIComponent(workflowKey)}` as never} className={crumb}>
                {name}
              </Link>
            ) : (
              <span>{name}</span>
            )}
          </li>
          <li className="flex items-center gap-2">
            <ChevronRightIcon aria-hidden="true" className="size-4" />
            <span aria-current="page" className="font-medium text-foreground">
              {t("admin.wf.board.crumb")}
            </span>
          </li>
        </ol>
      </nav>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="grid gap-1">
          <h1 ref={title} tabIndex={-1} className="text-2xl font-semibold [overflow-wrap:anywhere]">
            {name}
          </h1>
          <p className="text-sm text-muted-foreground">{t("admin.wf.board.intro")}</p>
          {view === "error" ? null : <p className="text-xs text-muted-foreground">{t("admin.wf.board.counted", { zone })}</p>}
        </div>
        {workflow && view !== "error" ? (
          <label className="flex items-center gap-3 text-sm font-medium text-muted-foreground">
            {t("admin.wf.board.versionLabel")}
            <select
              className="h-11 min-w-40 rounded-md border border-input bg-background px-3 text-sm text-foreground"
              value={version ?? ""}
              onChange={(e) => choose({ runs: selection.runs, ...(e.target.value ? { version: Number(e.target.value) } : {}) })}
            >
              <option value="">{t("admin.wf.board.allVersions")}</option>
              {Array.from({ length: workflow.current_version }, (_, i) => workflow.current_version - i).map((n) => (
                <option key={n} value={n}>
                  {t("admin.wf.board.version", { n })}
                </option>
              ))}
            </select>
          </label>
        ) : null}
      </div>
      {view === "error" ? (
        <CouldNotLoad
          t={t}
          title={t("admin.wf.board.error.title")}
          focus={retried.current}
          onRetry={() => {
            retried.current = true
            // The heading holds the focus until the run list is there.
            title.current?.focus()
            setAttempt((n) => n + 1)
          }}
        />
      ) : !board || !selected ? (
        <div role="status" aria-label={t("admin.wf.board.loading")} className="grid gap-6 md:grid-cols-[minmax(0,20rem)_minmax(0,1fr)]">
          <div className={`${card} grid self-start divide-y`}>
            {[0, 1, 2, 3, 4].map((i) => (
              <div key={i} className="flex justify-between gap-4 p-5">
                <Skeleton className="h-5 w-2/3 motion-reduce:animate-none" />
                <Skeleton className="h-5 w-8 motion-reduce:animate-none" />
              </div>
            ))}
          </div>
          <div className={`${card} p-6`}>
            <CardSkeletons />
          </div>
        </div>
      ) : (
        <div className="grid gap-6 md:grid-cols-[minmax(0,20rem)_minmax(0,1fr)]">
          <EntryList t={t} list={list} selected={selected.id} onSelect={(runs) => choose({ runs, ...(version === undefined ? {} : { version }) })} />
          <div role="tabpanel" id={PANEL} aria-labelledby={tabId(selected.id)} className="grid content-start">
            <Runs key={`${of}:${selected.id}`} t={t} client={client} workflowKey={workflowKey} entry={selected} version={version} nothingOpen={nothingOpen} workspace={workspace} retried={retried} />
          </div>
        </div>
      )}
    </div>
  )
}
