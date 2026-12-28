// Admin / Workflow check (Stitch: Checking 427a5d7afe15403f825e89658ec15ed8, Ready d18b6e99edfc4268b7ae0f6d162afb4d,
// Problems b2892d459e5b42e4956e47cd7da28bb7, Warnings f6e029c75228481f84d16353688eced2, Someone else published
// d452cb9b6aca44beae356f2e34907502, Could not check or publish ad879121bcdc4624ad8b8b3643645a05).
import * as React from "react"
import { Button, Skeleton } from "@nava/ui"
import { CircleAlertIcon, CircleCheckIcon, TriangleAlertIcon } from "lucide-react"

import type { DraftTranslate } from "../i18n"
import { DraftTag } from "../DraftTag"
import { problemText } from "./check"
import { WorkflowError, type CheckResult, type RecordType, type StepType, type WorkflowClient } from "./client"
import { findStep } from "./model"
import { stepName } from "./parts"
import type { Draft } from "./useDraftSaving"

/** A publish that got no answer. It is sent again exactly as it was: the same key with anything else is a 409. */
export interface Unanswered {
  etag: string
  idempotencyKey: string
  include_already_due: boolean
  result: CheckResult
}

type State =
  | { kind: "checking" }
  /** `unsaved`: the save before the check failed, so the draft is not safe. */
  | { kind: "failed"; unsaved?: boolean }
  | { kind: "result"; result: CheckResult; publishing?: boolean }
  | { kind: "unconfirmed"; result: CheckResult; publishing?: boolean }
  | { kind: "published-meanwhile"; error: WorkflowError }

export interface CheckProps {
  t: DraftTranslate
  client: WorkflowClient
  workflowKey: string
  draft: Draft
  records: RecordType[]
  stepTypes: StepType[]
  trigger: string
  /** Saves what is not saved yet, and creates the draft if there is none. */
  flush(): Promise<boolean>
  etag(): string | null
  /** A 412: the builder shows who changed the draft. */
  onConflict(error: WorkflowError): void
  /** A 404: the draft no longer exists. */
  onGone(): void
  /** The builder keeps it while this page is closed, until it is answered or a later save shows it never happened. */
  unanswered: { current: Unanswered | null }
  /** True while a publish has no answer yet. */
  onPublishing(publishing: boolean): void
  /** Takes the newer version as the draft's base, so it can be published over it. */
  onRebase(version: number): void
  /** `problems`, when there is a result, mark the steps. */
  onBack(problems?: CheckResult["problems"]): void
  onList(): void
  /** "" is the trigger. */
  onGoToStep(key: string, problems: CheckResult["problems"]): void
  onPublished(version: number): void
}

const card = "grid gap-2 rounded-lg border bg-card p-6"
const notice = {
  danger: "rounded-lg border border-destructive/40 bg-nava-danger-subtle p-6",
  success: "rounded-lg border border-nava-success/40 bg-nava-success-subtle p-6",
  warning: "rounded-lg border border-nava-warning-border bg-nava-warning-subtle p-6",
}

export function CheckPage(props: CheckProps) {
  const { t, client, workflowKey, draft, records } = props
  const [state, setState] = React.useState<State>({ kind: "checking" })
  const [includeDue, setIncludeDue] = React.useState(false)
  const attempt = React.useRef("")
  const heading = React.useRef<HTMLHeadingElement>(null)
  const latest = React.useRef(props)
  latest.current = props

  const check = React.useCallback(async () => {
    setState({ kind: "checking" })
    setIncludeDue(false)
    // After a 412 or a 404 the builder takes over; any other failed save leaves nothing to check.
    if (!(await latest.current.flush())) return setState({ kind: "failed", unsaved: true })
    // Until the last publish is answered, there is nothing new to check.
    const pending = latest.current.unanswered.current
    if (pending) return setState({ kind: "unconfirmed", result: pending.result })
    try {
      const result = await client.checkDraft(workflowKey)
      attempt.current = crypto.randomUUID()
      setState({ kind: "result", result })
    } catch (error) {
      if (error instanceof WorkflowError && error.status === 404) return latest.current.onGone()
      setState({ kind: "failed" })
    }
  }, [client, workflowKey])
  React.useEffect(() => void check(), [check])
  // When the check ends, focus moves to the result's heading (specs, "Check and publish").
  React.useEffect(() => {
    if (state.kind !== "checking") heading.current?.focus()
  }, [state.kind])

  const publish = async (result: CheckResult) => {
    const version = result.current_version + 1
    setState((s) => ("result" in s ? { ...s, publishing: true } : s))
    const sent = props.unanswered.current ?? { etag: props.etag() ?? "", idempotencyKey: attempt.current, include_already_due: includeDue, result }
    const { result: _, ...request } = sent
    props.onPublishing(true)
    try {
      const answer = await client.publishDraft(workflowKey, request)
      props.unanswered.current = null
      props.onPublishing(false)
      props.onPublished(answer.version ?? version)
    } catch (error) {
      const status = error instanceof WorkflowError ? error.status : 0
      // A refusal answers the publish; anything else leaves it open.
      props.unanswered.current = [404, 409, 412, 422].includes(status) ? null : sent
      props.onPublishing(false)
      if (status === 404) return props.onGone()
      if (error instanceof WorkflowError && status === 412) return props.onConflict(error)
      if (error instanceof WorkflowError && error.code === "version_changed") return setState({ kind: "published-meanwhile", error })
      if (error instanceof WorkflowError && error.status === 422) return setState({ kind: "result", result: { ...result, problems: error.detail.problems ?? [] } })
      setState({ kind: "unconfirmed", result })
    }
  }

  const publishing = "publishing" in state && state.publishing === true
  const result = "result" in state ? state.result : null
  const problems = result?.problems ?? []
  const version = (result?.current_version ?? draft.base_version) + 1
  const type = records.find((r) => r.key === draft.body.trigger.entity)?.label.toLowerCase() ?? draft.body.trigger.entity
  const name = (step: string | null) => (step === null ? props.trigger : stepName(draft.labels, step))
  const goTo = (step: string | null) => props.onGoToStep(step !== null && findStep(draft.body, step) ? step : "", problems)
  const title = (icon: React.ReactNode, text: string, tone = "") => (
    <h2 ref={heading} tabIndex={-1} className={`flex items-center gap-2 font-semibold ${tone}`}>
      {icon}
      {text}
    </h2>
  )
  const due = result?.date_trigger?.already_due
  const conflictVersion = state.kind === "published-meanwhile" ? (state.error.detail.current_version ?? draft.base_version + 1) : 0
  const publisher = state.kind === "published-meanwhile" ? state.error.detail.published_by?.display_name : undefined
  const toDraft = () => props.onBack(state.kind === "result" ? problems : undefined)
  const back = (primary: boolean) => (
    <Button variant={primary ? "default" : "outline"} className={primary ? "h-11" : "h-11 bg-card"} disabled={publishing} onClick={toDraft}>
      {t("drafts.wf.check.back")}
    </Button>
  )

  return (
    <div className="mx-auto grid w-full max-w-3xl content-start gap-4 p-4 md:p-8">
      <nav aria-label={t("drafts.wf.builder.breadcrumb")} className="flex flex-wrap items-center gap-2 text-sm">
        <button type="button" className="min-h-6 text-primary hover:underline disabled:opacity-50" disabled={publishing} onClick={props.onList}>
          {t("drafts.wf.title")}
        </button>
        <span aria-hidden="true">{">"}</span>
        <button type="button" className="min-h-6 text-primary hover:underline disabled:opacity-50" disabled={publishing} onClick={toDraft}>
          {draft.name}
        </button>
        <span aria-hidden="true">{">"}</span>
        <span aria-current="page">{t("drafts.wf.builder.check")}</span>
      </nav>
      <div className="grid gap-1">
        <div className="flex items-center gap-2">
          <h1 className="text-2xl font-semibold">{t("drafts.wf.builder.check")}</h1>
          <DraftTag />
        </div>
        <p className="text-sm text-muted-foreground">
          {draft.base_version > 0 ? t("drafts.wf.check.subtitle", { name: draft.name, n: draft.base_version }) : t("drafts.wf.check.subtitleNew", { name: draft.name })}
        </p>
      </div>

      {state.kind === "checking" ? (
        <div role="status" className={card}>
          <p className="text-sm">{t("drafts.wf.check.checking")}</p>
          <Skeleton className="h-4 w-3/4" />
          <Skeleton className="h-4 w-11/12" />
          <Skeleton className="h-4 w-1/2" />
        </div>
      ) : null}

      {state.kind === "failed" ? (
        <div role="alert" className={`${notice.danger} flex flex-wrap items-center justify-between gap-3`}>
          <div>
            {title(<CircleAlertIcon aria-hidden="true" className="size-5 text-destructive" />, t(state.unsaved ? "drafts.wf.builder.unsavedTitle" : "drafts.wf.check.failedTitle"))}
            <p className="text-sm">{t(state.unsaved ? "drafts.wf.builder.unsavedText" : "drafts.wf.check.failedText")}</p>
          </div>
          <Button variant="outline" className="h-11 bg-card" onClick={() => void check()}>
            {t("drafts.wf.check.again")}
          </Button>
        </div>
      ) : null}

      {state.kind === "unconfirmed" ? (
        <div role="alert" className={`${notice.warning} flex flex-wrap items-center justify-between gap-3`}>
          <div>
            {title(<TriangleAlertIcon aria-hidden="true" className="size-5 text-nava-warning" />, t("drafts.wf.check.unconfirmed", { n: version }))}
            <p className="text-sm">{t("drafts.wf.check.unconfirmedText")}</p>
          </div>
          <Button variant="outline" className="h-11 bg-card" disabled={state.publishing} onClick={() => void publish(state.result)}>
            {t("drafts.wf.retry")}
          </Button>
        </div>
      ) : null}

      {state.kind === "published-meanwhile" ? (
        <div role="alert" className={`${notice.warning} grid gap-2`}>
          {title(
            <TriangleAlertIcon aria-hidden="true" className="size-5 text-nava-warning" />,
            publisher ? t("drafts.wf.check.meanwhile", { name: publisher, n: conflictVersion }) : t("drafts.wf.check.meanwhileNoName", { n: conflictVersion }),
          )}
          <p className="text-sm">{t("drafts.wf.check.meanwhileText", { base: draft.base_version, n: conflictVersion })}</p>
          {/* The read-only version page is a later task of the story, as "See versions" in the list is. */}
          <Button variant="link" className="h-11 justify-self-start px-0" disabled>
            {t("drafts.wf.check.view", { n: conflictVersion })}
          </Button>
        </div>
      ) : null}

      {result && state.kind === "result" && problems.length > 0 ? (
        <div className={`${notice.danger} grid gap-3`}>
          {title(<CircleAlertIcon aria-hidden="true" className="size-5" />, t("drafts.wf.check.problems", { n: problems.length }), "text-destructive")}
          <ul className="grid divide-y">
            {problems.map((p, i) => (
              <li key={i} className="flex items-start justify-between gap-3 py-2">
                <div>
                  <p className="text-sm font-semibold">{name(p.step)}</p>
                  <p className="text-sm">{problemText(t, draft.body, draft.labels, props.stepTypes, p)}</p>
                </div>
                <Button variant="link" className="h-11 shrink-0" aria-label={`${t("drafts.wf.check.goTo")}: ${name(p.step)}`} onClick={() => goTo(p.step)}>
                  {t("drafts.wf.check.goTo")}
                </Button>
              </li>
            ))}
          </ul>
        </div>
      ) : null}

      {result && state.kind === "result" && problems.length === 0 ? (
        <>
          {result.warnings.some((w) => w.code === "result_hidden_for_some") ? (
            <div className={`${notice.warning} grid gap-2`}>
              {title(<TriangleAlertIcon aria-hidden="true" className="size-5 text-nava-warning" />, t("drafts.wf.check.warnings"))}
              {result.warnings
                .filter((w) => w.code === "result_hidden_for_some")
                .map((w, i) => (
                  <div key={i}>
                    <p className="text-sm font-semibold">{t("drafts.wf.check.hiddenTitle")}</p>
                    <p className="text-sm">{t("drafts.wf.check.hiddenText")}</p>
                    <Button variant="link" className="h-11 px-0" onClick={() => goTo(w.step)}>
                      {t("drafts.wf.check.goToNamed", { step: name(w.step) })}
                    </Button>
                  </div>
                ))}
            </div>
          ) : (
            <div className={`${notice.success} grid gap-1`}>
              {title(<CircleCheckIcon aria-hidden="true" className="size-5 text-nava-success" />, t("drafts.wf.check.ready"))}
              <p className="text-sm">{t("drafts.wf.check.starts", { on: draft.body.trigger.on.replace(".", "_"), type, n: version })}</p>
            </div>
          )}
          {due && due.count > 0 ? (
            <fieldset className={card}>
              <legend className="sr-only">{t("drafts.wf.check.due")}</legend>
              <h3 aria-hidden="true" className="font-semibold">
                {t("drafts.wf.check.due")}
              </h3>
              <p className="text-sm">{due.capped ? t("drafts.wf.check.dueCapped") : t("drafts.wf.check.dueCount", { n: due.count })}</p>
              {[false, true].map((include) => (
                <label key={String(include)} className="flex min-h-11 items-center gap-3 text-sm">
                  <input type="radio" name="already-due" className="size-4" checked={includeDue === include} onChange={() => setIncludeDue(include)} />
                  {include ? (due.capped ? t("drafts.wf.check.dueAll") : t("drafts.wf.check.dueAlso", { n: due.count })) : t("drafts.wf.check.dueAfter")}
                </label>
              ))}
            </fieldset>
          ) : null}
          {result.open_runs.length > 0 ? (
            <section className={card}>
              <h3 className="font-semibold">{t("drafts.wf.check.runs")}</h3>
              <p className="text-sm text-muted-foreground">{t("drafts.wf.check.runsText")}</p>
              <ul className="grid divide-y">
                {result.open_runs.map((r) => (
                  <li key={r.version} className="flex justify-between gap-3 py-2 text-sm">
                    <span className="font-medium">{t("drafts.wf.check.version", { n: r.version })}</span>
                    <span>{result.open_runs_capped ? t("drafts.wf.failed.capped") : t("drafts.wf.check.open", { n: r.count })}</span>
                  </li>
                ))}
              </ul>
            </section>
          ) : null}
        </>
      ) : null}

      <div className="flex flex-wrap justify-end gap-3">
        {state.kind === "published-meanwhile" ? (
          <>
            {back(false)}
            <Button
              className="h-11"
              onClick={() => {
                props.onRebase(conflictVersion)
                // The rebased draft reaches the saver with the next render.
                setTimeout(() => void check())
              }}
            >
              {t("drafts.wf.check.again")}
            </Button>
          </>
        ) : problems.length > 0 ? (
          <>
            <Button className="h-11" disabled>
              {t("drafts.wf.check.publish", { n: version })}
            </Button>
            {back(true)}
          </>
        ) : (
          <>
            {back(false)}
            {state.kind === "checking" || state.kind === "result" ? (
              <Button className="h-11" disabled={state.kind !== "result" || state.publishing} onClick={() => state.kind === "result" && void publish(state.result)}>
                {t("drafts.wf.check.publish", { n: version })}
              </Button>
            ) : null}
          </>
        )}
      </div>
    </div>
  )
}
