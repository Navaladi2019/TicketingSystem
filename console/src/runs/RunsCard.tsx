// The Workflows card of a ticket (Stitch: Workspace / Ticket workflows / Running 542cad413b234bbaa2b9d5108238e0ec,
// Several runs, tenant admin e4c305f3bfaa454e810b5215a04c2a33, Card states 798b7642743b4d8f964f7b41402cea5d).
// It shows what the API returned and nothing else: no count, and no note that anything was left out. Until the first
// answer there is no card at all, so the person who raised the ticket never sees one flash.
import * as React from "react"
import { Link } from "@tanstack/react-router"
import { Button, Skeleton } from "@nava/ui"

import { useT } from "~/i18n/i18n"
import { RunError, type Run, type RunClient } from "./client"
import { StatusPill, stateName, useShortTime } from "./parts"

/** A run and the attempts it retried, newest first. */
interface Attempts {
  run: Run
  earlier: Run[]
}

/** A failed run that another run of the same page of the list retries sits under that run; a chain is one flat list
 * under the newest. Attempts on different pages stay rows of their own. */
function group(page: Run[]): Attempts[] {
  const byId = new Map(page.map((r) => [r.id, r]))
  const retried = (run: Run): Run | undefined => {
    const before = run.retry_of ? byId.get(run.retry_of) : undefined
    return before?.state === "failed" ? before : undefined
  }
  const under = new Set(page.flatMap((r) => retried(r)?.id ?? []))
  return page
    .filter((r) => !under.has(r.id))
    .map((run) => {
      const earlier: Run[] = []
      for (let next = retried(run); next && !earlier.includes(next); next = retried(next)) earlier.push(next)
      return { run, earlier }
    })
}

/** Every page of the list: the card has no "Load more", and a run is kept for 30 days. */
async function allRuns(client: RunClient, entity: string, id: string): Promise<Attempts[]> {
  const runs: Attempts[] = []
  let cursor: string | undefined
  do {
    const page = await client.listRuns(entity, id, cursor)
    runs.push(...group(page.items))
    cursor = page.next_cursor
  } while (cursor)
  return runs
}

function ViewRun({ to, label }: { to: string; label: string }) {
  const t = useT()
  return (
    <Link to={to as never} aria-label={label} className="inline-flex min-h-11 items-center text-sm font-medium text-primary hover:underline">
      {t("runs.card.view")}
    </Link>
  )
}

/** Times and links come only to tenant admins and auditors (ADR-024 D8); other staff read "Earlier attempt" on each row. */
function Earlier({ name, runs, runPath }: { name: string; runs: Run[]; runPath: ((runId: string) => string) | undefined }) {
  const t = useT()
  const { time } = useShortTime()
  const label = React.useId()
  const timed = runs.some((r) => r.started_at)
  return (
    <div className="mt-1 grid w-full gap-1 border-s ps-3">
      {timed ? (
        <p id={label} className="text-xs text-muted-foreground">
          {t("runs.card.earlierLabel", { n: runs.length })}
        </p>
      ) : null}
      <ul aria-labelledby={timed ? label : undefined} className="grid gap-2">
        {runs.map((run) => (
          <li key={run.id} className="grid justify-items-start gap-1">
            <div className="flex w-full flex-wrap items-center justify-between gap-x-3 gap-y-1">
              <span className="text-sm">{run.started_at ? time(run.started_at) : t("runs.card.earlier")}</span>
              <StatusPill state={run.state} text={stateName(t, run.state, run.result)} />
            </div>
            {run.can_open && runPath && run.started_at ? <ViewRun to={runPath(run.id)} label={t("runs.card.viewEarlier", { name, time: time(run.started_at) })} /> : null}
          </li>
        ))}
      </ul>
    </div>
  )
}

/** 403 (the person who raised the ticket) and 404 (a record that can't be read): there is no card at all. */
const noCard = (error: unknown) => error instanceof RunError && (error.status === 403 || error.status === 404)

/**
 * Without `runPath` no row links to the run page. `raisedByReader`: a failed first request then draws no card, because
 * this reader may be one who must never see it (a tenant admin or auditor who raised the ticket reloads the page).
 */
export function RunsCard({ client, entity, id, runPath, raisedByReader = false }: { client: RunClient; entity: string; id: string; runPath?(runId: string): string; raisedByReader?: boolean }) {
  const t = useT()
  const heading = React.useId()
  const title = React.useRef<HTMLHeadingElement>(null)
  const record = `${entity}/${id}`
  const [loaded, setLoaded] = React.useState<{ record: string; runs: Attempts[] | "loading" | "error" | "none" } | null>(null)
  const [attempt, setAttempt] = React.useState(0)
  React.useEffect(() => {
    let current = true
    // Trying again keeps the card that offered it.
    setLoaded((was) => (was?.record === record ? { record, runs: "loading" } : null))
    allRuns(client, entity, id).then(
      (runs) => current && setLoaded({ record, runs }),
      (error) => current && setLoaded({ record, runs: noCard(error) ? "none" : "error" }),
    )
    return () => void (current = false)
  }, [client, entity, id, record, attempt])
  // Another record's answer is never drawn, not even for one frame.
  const runs = loaded?.record === record ? loaded.runs : null
  if (runs === null || runs === "none" || (runs === "error" && raisedByReader)) return null
  return (
    <section aria-labelledby={heading} className="grid content-start gap-3 rounded-xl border bg-card p-4">
      <h2 ref={title} id={heading} tabIndex={-1} className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
        {t("runs.card.title")}
      </h2>
      {runs === "loading" ? (
        <div role="status" aria-label={t("runs.card.loading")} className="grid gap-3">
          <Skeleton className="motion-reduce:animate-none h-5 w-3/4" />
          <Skeleton className="motion-reduce:animate-none h-5 w-1/2" />
        </div>
      ) : runs === "error" ? (
        <div className="grid justify-items-start gap-1">
          <p role="alert" className="text-sm text-muted-foreground">
            {t("runs.card.error")}
          </p>
          <Button
            variant="link"
            className="h-11 px-0"
            onClick={() => {
              title.current?.focus() // The button goes while the card loads.
              setAttempt((n) => n + 1)
            }}
          >
            {t("runs.card.tryAgain")}
          </Button>
        </div>
      ) : runs.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t("runs.card.empty")}</p>
      ) : (
        <ul className="grid grid-cols-[minmax(0,1fr)] divide-y">
          {runs.map(({ run, earlier }) => {
            const name = run.workflow.name ?? run.workflow.key
            return (
              <li key={run.id} className="grid grid-cols-[minmax(0,1fr)] justify-items-start gap-1 py-3 first:pt-0 last:pb-0">
                {/* A status that does not fit beside the name goes under it. */}
                <div className="flex w-full flex-wrap items-center justify-between gap-x-3 gap-y-1">
                  <span className="min-w-0 text-sm font-medium break-words">{name}</span>
                  <StatusPill state={run.state} text={run.state === "ended" ? t("runs.card.ended") : stateName(t, run.state, run.result)} />
                </div>
                {run.state === "ended" ? <p className="text-sm text-muted-foreground">{t("runs.card.notRecorded")}</p> : null}
                {run.state === "failed" && !run.can_open ? <p className="text-sm text-muted-foreground">{t("runs.card.why")}</p> : null}
                {run.can_open && runPath ? <ViewRun to={runPath(run.id)} label={t("runs.card.viewNamed", { name })} /> : null}
                {earlier.length > 0 ? <Earlier name={name} runs={earlier} runPath={runPath} /> : null}
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}
