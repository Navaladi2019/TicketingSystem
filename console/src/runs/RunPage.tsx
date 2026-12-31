// Admin / Workflow run (Stitch: Waiting 888402ef810c47049d6153464bb4e08f, Stop dialog, Stopping
// b44cfbffcc7f44fc996563cda93cd29b, Stop not confirmed, Stopped,
// Failed, Failed (mobile), Failed at a hidden step, Further steps hidden, Earlier steps not recorded, Finished with
// result, Needs attention, Auditor, Loading, Not found, Could not load). Retry: Retry refused 6d8e96428fe2405abeff8a51a2f51a8f, Retry
// starting 1628d0dd72cb4732a2a3fb66c467f0f0, Retry started 2c80a77d46de41dfaa240b1b96927e3b, Retried run, steps hidden
// a663c5ca965745b2a0883cbcc3e1c083, Notices and step rows 671225d4bf80434ea3f8db0740e2f160.
// Runs on a RunClient; never imports the mock. Mount it with key={runId}.
import * as React from "react"
import { Link, useNavigate, useSearch } from "@tanstack/react-router"
import { Button, Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, Skeleton } from "@nava/ui"
import { CheckIcon, ChevronLeftIcon, ChevronRightIcon, CircleAlertIcon, CirclePauseIcon, ClockIcon, HistoryIcon, InfoIcon, Loader2Icon, TriangleAlertIcon } from "lucide-react"

import { useNarrow } from "~/admin/workflows/parts"
import { areasFor, isAuditor, useAreas, useCapabilities, useMe } from "~/hooks/useMe"
import { useT, type MessageId, type Translate } from "~/i18n/i18n"
import { ForbiddenState } from "~/states/states"

import { answered, refusal } from "./answered"
import { RunError, type RunClient, type RunDetail } from "./client"
import { RetryDialog, type RetryRefusal } from "./RetryDialog"
import { RunDiagram } from "./RunDiagram"
import { failureText, resultName, stateName, StatusPill, useShortTime } from "./parts"
import { Steps } from "./Steps"

type View = RunDetail | "loading" | "notFound" | "forbidden" | "error"

/** The run a Retry on this page just started, so that its page says "Starting". Held in memory only: a reload or a
 * link never says it. */
let justRetried: string | null = null
/** A new run has no step for a few seconds: how often it is read again, and for how long at most (specs 4). */
const POLL_MS = 2_000
/** How long one of those reads may take. A hung one must not use up the time for the others. */
const READ_MS = 5_000
const STARTING_MS = 20_000
const runPage = (id: string) => `/admin/workflow-runs/${encodeURIComponent(id)}`

const WORKFLOWS = "/admin/workflows"
const link = "text-primary hover:underline"
const card = "rounded-xl border bg-card"

function Breadcrumb({ t, run, admin }: { t: Translate; run?: RunDetail; admin: boolean }) {
  const item = "inline-flex min-h-11 items-center hover:underline"
  return (
    <nav aria-label={t("runs.page.breadcrumb")} className="text-sm text-muted-foreground">
      <ol className="flex flex-wrap items-center gap-2">
        <li>
          <Link to={WORKFLOWS as never} className={item}>
            {run ? <ChevronLeftIcon aria-hidden="true" className="size-4 md:hidden" /> : null}
            {t("runs.page.workflows")}
          </Link>
        </li>
        {run ? (
          <>
            <li className="hidden items-center gap-2 md:flex">
              <ChevronRightIcon aria-hidden="true" className="size-4" />
              {admin ? (
                <Link to={`${WORKFLOWS}/${encodeURIComponent(run.workflow.key)}` as never} className={item}>
                  {run.workflow.name ?? run.workflow.key}
                </Link>
              ) : (
                <span>{run.workflow.name ?? run.workflow.key}</span>
              )}
            </li>
            <li className="hidden items-center gap-2 md:flex">
              <ChevronRightIcon aria-hidden="true" className="size-4" />
              <span aria-current="page" className="font-medium text-foreground">
                {t("runs.page.run")}
              </span>
            </li>
          </>
        ) : null}
      </ol>
    </nav>
  )
}

const NOTICE = {
  danger: { box: "border-nava-danger/40 bg-nava-danger-subtle", icon: CircleAlertIcon, mark: "text-nava-danger" },
  warning: { box: "border-nava-warning-border bg-nava-warning-subtle", icon: TriangleAlertIcon, mark: "text-nava-warning" },
  hold: { box: "border-nava-warning-border bg-nava-warning-subtle", icon: CirclePauseIcon, mark: "text-nava-warning" },
  info: { box: "bg-muted", icon: InfoIcon, mark: "text-muted-foreground" },
}

function Notice({ tone, title, text }: { tone: keyof typeof NOTICE; title?: string; text: React.ReactNode }) {
  const { box, icon: Icon, mark } = NOTICE[tone]
  return (
    <div className={`flex gap-3 rounded-xl border p-4 ${box}`}>
      <Icon aria-hidden="true" className={`mt-0.5 size-5 shrink-0 ${mark}`} />
      <div className="grid gap-0.5 text-sm">
        {title ? <p className="font-semibold break-words">{title}</p> : null}
        <p>{text}</p>
      </div>
    </div>
  )
}

const CANNOT = ["workflow_off", "loop_limit", "ai_step", "applied_unknown", "other"]

/** The last part of the failure notice, from `retry` (specs 1). Nothing at all when no reason is given. */
function retryNote(t: Translate, run: RunDetail, time: (iso: string) => string, runPath: (id: string) => string): React.ReactNode {
  const { retry, retried_by: by } = run
  if (!retry) return null
  if (retry.allowed) return run.failure?.code === "validation" ? t("runs.retry.correct") : null
  if (retry.reason === null) return null
  if (retry.reason !== "already_retried") return t(`runs.retry.cannot.${CANNOT.includes(retry.reason) ? retry.reason : "other"}` as MessageId)
  if (!by?.started_at) return t("runs.retry.was")
  return (
    <>
      {t("runs.retry.wasOn", { time: time(by.started_at) })}{" "}
      <Link to={runPath(by.id) as never} className="text-primary underline underline-offset-4">
        {t("runs.retry.view")}
      </Link>
    </>
  )
}

function Failure({ t, run, runPath }: { t: Translate; run: RunDetail; runPath(id: string): string }) {
  const { time } = useShortTime()
  const { failure } = run
  const step = failure ? (run.steps.find((s) => s.key === failure.step)?.label ?? failure.step) : ""
  const title = failure ? t(failure.exact ? "runs.failed.at" : "runs.failed.after", { step }) : t("runs.failed.title")
  const note = retryNote(t, run, time, runPath)
  return (
    <div data-failure="">
      <Notice
        tone="danger"
        title={title}
        text={
          <>
            {failure ? failureText(t, "why", failure.code) : t("runs.failed.hidden")}
            {note === null ? null : <> {note}</>}
          </>
        }
      />
    </div>
  )
}

/** A link to the ticket only for a reader who can open it: the ticket page is in the workspace. */
function RecordNumber({ run, linked, className }: { run: RunDetail; linked: boolean; className: string }) {
  if (!linked) return <span>{run.record.number}</span>
  return (
    <Link to={`/workspace/tickets/${run.record.entity}/${run.record.id}` as never} className={className}>
      {run.record.number}
    </Link>
  )
}

function Details({ t, run, type, readsAudit, workspace, starting, runPath }: { t: Translate; run: RunDetail; type: string; readsAudit: boolean; workspace: boolean; starting: boolean; runPath(id: string): string }) {
  const { time } = useShortTime()
  const { version, current_version } = run.workflow
  const result = resultName(run.result)
  const tone = run.state === "failed" ? "text-nava-danger" : run.state === "needs_attention" ? "text-nava-warning" : ""
  const rows: Array<[string, React.ReactNode]> = [
    [t("runs.details.state"), <span className={tone}>{starting ? t("runs.retry.starting") : t(`runs.state.${run.state}`)}</span>],
    ...(run.state === "finished" && result !== null ? [[t("runs.details.result"), result] as [string, React.ReactNode]] : []),
    [
      t("runs.details.record"),
      <RecordNumber run={run} linked={workspace} className={link} />,
    ],
    [t("runs.details.started"), time(run.started_at)],
    ...(run.ended_at ? [[t("runs.details.ended"), time(run.ended_at)] as [string, React.ReactNode]] : []),
    // A retried run has no text for this yet: TICK-1970 adds it with the Retry screens.
    ...(run.started_by === "retry" ? [] : [[t("runs.details.startedBy"), t(`runs.by.${run.started_by}`, { type })] as [string, React.ReactNode]]),
    [t("runs.details.version"), version === current_version ? t("runs.details.current", { n: version }) : String(version)],
    ...(run.retry_of
      ? [
          [
            t("runs.details.retryOf"),
            run.retry_of.started_at ? (
              <Link to={runPath(run.retry_of.id) as never} className={link}>
                {t("runs.details.runOf", { time: time(run.retry_of.started_at) })}
              </Link>
            ) : (
              t("runs.details.deletedRun")
            ),
          ] as [string, React.ReactNode],
        ]
      : []),
  ]
  return (
    <section aria-label={t("runs.page.details")} className={`${card} grid gap-4 p-5`}>
      <h2 className="text-base font-semibold">{t("runs.page.details")}</h2>
      <dl className="grid gap-3 text-sm">
        {rows.map(([name, value]) => (
          <div key={name} className="flex justify-between gap-4">
            <dt className="shrink-0 text-muted-foreground">{name}</dt>
            <dd className="min-w-0 text-right font-medium [overflow-wrap:anywhere]">{value}</dd>
          </div>
        ))}
      </dl>
      {readsAudit ? (
        <div className="border-t pt-2">
          {/* The audit page has no filter by run in its address, so this opens the log itself. */}
          <Link to={"/admin/audit" as never} className={`inline-flex min-h-11 items-center gap-2 text-sm ${link}`}>
            <HistoryIcon aria-hidden="true" className="size-4" />
            {t("runs.page.audit")}
          </Link>
        </div>
      ) : null}
    </section>
  )
}

const tab = "flex min-h-11 items-center rounded-md px-4 text-sm has-checked:bg-background has-checked:font-semibold has-checked:shadow-sm has-focus-visible:ring-2 has-focus-visible:ring-ring"

/** The steps as a list or as a diagram. The choice is in the address, so a link opens the same view (specs 2a). */
function StepsCard({ t, client, run, type, starting }: { t: Translate; client: RunClient; run: RunDetail; type: string; starting: boolean }) {
  const narrow = useNarrow()
  const search = useSearch({ strict: false }) as { view?: unknown }
  const navigate = useNavigate()
  const diagram = !narrow && search.view === "diagram"
  const choices = { list: React.useRef<HTMLInputElement>(null), diagram: React.useRef<HTMLInputElement>(null) }
  const show = (view: "list" | "diagram") => void navigate({ to: ".", search: (view === "diagram" ? { view } : {}) as never, replace: true })
  return (
    <section aria-label={t("runs.page.steps")} className={`${card} overflow-hidden`}>
      <div className="flex flex-wrap items-center justify-between gap-3 border-b p-5">
        <h2 className="text-base font-semibold">{t("runs.page.steps")}</h2>
        {narrow ? null : (
          <fieldset className="-my-2 flex gap-1 rounded-lg bg-muted p-1">
            <legend className="sr-only">{t("admin.wf.builder.view")}</legend>
            {(["list", "diagram"] as const).map((v) => (
              <label key={v} className={tab}>
                <input ref={choices[v]} type="radio" name="run-view" className="sr-only" checked={diagram === (v === "diagram")} onChange={() => show(v)} />
                {t(`runs.view.${v}`)}
              </label>
            ))}
          </fieldset>
        )}
      </div>
      {diagram ? (
        <RunDiagram t={t} client={client} run={run} type={type} onShowList={() => (choices.list.current?.focus(), show("list"))} onTryAgain={() => choices.diagram.current?.focus()} />
      ) : run.state === "unknown" && run.steps.length === 0 && !run.further_steps_hidden && !run.earlier_steps_missing ? (
        <p className="flex items-center gap-4 px-5 py-4 text-sm text-muted-foreground">
          {starting ? <Loader2Icon aria-hidden="true" className="size-5 shrink-0 text-primary motion-safe:animate-spin" /> : <ClockIcon aria-hidden="true" className="size-5 shrink-0" />}
          {t(starting ? "runs.retry.stepsSoon" : "runs.retry.noSteps")}
        </p>
      ) : (
        <Steps t={t} run={run} />
      )}
    </section>
  )
}

function Loading({ t }: { t: Translate }) {
  return (
    <div role="status" aria-label={t("runs.page.loading")} className="grid gap-4">
      <Skeleton className="motion-reduce:animate-none h-10 w-full max-w-md" />
      <Skeleton className="motion-reduce:animate-none h-6 w-full max-w-lg" />
      <div className="grid gap-4 lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
        <div className={`${card} grid gap-5 p-5`}>
          <h2 className="text-base font-semibold">{t("runs.page.steps")}</h2>
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} className="motion-reduce:animate-none h-10 w-2/3" />
          ))}
        </div>
        <div className={`${card} grid content-start gap-3 p-5`}>
          <h2 className="text-base font-semibold">{t("runs.page.details")}</h2>
          {[0, 1, 2, 3, 4].map((i) => (
            <Skeleton key={i} className="motion-reduce:animate-none h-5" />
          ))}
        </div>
      </div>
    </div>
  )
}

export function RunPage({ client, runId, runPath = runPage }: { client: RunClient; runId: string; runPath?(id: string): string }) {
  const t = useT()
  const { zone } = useShortTime()
  const me = useMe()
  const { types } = useCapabilities(me.data?.tenant_id)
  // An auditor opens this page and the audit log, but not the builder. Display only: the server decides.
  const admin = me.data ? areasFor(me.data, false).includes("admin") : false
  const readsAudit = admin || (me.data ? isAuditor(me.data) : false)
  const areas = useAreas(me.data)
  // Not knowing the areas yet, or at all, is no link.
  const workspace = !areas.isPending && !areas.error && areas.areas.includes("workspace")
  const [view, setView] = React.useState<View>("loading")
  const [asking, setAsking] = React.useState(false)
  const [busy, setBusy] = React.useState(false)
  const [unconfirmed, setUnconfirmed] = React.useState(false)
  const [ended, setEnded] = React.useState(false)
  const [fromRetry] = React.useState(() => justRetried === runId)
  const [toast, setToast] = React.useState<"runs.stop.done" | "runs.retry.done" | null>(fromRetry ? "runs.retry.done" : null)
  const [retrying, setRetrying] = React.useState(false)
  const [refused, setRefused] = React.useState<RetryRefusal | null>(null)
  const [expired, setExpired] = React.useState(false)
  const navigate = useNavigate()
  const retryButton = React.useRef<HTMLButtonElement>(null)
  const cancel = React.useRef<HTMLButtonElement>(null)
  const retrySending = React.useRef(false)
  const unconfirmedRetry = React.useRef(false)
  const keep = React.useRef<HTMLButtonElement>(null)
  const stopButton = React.useRef<HTMLButtonElement>(null)
  const heading = React.useRef<HTMLHeadingElement>(null)
  const page = React.useRef<HTMLDivElement>(null)
  const sending = React.useRef(false)
  /** One key until the server gives a clear answer, so trying again can't stop twice (AC 8). */
  const key = React.useRef<string | null>(null)

  const read = React.useCallback(() => client.getRun(runId).then((run): View => run, (error): View => refusal(error) ?? "error"), [client, runId])
  React.useEffect(() => {
    let current = true
    void read().then((next) => current && setView(next))
    return () => void (current = false)
  }, [read])
  React.useEffect(() => {
    if (!toast) return
    const timer = setTimeout(() => setToast(null), 8000)
    return () => clearTimeout(timer)
  }, [toast])

  const close = () => {
    setAsking(false)
    setUnconfirmed(false)
  }
  const stop = async () => {
    if (sending.current) return
    sending.current = true
    setBusy(true)
    setUnconfirmed(false)
    key.current ??= globalThis.crypto.randomUUID()
    try {
      const run = await answered(client.stopRun(runId, key.current))
      key.current = null
      setView(run)
      setToast("runs.stop.done")
      close()
    } catch (error) {
      const refused = refusal(error)
      if (refused) {
        setView(refused)
        close()
      } else if (error instanceof RunError && error.status === 409 && error.code === "run_closed") {
        key.current = null
        // Read it again before the dialog closes, so focus is not returned to a button that is about to go.
        const next = await answered(read()).catch((): View => "error")
        setView(next)
        setEnded(true)
        close()
      } else setUnconfirmed(true)
    } finally {
      sending.current = false
      setBusy(false)
    }
  }
  /** After a 403 or 404 the button and the run's heading are gone: focus goes to the heading that replaced them. */
  const newHeading = () => {
    const found = page.current?.querySelector<HTMLElement>("h1, h2")
    if (found) found.tabIndex = -1
    return found ?? null
  }

  const run = typeof view === "string" ? null : view
  const starting = fromRetry && !expired && run?.state === "unknown"
  const loaded = run !== null

  React.useEffect(() => {
    if (!fromRetry) return
    justRetried = null
    const timer = setTimeout(() => setExpired(true), STARTING_MS)
    return () => clearTimeout(timer)
  }, [fromRetry])
  React.useEffect(() => {
    if (fromRetry && loaded) heading.current?.focus()
  }, [fromRetry, loaded])
  React.useEffect(() => {
    if (!starting) return
    let current = true
    let timer: ReturnType<typeof setTimeout>
    const again = () => {
      timer = setTimeout(() => {
        void answered(read(), READ_MS).catch((): View => "error").then((next) => {
          if (!current) return
          // A read that got no answer changes nothing; the next one may.
          if (next !== "error") setView(next)
          again()
        })
      }, POLL_MS)
    }
    again()
    return () => {
      current = false
      clearTimeout(timer)
    }
  }, [starting, read])

  const closeRetry = () => {
    setRetrying(false)
    // The retry may have started: read the run again to say so.
    if (unconfirmedRetry.current) void read().then((next) => next !== "error" && setView(next))
    unconfirmedRetry.current = false
  }
  const started = (next: RunDetail) => {
    justRetried = next.id
    setRetrying(false)
    void navigate({ to: runPath(next.id) as never })
  }
  const retryRefused = async (code: RetryRefusal) => {
    // Read it again before the dialog closes, so focus is not returned to a button that is about to go.
    const next = await answered(read()).catch((): View => "error")
    unconfirmedRetry.current = false
    setView(next)
    setRefused(code)
    setRetrying(false)
  }
  const name = run ? (run.workflow.name ?? run.workflow.key) : ""
  const open = run !== null && ["running", "waiting", "needs_attention", "unknown"].includes(run.state)
  const type = run ? (types.find((x) => x.key === run.record.entity)?.name ?? (run.record.entity.charAt(0).toUpperCase() + run.record.entity.slice(1)).replaceAll("_", " ")) : ""

  return (
    <div ref={page} className="mx-auto grid w-full max-w-5xl content-start gap-4 p-4 md:p-8">
      <Breadcrumb t={t} admin={admin} {...(run ? { run } : {})} />
      {view === "loading" ? <Loading t={t} /> : null}
      {view === "forbidden" ? <ForbiddenState admin /> : null}
      {view === "notFound" ? (
        <div className={`${card} grid max-w-2xl justify-items-start gap-3 p-8`}>
          <h1 className="text-xl font-semibold">{t("runs.notFound.title")}</h1>
          <p className="text-sm text-muted-foreground">{t("runs.notFound.text")}</p>
          <Button variant="outline" className="h-11" render={<Link to={WORKFLOWS as never} />}>
            {t("runs.notFound.back")}
          </Button>
        </div>
      ) : null}
      {view === "error" ? (
        <div role="alert" className={`${card} grid max-w-2xl justify-items-start gap-3 p-8`}>
          <h1 className="text-xl font-semibold">{t("runs.error.title")}</h1>
          <p className="text-sm text-muted-foreground">{t("runs.error.text")}</p>
          <Button
            className="h-11"
            onClick={() => {
              setView("loading")
              void read().then(setView)
            }}
          >
            {t("runs.tryAgain")}
          </Button>
        </div>
      ) : null}
      {/* Always there, so what is put in it is announced. */}
      <div role="status">
        {ended ? <Notice tone="info" text={t("runs.stop.ended")} /> : null}
        {refused ? <Notice tone="info" text={t(`runs.retry.refused.${refused}`)} /> : null}
      </div>
      {/* The end of "Starting", announced once. */}
      <p role="status" className="sr-only">{fromRetry && run && !starting ? stateName(t, run.state, run.result) : ""}</p>
      {run ? (
        // In reading and tab order: heading, record link, notices, the main button, steps, details.
        <div className="grid gap-4 md:grid-cols-[minmax(0,1fr)_auto] md:items-start">
          <div className="grid gap-2 md:col-start-1 md:row-start-1">
            <div className="flex flex-wrap items-center gap-3">
              <h1 ref={heading} tabIndex={-1} className="min-w-0 text-2xl font-semibold break-words">
                {name}
              </h1>
              <StatusPill state={run.state} text={starting ? t("runs.retry.starting") : stateName(t, run.state, run.result)} icon busy={starting} />
            </div>
            <p className="text-sm">
              <span className="me-1">{t(open ? "runs.page.runningOn" : "runs.page.ranOn")}</span>
              <RecordNumber run={run} linked={workspace} className="text-primary underline underline-offset-4" />
              {run.record.title === null ? null : t("runs.page.title", { title: run.record.title })}
            </p>
            <p className="text-xs text-muted-foreground">{t("time.zoneCaption", { zone })}</p>
          </div>
          <div className="grid gap-3 empty:hidden md:col-span-2 md:row-start-2">
            {run.state === "failed" ? <Failure t={t} run={run} runPath={runPath} /> : null}
            {run.state === "needs_attention" ? (
              <Notice tone="warning" title={t("runs.attention.title")} text={run.can_stop ? `${t("runs.attention.text")} ${t("runs.attention.stop")}` : t("runs.attention.text")} />
            ) : null}
            {run.on_hold ? <Notice tone="hold" title={t("runs.hold.title")} text={t("runs.hold.text")} /> : null}
          </div>
          {run.can_stop ? (
            <Button ref={stopButton} variant="outline" className="h-11 text-nava-danger md:col-start-2 md:row-start-1" onClick={() => setAsking(true)}>
              {t("runs.stop.button")}
            </Button>
          ) : null}
          {run.retry?.allowed ? (
            <Button ref={retryButton} className="h-11 md:col-start-2 md:row-start-1" onClick={() => setRetrying(true)}>
              {t("runs.retry.button")}
            </Button>
          ) : null}
          <div className="grid items-start gap-4 md:col-span-2 lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
            <StepsCard t={t} client={client} run={run} type={type} starting={starting} />
            <Details t={t} run={run} type={type} readsAudit={readsAudit} workspace={workspace} starting={starting} runPath={runPath} />
          </div>
        </div>
      ) : null}
      <div role="status">
        {toast ? (
          <p className="fixed bottom-4 left-1/2 flex -translate-x-1/2 items-center gap-2 rounded-lg bg-foreground px-4 py-3 text-sm whitespace-nowrap text-background">
            <CheckIcon aria-hidden="true" className="size-4" />
            {t(toast)}
          </p>
        ) : null}
      </div>
      <Dialog open={retrying} onOpenChange={(next) => !next && !retrySending.current && closeRetry()}>
        {retrying && run ? (
          <DialogContent showCloseButton={false} className="sm:max-w-md" initialFocus={() => cancel.current} finalFocus={() => retryButton.current ?? heading.current ?? newHeading()}>
            <RetryDialog
              t={t}
              client={client}
              run={run}
              cancel={cancel}
              sending={retrySending}
              onStarted={started}
              onRefused={retryRefused}
              onGone={(why) => {
                setView(why)
                setRetrying(false)
              }}
              onUnconfirmed={() => void (unconfirmedRetry.current = true)}
            />
          </DialogContent>
        ) : null}
      </Dialog>
      <Dialog open={asking} onOpenChange={(next) => !next && !sending.current && close()}>
        {asking && run ? (
          <DialogContent showCloseButton={false} className="sm:max-w-md" initialFocus={() => keep.current} finalFocus={() => stopButton.current ?? heading.current ?? newHeading()}>
            <DialogHeader>
              <DialogTitle>{t("runs.stop.title")}</DialogTitle>
              <DialogDescription>{t("runs.stop.text", { workflow: name, number: run.record.number })}</DialogDescription>
            </DialogHeader>
            {unconfirmed ? (
              <div role="alert">
                <Notice tone="danger" text={t("runs.stop.unconfirmed")} />
              </div>
            ) : null}
            <DialogFooter>
              <DialogClose disabled={busy} render={<Button ref={keep} variant="outline" className="h-11" />}>{t("runs.stop.keep")}</DialogClose>
              {/* aria-disabled, not disabled: keyboard focus stays on the button while it sends. */}
              <Button
                variant="destructive-solid"
                className="h-11 aria-disabled:cursor-not-allowed"
                aria-disabled={busy}
                aria-busy={busy}
                onClick={(event) => {
                  event.currentTarget.focus() // WebKit does not focus a button on click.
                  void stop()
                }}
              >
                {busy ? (
                  <>
                    <Loader2Icon aria-hidden="true" className="size-4 motion-safe:animate-spin" />
                    {t("runs.stop.sending")}
                  </>
                ) : (
                  t("runs.stop.button")
                )}
              </Button>
            </DialogFooter>
          </DialogContent>
        ) : null}
      </Dialog>
    </div>
  )
}
