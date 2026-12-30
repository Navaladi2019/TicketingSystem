// Admin / Workflow run (Stitch: Waiting 888402ef810c47049d6153464bb4e08f, Stop dialog, Stopping
// b44cfbffcc7f44fc996563cda93cd29b, Stop not confirmed, Stopped,
// Failed, Failed (mobile), Failed at a hidden step, Further steps hidden, Earlier steps not recorded, Finished with
// result, Needs attention, Auditor, Loading, Not found, Could not load). Retry and List / Diagram come with S88.
// Runs on a RunClient; never imports the mock. Mount it with key={runId}.
import * as React from "react"
import { Link } from "@tanstack/react-router"
import { Button, Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, Skeleton } from "@nava/ui"
import { CheckIcon, ChevronLeftIcon, ChevronRightIcon, CircleAlertIcon, CirclePauseIcon, HistoryIcon, InfoIcon, Loader2Icon, TriangleAlertIcon } from "lucide-react"

import { useCapabilities, useMe } from "~/hooks/useMe"
import { useT } from "~/i18n/i18n"
import { ForbiddenState } from "~/states/states"
import { DraftTag } from "../DraftTag"
import { useDraftT, type DraftTranslate } from "../i18n"
import { RunError, type RunClient, type RunDetail } from "~/runs/client"
import { resultName, stateName, StatusPill } from "~/runs/parts"
import { failureText, useShortTime } from "./parts"
import { Steps } from "./Steps"

type View = RunDetail | "loading" | "notFound" | "forbidden" | "error"

const refusal = (error: unknown): "notFound" | "forbidden" | null =>
  error instanceof RunError && error.status === 404 ? "notFound" : error instanceof RunError && error.status === 403 ? "forbidden" : null

/** How long the dialog waits for an answer. After that the stop is not confirmed, and a later answer is ignored. */
const ANSWER_MS = 15_000
function answered<T>(call: Promise<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error("no answer")), ANSWER_MS)
    call.then(resolve, reject).finally(() => clearTimeout(timer))
  })
}

const WORKFLOWS = "/drafts/workflows"
const link = "text-primary hover:underline"
const card = "rounded-xl border bg-card"

function Breadcrumb({ t, run }: { t: DraftTranslate; run?: RunDetail }) {
  const item = "inline-flex min-h-11 items-center hover:underline"
  return (
    <nav aria-label={t("drafts.runs.page.breadcrumb")} className="text-sm text-muted-foreground">
      <ol className="flex flex-wrap items-center gap-2">
        <li>
          <Link to={WORKFLOWS as never} className={item}>
            {run ? <ChevronLeftIcon aria-hidden="true" className="size-4 md:hidden" /> : null}
            {t("drafts.runs.page.workflows")}
          </Link>
        </li>
        {run ? (
          <>
            <li className="hidden items-center gap-2 md:flex">
              <ChevronRightIcon aria-hidden="true" className="size-4" />
              <Link to={`${WORKFLOWS}/${encodeURIComponent(run.workflow.key)}` as never} className={item}>
                {run.workflow.name ?? run.workflow.key}
              </Link>
            </li>
            <li className="hidden items-center gap-2 md:flex">
              <ChevronRightIcon aria-hidden="true" className="size-4" />
              <span aria-current="page" className="font-medium text-foreground">
                {t("drafts.runs.page.run")}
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

function Notice({ tone, title, text }: { tone: keyof typeof NOTICE; title?: string; text: string }) {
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

function Failure({ t, run }: { t: DraftTranslate; run: RunDetail }) {
  const { failure } = run
  if (!failure) return <Notice tone="danger" title={t("drafts.runs.failed.title")} text={t("drafts.runs.failed.hidden")} />
  const step = run.steps.find((s) => s.key === failure.step)?.label ?? failure.step
  return <Notice tone="danger" title={t(failure.exact ? "drafts.runs.failed.at" : "drafts.runs.failed.after", { step })} text={failureText(t, "why", failure.code)} />
}

function Details({ t, run, type }: { t: DraftTranslate; run: RunDetail; type: string }) {
  const tc = useT()
  const { time } = useShortTime()
  const { version, current_version } = run.workflow
  const result = resultName(run.result)
  const tone = run.state === "failed" ? "text-nava-danger" : run.state === "needs_attention" ? "text-nava-warning" : ""
  const rows: Array<[string, React.ReactNode]> = [
    [t("drafts.runs.details.state"), <span className={tone}>{tc(`runs.state.${run.state}`)}</span>],
    ...(run.state === "finished" && result !== null ? [[t("drafts.runs.details.result"), result] as [string, React.ReactNode]] : []),
    [
      t("drafts.runs.details.record"),
      <Link to={`/workspace/tickets/${run.record.entity}/${run.record.id}` as never} className={link}>
        {run.record.number}
      </Link>,
    ],
    [t("drafts.runs.details.started"), time(run.started_at)],
    ...(run.ended_at ? [[t("drafts.runs.details.ended"), time(run.ended_at)] as [string, React.ReactNode]] : []),
    [t("drafts.runs.details.startedBy"), t(`drafts.runs.by.${run.started_by}`, { type })],
    [t("drafts.runs.details.version"), version === current_version ? t("drafts.runs.details.current", { n: version }) : String(version)],
  ]
  return (
    <section aria-label={t("drafts.runs.page.details")} className={`${card} grid gap-4 p-5`}>
      <h2 className="text-base font-semibold">{t("drafts.runs.page.details")}</h2>
      <dl className="grid gap-3 text-sm">
        {rows.map(([name, value]) => (
          <div key={name} className="flex justify-between gap-4">
            <dt className="shrink-0 text-muted-foreground">{name}</dt>
            <dd className="min-w-0 text-right font-medium [overflow-wrap:anywhere]">{value}</dd>
          </div>
        ))}
      </dl>
      <div className="border-t pt-2">
        {/* The audit page has no filter by run in its address, so this opens the log itself. */}
        <Link to={"/admin/audit" as never} className={`inline-flex min-h-11 items-center gap-2 text-sm ${link}`}>
          <HistoryIcon aria-hidden="true" className="size-4" />
          {t("drafts.runs.page.audit")}
        </Link>
      </div>
    </section>
  )
}

function Loading({ t }: { t: DraftTranslate }) {
  return (
    <div role="status" aria-label={t("drafts.runs.page.loading")} className="grid gap-4">
      <Skeleton className="motion-reduce:animate-none h-10 w-full max-w-md" />
      <Skeleton className="motion-reduce:animate-none h-6 w-full max-w-lg" />
      <div className="grid gap-4 lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
        <div className={`${card} grid gap-5 p-5`}>
          <h2 className="text-base font-semibold">{t("drafts.runs.page.steps")}</h2>
          {[0, 1, 2].map((i) => (
            <Skeleton key={i} className="motion-reduce:animate-none h-10 w-2/3" />
          ))}
        </div>
        <div className={`${card} grid content-start gap-3 p-5`}>
          <h2 className="text-base font-semibold">{t("drafts.runs.page.details")}</h2>
          {[0, 1, 2, 3, 4].map((i) => (
            <Skeleton key={i} className="motion-reduce:animate-none h-5" />
          ))}
        </div>
      </div>
    </div>
  )
}

export function RunPage({ client, runId }: { client: RunClient; runId: string }) {
  const t = useDraftT()
  const tc = useT()
  const { zone } = useShortTime()
  const me = useMe()
  const { types } = useCapabilities(me.data?.tenant_id)
  const [view, setView] = React.useState<View>("loading")
  const [asking, setAsking] = React.useState(false)
  const [busy, setBusy] = React.useState(false)
  const [unconfirmed, setUnconfirmed] = React.useState(false)
  const [ended, setEnded] = React.useState(false)
  const [toast, setToast] = React.useState(false)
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
    const timer = setTimeout(() => setToast(false), 8000)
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
      setToast(true)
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
  const name = run ? (run.workflow.name ?? run.workflow.key) : ""
  const open = run !== null && ["running", "waiting", "needs_attention", "unknown"].includes(run.state)
  const type = run ? (types.find((x) => x.key === run.record.entity)?.name ?? (run.record.entity.charAt(0).toUpperCase() + run.record.entity.slice(1)).replaceAll("_", " ")) : ""

  return (
    <div ref={page} className="mx-auto grid w-full max-w-5xl content-start gap-4 p-4 md:p-8">
      <Breadcrumb t={t} {...(run ? { run } : {})} />
      {view === "loading" ? <Loading t={t} /> : null}
      {view === "forbidden" ? <ForbiddenState admin /> : null}
      {view === "notFound" ? (
        <div className={`${card} grid max-w-2xl justify-items-start gap-3 p-8`}>
          <h1 className="text-xl font-semibold">{t("drafts.runs.notFound.title")}</h1>
          <p className="text-sm text-muted-foreground">{t("drafts.runs.notFound.text")}</p>
          <Button variant="outline" className="h-11" render={<Link to={WORKFLOWS as never} />}>
            {t("drafts.runs.notFound.back")}
          </Button>
        </div>
      ) : null}
      {view === "error" ? (
        <div role="alert" className={`${card} grid max-w-2xl justify-items-start gap-3 p-8`}>
          <h1 className="text-xl font-semibold">{t("drafts.runs.error.title")}</h1>
          <p className="text-sm text-muted-foreground">{t("drafts.runs.error.text")}</p>
          <Button
            className="h-11"
            onClick={() => {
              setView("loading")
              void read().then(setView)
            }}
          >
            {t("drafts.runs.tryAgain")}
          </Button>
        </div>
      ) : null}
      {/* Always there, so what is put in it is announced. */}
      <div role="status">{ended ? <Notice tone="info" text={t("drafts.runs.stop.ended")} /> : null}</div>
      {run ? (
        // In reading and tab order: heading, record link, notices, the main button, steps, details.
        <div className="grid gap-4 md:grid-cols-[minmax(0,1fr)_auto] md:items-start">
          <div className="grid gap-2 md:col-start-1 md:row-start-1">
            <div className="flex flex-wrap items-center gap-3">
              <h1 ref={heading} tabIndex={-1} className="min-w-0 text-2xl font-semibold break-words">
                {name}
              </h1>
              <StatusPill state={run.state} text={stateName(tc, run.state, run.result)} icon />
              <DraftTag />
            </div>
            <p className="text-sm">
              <span className="me-1">{t(open ? "drafts.runs.page.runningOn" : "drafts.runs.page.ranOn")}</span>
              <Link to={`/workspace/tickets/${run.record.entity}/${run.record.id}` as never} className="text-primary underline underline-offset-4">
                {run.record.number}
              </Link>
              {run.record.title === null ? null : t("drafts.runs.page.title", { title: run.record.title })}
            </p>
            <p className="text-xs text-muted-foreground">{tc("time.zoneCaption", { zone })}</p>
          </div>
          <div className="grid gap-3 empty:hidden md:col-span-2 md:row-start-2">
            {run.state === "failed" ? <Failure t={t} run={run} /> : null}
            {run.state === "needs_attention" ? (
              <Notice tone="warning" title={t("drafts.runs.attention.title")} text={run.can_stop ? `${t("drafts.runs.attention.text")} ${t("drafts.runs.attention.stop")}` : t("drafts.runs.attention.text")} />
            ) : null}
            {run.on_hold ? <Notice tone="hold" title={t("drafts.runs.hold.title")} text={t("drafts.runs.hold.text")} /> : null}
          </div>
          {run.can_stop ? (
            <Button ref={stopButton} variant="outline" className="h-11 text-nava-danger md:col-start-2 md:row-start-1" onClick={() => setAsking(true)}>
              {t("drafts.runs.stop.button")}
            </Button>
          ) : null}
          <div className="grid items-start gap-4 md:col-span-2 lg:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
            <section aria-label={t("drafts.runs.page.steps")} className={`${card} overflow-hidden`}>
              <h2 className="border-b p-5 text-base font-semibold">{t("drafts.runs.page.steps")}</h2>
              <Steps t={t} run={run} />
            </section>
            <Details t={t} run={run} type={type} />
          </div>
        </div>
      ) : null}
      <div role="status">
        {toast ? (
          <p className="fixed bottom-4 left-1/2 flex -translate-x-1/2 items-center gap-2 rounded-lg bg-foreground px-4 py-3 text-sm whitespace-nowrap text-background">
            <CheckIcon aria-hidden="true" className="size-4" />
            {t("drafts.runs.stop.done")}
          </p>
        ) : null}
      </div>
      <Dialog open={asking} onOpenChange={(next) => !next && !sending.current && close()}>
        {asking && run ? (
          <DialogContent showCloseButton={false} className="sm:max-w-md" initialFocus={() => keep.current} finalFocus={() => stopButton.current ?? heading.current ?? newHeading()}>
            <DialogHeader>
              <DialogTitle>{t("drafts.runs.stop.title")}</DialogTitle>
              <DialogDescription>{t("drafts.runs.stop.text", { workflow: name, number: run.record.number })}</DialogDescription>
            </DialogHeader>
            {unconfirmed ? (
              <div role="alert">
                <Notice tone="danger" text={t("drafts.runs.stop.unconfirmed")} />
              </div>
            ) : null}
            <DialogFooter>
              <DialogClose disabled={busy} render={<Button ref={keep} variant="outline" className="h-11" />}>{t("drafts.runs.stop.keep")}</DialogClose>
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
                    {t("drafts.runs.stop.sending")}
                  </>
                ) : (
                  t("drafts.runs.stop.button")
                )}
              </Button>
            </DialogFooter>
          </DialogContent>
        ) : null}
      </Dialog>
    </div>
  )
}
