// Draft 2 (S57-T2): Workspace / AI Workflow Suggestion. It runs on a SuggestionClient the route gives it.
// Rules: nothing on the record changes until a person accepts; accepting applies the shown values only (D22);
// below the threshold there is no Accept; a rejection needs a reason (spec 8.1).
import * as React from "react"
import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
  Textarea,
} from "@nava/ui"
import { ArrowRightIcon, BotIcon, CheckIcon, ExternalLinkIcon, LockIcon, ShieldCheckIcon, SparklesIcon, TriangleAlertIcon, XIcon } from "lucide-react"

import { StatePanel } from "~/states/states"
import { DraftTag } from "../DraftTag"
import { useDraftT, type DraftTranslate } from "../i18n"
import type { SuggestionClient } from "./client"
import type { AiSuggestion, SuggestionView } from "./types"

const CODE = "rounded border bg-muted px-1.5 py-0.5 font-mono text-xs"

const pct = (n: number) => Math.round(n * 100)

function clock(iso: string | null) {
  if (!iso) return ""
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" })
}

function Card({ s, t, busy, onAccept, onReject, onTimeline }: { s: AiSuggestion; t: DraftTranslate; busy: boolean; onAccept(): void; onReject(): void; onTimeline(): void }) {
  const below = s.confidence < s.threshold
  return (
    <section aria-labelledby="sugg-title" data-testid="suggestion-card" className="overflow-hidden rounded-xl border border-[var(--nava-color-accent)] bg-card">
      <header className="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--nava-color-accent)]/20 bg-accent/40 px-5 py-3.5">
        <h2 id="sugg-title" className="flex flex-wrap items-center gap-2 text-base font-semibold">
          <SparklesIcon aria-hidden="true" className="size-4 text-[var(--nava-color-accent)]" />
          {t("drafts.sugg.card.title")} · {t("drafts.sugg.card.step")} <code className={CODE}>{s.step}</code>
          <span>
            ({t("drafts.sugg.card.autonomy")} <code className={CODE}>{s.autonomy}</code>)
          </span>
        </h2>
        <div className="flex flex-wrap items-center gap-2 text-xs">
          <span data-testid="confidence" className={`inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 font-semibold tabular-nums ${below ? "bg-[var(--nava-color-warning-subtle)] text-[var(--nava-color-warning)]" : "bg-accent text-accent-foreground"}`}>
            <span aria-hidden="true" className="size-1.5 rounded-full bg-current" />
            {t("drafts.sugg.card.confidence", { value: pct(s.confidence), threshold: pct(s.threshold), below: below ? "yes" : "no" })}
          </span>
          <span className="rounded-md border bg-card px-2 py-1">{t("drafts.sugg.card.model", { model: s.model })}</span>
        </div>
      </header>
      <div className="p-5">
        <div className="overflow-hidden rounded-lg border">
        <table className="w-full text-sm" aria-label={t("drafts.sugg.table")}>
          <thead className="bg-muted/60 text-left text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
            <tr>
              <th scope="col" className="p-3">{t("drafts.sugg.col.change")}</th>
              <th scope="col" className="p-3">{t("drafts.sugg.col.value")}</th>
            </tr>
          </thead>
          <tbody>
            {s.changes.map((c) => (
              <tr key={c.field} className="border-t">
                <th scope="row" className="p-3 text-left font-normal">
                  {t("drafts.sugg.field")} <code className={CODE}>{c.field}</code>
                </th>
                <td className="p-3">
                  <span className="inline-flex items-center gap-2">
                    <ArrowRightIcon aria-hidden="true" className="size-4 text-[var(--nava-color-accent)]" />
                    <span className="rounded bg-accent px-2 py-0.5 font-medium text-accent-foreground">{c.value}</span>
                  </span>
                </td>
              </tr>
            ))}
            {s.drafted_note ? (
              <tr className="border-t">
                <th scope="row" className="p-3 text-left align-top font-normal">{t("drafts.sugg.note")}</th>
                <td className="p-3">
                  <blockquote data-testid="drafted-note" className="rounded-md border bg-muted/40 p-3 italic">“{s.drafted_note}”</blockquote>
                  <p className="mt-1 text-xs text-muted-foreground">{t("drafts.sugg.noteHint")}</p>
                </td>
              </tr>
            ) : null}
          </tbody>
        </table>
        </div>
        <div className="mt-3 flex flex-wrap items-center justify-between gap-2">
          <p className="flex items-center gap-2 text-sm text-muted-foreground">
            <ShieldCheckIcon aria-hidden="true" className="size-4 text-primary" />
            {s.masks_applied ? t("drafts.sugg.masks") : t("drafts.sugg.masksNone")}
          </p>
          <Button variant="link" className="px-0" onClick={onTimeline}>
            {t("drafts.sugg.timeline", { n: s.turns })}
            <ExternalLinkIcon aria-hidden="true" />
          </Button>
        </div>
      </div>
      <footer className="flex flex-wrap items-center justify-end gap-3 border-t bg-muted/40 p-4">
        {below ? (
          <p data-testid="below-threshold" className="mr-auto text-sm font-medium">
            {t("drafts.sugg.below")}
          </p>
        ) : null}
        <Button variant="outline" disabled={busy} onClick={onReject}>
          {t("drafts.sugg.reject")}
        </Button>
        {below ? null : (
          <Button disabled={busy} onClick={onAccept}>
            <CheckIcon aria-hidden="true" />
            {t("drafts.sugg.accept")}
          </Button>
        )}
      </footer>
    </section>
  )
}

function Outcome({ s, t, onTimeline }: { s: AiSuggestion; t: DraftTranslate; onTimeline(): void }) {
  const accepted = s.status === "accepted"
  const text = accepted
    ? t("drafts.sugg.outcome.accepted", { who: s.decided_by ?? "", at: clock(s.decided_at), n: s.changes.length })
    : t("drafts.sugg.outcome.rejected", { who: s.decided_by ?? "", at: clock(s.decided_at), reason: s.reason ?? "" })
  return (
    <section aria-label={t("drafts.sugg.card.title")} data-testid="suggestion-outcome" className="flex flex-wrap items-center gap-3 rounded-xl border bg-card px-4 py-3 text-sm">
      {accepted ? <CheckIcon aria-hidden="true" className="size-4 text-[var(--nava-color-success)]" /> : <XIcon aria-hidden="true" className="size-4 text-muted-foreground" />}
      <p role="status">{text}</p>
      <Button variant="link" className="ml-auto px-0" onClick={onTimeline}>
        {t("drafts.sugg.timeline", { n: s.turns })}
      </Button>
    </section>
  )
}

export function SuggestionPage({ client }: { client: SuggestionClient }) {
  const t = useDraftT()
  const [view, setView] = React.useState<SuggestionView | null>(null)
  const [loadFailed, setLoadFailed] = React.useState(false)
  const [reload, setReload] = React.useState(0)
  const [busy, setBusy] = React.useState(false)
  const [error, setError] = React.useState<string | null>(null)
  const [rejecting, setRejecting] = React.useState(false)
  const [reason, setReason] = React.useState("")
  const [reasonError, setReasonError] = React.useState(false)
  const [tab, setTab] = React.useState("conversation")
  const runsTabRef = React.useRef<HTMLButtonElement>(null)

  React.useEffect(() => {
    let live = true
    setLoadFailed(false)
    client.get().then(
      (v) => live && setView(v),
      () => live && setLoadFailed(true),
    )
    return () => {
      live = false
    }
  }, [client, reload])

  if (loadFailed)
    return (
      <StatePanel testId="drafts-sugg-error" icon={<XIcon className="size-10" />} title={t("drafts.sugg.error.title")} body={t("drafts.sugg.error.body")} alert>
        <Button onClick={() => setReload((n) => n + 1)}>{t("drafts.sugg.error.retry")}</Button>
      </StatePanel>
    )
  if (!view)
    return (
      <p role="status" data-testid="drafts-sugg-loading" className="p-6 text-center text-muted-foreground">
        {t("drafts.sugg.loading")}
      </p>
    )

  const s = view.suggestion
  const run = view.runs[0] ?? null
  const failed = !s && run?.status === "failed"

  const accept = async () => {
    if (!s || busy) return
    setBusy(true)
    setError(null)
    try {
      // The payload sent is exactly the one on screen (D22).
      setView(await client.accept(s.id, s.changes.map((c) => ({ field: c.field, value: c.value }))))
    } catch {
      setError(t("drafts.sugg.acceptFailed"))
    } finally {
      setBusy(false)
    }
  }
  const reject = async () => {
    if (!s || busy) return
    if (reason.trim() === "") {
      setReasonError(true)
      return
    }
    setBusy(true)
    setError(null)
    try {
      setView(await client.reject(s.id, reason))
      setRejecting(false)
      setReason("")
    } catch {
      setRejecting(false)
      setError(t("drafts.sugg.rejectFailed"))
    } finally {
      setBusy(false)
    }
  }
  const openTimeline = () => {
    setTab("runs")
    // Move focus to the panel so a keyboard user lands on the timeline they asked for.
    requestAnimationFrame(() => runsTabRef.current?.focus())
  }

  return (
    <div className="flex flex-col gap-4 p-1">
      <header className="flex flex-col gap-1 border-b pb-4">
        <p className="text-sm text-muted-foreground">
          {t("drafts.sugg.breadcrumb")} › <span className="font-medium text-foreground">{t("drafts.sugg.record", { number: view.number })}</span> <span className="rounded-full bg-muted px-2 py-0.5 text-xs tabular-nums">{t("drafts.sugg.version", { n: view.version })}</span>
        </p>
        <div className="flex flex-wrap items-center gap-3">
          <h1 className="text-xl font-semibold tracking-tight">{view.title}</h1>
          <DraftTag />
        </div>
        <p className="flex flex-wrap items-center gap-2 text-sm">
          <span className="inline-flex items-center gap-1.5 font-medium">
            <span aria-hidden="true" className="size-2 rounded-full bg-[var(--nava-color-warning)]" />
            {view.state}
          </span>
          <span aria-hidden="true">·</span>
          <BotIcon aria-hidden="true" className="size-4 text-muted-foreground" />
          <span className="text-muted-foreground">{t("drafts.sugg.step")}</span>
          <code className={CODE}>{view.ai_step}</code>
          {s?.status === "pending" ? <span className="text-muted-foreground">{t("drafts.sugg.waiting")}</span> : null}
        </p>
      </header>

      <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_20rem]">
        <div className="flex min-w-0 flex-col gap-4">
          {error ? (
            <p role="alert" data-testid="sugg-action-error" className="rounded-md border border-destructive px-3 py-2 text-sm text-destructive">
              {error}
            </p>
          ) : null}
          {failed && run ? (
            <section data-testid="run-failed" role="alert" className="flex flex-wrap items-center gap-3 rounded-xl border border-destructive bg-card p-4 text-sm">
              <TriangleAlertIcon aria-hidden="true" className="size-4 text-destructive" />
              <p>{t("drafts.sugg.failed", { id: run.id, error: run.error ?? "" })}</p>
              <Button variant="outline" size="sm" className="ml-auto" onClick={openTimeline}>
                {t("drafts.sugg.viewRun")}
              </Button>
            </section>
          ) : null}
          {s && s.status === "pending" ? <Card s={s} t={t} busy={busy} onAccept={accept} onReject={() => { setReasonError(false); setRejecting(true) }} onTimeline={openTimeline} /> : null}
          {s && s.status !== "pending" ? <Outcome s={s} t={t} onTimeline={openTimeline} /> : null}

          <section className="overflow-hidden rounded-xl border bg-card">
          <Tabs value={tab} onValueChange={(v) => setTab(String(v))}>
            <TabsList variant="line" aria-label={t("drafts.sugg.tabs")} className="w-full justify-start border-b px-5">
              <TabsTrigger value="conversation">{t("drafts.sugg.tab.conversation")}</TabsTrigger>
              <TabsTrigger value="history">{t("drafts.sugg.tab.history")}</TabsTrigger>
              <TabsTrigger ref={runsTabRef} value="runs">{t("drafts.sugg.tab.runs", { n: view.runs.length })}</TabsTrigger>
            </TabsList>
            <TabsContent value="conversation" className="flex flex-col gap-3 p-5">
              {view.conversation.map((m) => (
                <article key={m.id} className={`flex gap-3 rounded-lg border p-3 ${m.internal ? "border-[var(--nava-color-warning-border)] bg-[var(--nava-color-warning-subtle)]" : "bg-card"}`}>
                  <span aria-hidden="true" className="grid size-8 shrink-0 place-items-center rounded-full bg-accent text-xs font-semibold text-accent-foreground">
                    {m.author.split(/\s+/).map((w) => Array.from(w)[0] ?? "").join("").slice(0, 2).toUpperCase()}
                  </span>
                  <div className="min-w-0 flex-1">
                    <p className="flex flex-wrap items-center gap-2 text-sm">
                      <span className="font-semibold">{m.author}</span>
                      {m.internal ? (
                        <span className="inline-flex items-center gap-1 rounded bg-[var(--nava-color-warning-subtle)] px-1.5 py-0.5 text-xs font-medium text-[var(--nava-color-warning)]">
                          <LockIcon aria-hidden="true" className="size-3" />
                          {m.role}
                        </span>
                      ) : (
                        <span className="rounded bg-muted px-1.5 py-0.5 text-xs">{m.role}</span>
                      )}
                      <span className="ml-auto tabular-nums text-muted-foreground">{m.at}</span>
                    </p>
                    <p className="mt-1 text-sm">{m.text}</p>
                  </div>
                </article>
              ))}
            </TabsContent>
            <TabsContent value="history" className="p-5">
              <ol data-testid="history" className="flex flex-col gap-2">
                {view.history.map((h) => (
                  <li key={h.id} className="rounded-lg border bg-card p-3 text-sm">
                    <span className="text-muted-foreground">{clock(h.at) || h.at}</span> · <span className="font-medium">{h.actor}</span> · {h.text}
                  </li>
                ))}
              </ol>
            </TabsContent>
            <TabsContent value="runs" className="p-5">
              <ul className="flex flex-col gap-2">
                {view.runs.map((r) => (
                  <li key={r.id} className="rounded-lg border bg-card p-3 text-sm">
                    <p className="font-semibold">{t("drafts.sugg.run", { id: r.id })}</p>
                    <p className="text-muted-foreground">{t("drafts.sugg.runTurns", { n: r.turns })} · {t("drafts.sugg.runCost", { cost: r.cost_usd.toFixed(3), tokens: r.tokens })}</p>
                  </li>
                ))}
              </ul>
            </TabsContent>
          </Tabs>
          </section>
        </div>

        <aside className="flex flex-col gap-4">
          <section aria-labelledby="sugg-details" className="rounded-xl border bg-card p-4">
            <h2 id="sugg-details" className="mb-2 text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
              {t("drafts.sugg.details")}
            </h2>
            <dl data-testid="record-fields" className="flex flex-col gap-2 text-sm">
              {view.fields.map((f) => (
                <div key={f.key} className="flex items-baseline justify-between gap-3 border-b pb-2 last:border-0 last:pb-0">
                  <dt className="text-muted-foreground">{f.label}</dt>
                  <dd className="text-right font-medium tabular-nums">
                    {f.key === "state" && f.value ? <span aria-hidden="true" className="mr-1.5 inline-block size-2 rounded-full bg-[var(--nava-color-warning)]" /> : null}
                    {f.value ?? <span className="text-muted-foreground">—</span>}
                    {f.restricted_to ? (
                      <span className="flex items-center justify-end gap-1 text-xs font-normal text-muted-foreground">
                        <LockIcon aria-hidden="true" className="size-3" />
                        {f.restricted_to}
                      </span>
                    ) : null}
                  </dd>
                </div>
              ))}
            </dl>
          </section>
          <section aria-labelledby="sugg-runs" className="rounded-xl border bg-card p-4">
            <h2 id="sugg-runs" className="mb-2 flex items-center justify-between text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
              {t("drafts.sugg.runsTitle")}
              <span className="rounded-full bg-muted px-2 py-0.5 normal-case tracking-normal">{t("drafts.sugg.runsCount", { n: view.runs.length })}</span>
            </h2>
            {view.runs.map((r) => (
              <div key={r.id} className="rounded-lg border bg-muted/40 p-3 text-sm tabular-nums">
                <p className="flex justify-between font-semibold">
                  {t("drafts.sugg.run", { id: r.id })}
                  <button type="button" className="font-normal text-[var(--nava-color-accent)] underline-offset-2 hover:underline" onClick={openTimeline}>
                    {t("drafts.sugg.runTurns", { n: r.turns })}
                  </button>
                </p>
                <p className="text-muted-foreground">{t("drafts.sugg.runCost", { cost: r.cost_usd.toFixed(3), tokens: r.tokens })}</p>
                <p className="text-xs text-muted-foreground">{r.status === "failed" ? t("drafts.sugg.runFailed") : r.token_state === "expired" ? t("drafts.sugg.tokenExpired") : t("drafts.sugg.tokenActive")}</p>
              </div>
            ))}
          </section>
        </aside>
      </div>

      <Dialog open={rejecting} onOpenChange={(o) => !busy && setRejecting(o)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("drafts.sugg.reject.title")}</DialogTitle>
            <DialogDescription>{t("drafts.sugg.reject.body")}</DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-1.5">
            <label htmlFor="sugg-reason" className="text-sm font-medium">
              {t("drafts.sugg.reject.label")}
            </label>
            <Textarea
              id="sugg-reason"
              value={reason}
              aria-invalid={reasonError}
              aria-describedby={reasonError ? "sugg-reason-error" : undefined}
              onChange={(e) => {
                setReason(e.target.value)
                if (e.target.value.trim()) setReasonError(false)
              }}
            />
            {reasonError ? (
              <p id="sugg-reason-error" role="alert" className="text-sm text-destructive">
                {t("drafts.sugg.reject.required")}
              </p>
            ) : null}
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setRejecting(false)}>
              {t("drafts.sugg.reject.cancel")}
            </Button>
            <Button disabled={busy} onClick={reject}>
              {t("drafts.sugg.reject.confirm")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
