// Admin / Workflow check (Stitch: Checking 427a5d7afe15403f825e89658ec15ed8, Ready d18b6e99edfc4268b7ae0f6d162afb4d,
// Problems b2892d459e5b42e4956e47cd7da28bb7, Warnings f6e029c75228481f84d16353688eced2, Someone else published
// d452cb9b6aca44beae356f2e34907502, Could not check or publish ad879121bcdc4624ad8b8b3643645a05).
import * as React from "react"
import { Button, Skeleton } from "@nava/ui"
import { CircleAlertIcon, CircleCheckIcon, TriangleAlertIcon } from "lucide-react"

import type { Translate } from "~/i18n/i18n"
import { numberProblems, problemText, secretRow } from "./check"
import { WorkflowError, type CheckResult, type Problem, type RecordType, type StepType, type WorkflowClient } from "./client"
import { findStep, offsetDays, type Trigger } from "./model"
import { stepName } from "./parts"
import type { Draft } from "./useDraftSaving"

/** A publish that got no answer. It is sent again exactly as it was: the same key with anything else is a 409. */
export interface Unanswered {
  etag: string
  idempotencyKey: string
  include_already_due: boolean
  result: CheckResult
}

/** A problem the builder marks at its step; `text` replaces the code's sentence. */
export type Mark = Problem & { text?: string }

/** A publish or check refused without a list of problems. `pointer` is never shown. */
const REFUSED = ["config_secret_in_content", "change_too_large"]

type State =
  | { kind: "checking" }
  /** `unsaved`: the save before the check failed, so the draft is not safe. */
  | { kind: "failed"; unsaved?: boolean }
  | { kind: "result"; result: CheckResult; publishing?: boolean }
  | { kind: "unconfirmed"; result: CheckResult; publishing?: boolean }
  | { kind: "published-meanwhile"; error: WorkflowError }
  | { kind: "refused"; code: string; pointer: string }
  /** A clear "no": the account lost the role, or the request itself was refused. Nothing was published. */
  | { kind: "forbidden" }
  | { kind: "rejected"; version: number }

export interface CheckProps {
  t: Translate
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
  onBack(marks?: Mark[]): void
  onList(): void
  /** "" is the trigger. */
  onGoToStep(key: string, marks: Mark[]): void
  /** Opens the workflow's name for editing. */
  onGoToName(): void
  onPublished(version: number): void
}

/** The server ignores the choice about records already due where the live version already starts on the same date. */
const sameStart = (live: { on: string; field?: string; offset?: string } | null, draft: Trigger) =>
  live?.on === "date.due" && draft.on === "date.due" && live.field === draft.field && offsetDays(live.offset) === offsetDays(draft.offset)

const card = "grid gap-2 rounded-lg border bg-card p-6"
/** A suspended organisation is a 403 too, and has its own full-screen notice. */
const forbidden = (error: unknown) => error instanceof WorkflowError && error.status === 403 && error.code !== "tenant_suspended"
const notice = {
  danger: "rounded-lg border border-destructive/40 bg-nava-danger-subtle p-6",
  success: "rounded-lg border border-nava-success/40 bg-nava-success-subtle p-6",
  warning: "rounded-lg border border-nava-warning-border bg-nava-warning-subtle p-6",
}

export function CheckPage(props: CheckProps) {
  const { t, client, workflowKey, draft, records } = props
  const [state, setState] = React.useState<State>({ kind: "checking" })
  const [includeDue, setIncludeDue] = React.useState(false)
  /** What the list says of the workflow as it is now; read with every check. */
  const [live, setLive] = React.useState({ off: false, sameStart: false })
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
      const found = await client.checkDraft(workflowKey)
      // Without the list the page can't say what publishing does.
      const rows = await client.list().catch(() => null)
      if (!rows) return setState({ kind: "failed" })
      const { t, draft, records, stepTypes } = latest.current
      const row = rows.find((r) => r.key === workflowKey)
      setLive({ off: row?.enabled === false, sameStart: sameStart(row?.published ? row.trigger : null, draft.body.trigger) })
      const fields = records.find((r) => r.key === draft.body.trigger.entity)?.fields ?? []
      attempt.current = crypto.randomUUID()
      setState({ kind: "result", result: { ...found, problems: [...found.problems, ...numberProblems(t, draft.body, stepTypes, fields, found.problems)] } })
    } catch (error) {
      if (error instanceof WorkflowError && error.status === 404) return latest.current.onGone()
      if (error instanceof WorkflowError && REFUSED.includes(error.code)) return setState({ kind: "refused", code: error.code, pointer: error.detail.pointer ?? "" })
      if (forbidden(error)) return setState({ kind: "forbidden" })
      setState({ kind: "failed" })
    }
  }, [client, workflowKey])
  React.useEffect(() => void check(), [check])
  const publishing = "publishing" in state && state.publishing === true
  // When a check or a publish ends, focus moves to the result's heading (specs, "Check and publish").
  React.useEffect(() => {
    if (state.kind !== "checking" && !publishing) heading.current?.focus()
  }, [state.kind, publishing])
  // Any name of the draft may be the refused value, or hold it.
  const hidden = state.kind === "refused" && state.code === "config_secret_in_content"

  const publish = async (result: CheckResult) => {
    const version = result.current_version + 1
    setState((s) => ("result" in s ? { ...s, publishing: true } : s))
    const again = props.unanswered.current !== null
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
      // Another 409 is about the Idempotency-Key, so the first send may still be under way.
      // A 403 to a second send says nothing about the first, which may have gone through.
      const unknown = again && forbidden(error)
      const refused = !unknown && ([400, 403, 404, 412, 422, 428].includes(status) || (error instanceof WorkflowError && error.code === "version_changed"))
      props.unanswered.current = refused ? null : sent
      props.onPublishing(false)
      if (status === 404) return props.onGone()
      if (error instanceof WorkflowError && status === 412) return props.onConflict(error)
      if (error instanceof WorkflowError && error.code === "version_changed") return setState({ kind: "published-meanwhile", error })
      if (error instanceof WorkflowError && REFUSED.includes(error.code)) return setState({ kind: "refused", code: error.code, pointer: error.detail.pointer ?? "" })
      if (status === 422 && error instanceof WorkflowError && error.detail.problems?.length) return setState({ kind: "result", result: { ...result, problems: error.detail.problems } })
      if (forbidden(error) && !unknown) return setState({ kind: "forbidden" })
      if ([400, 422, 428].includes(status)) return setState({ kind: "rejected", version })
      setState({ kind: "unconfirmed", result })
    }
  }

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
  const fields = records.find((r) => r.key === draft.body.trigger.entity)?.fields ?? []
  const secret = hidden ? secretRow(t, draft.body, props.stepTypes, fields, state.pointer) : null
  const marks: Mark[] | undefined = secret?.step ? [{ step: secret.step, pointer: "", code: "secret", text: secret.text }] : undefined
  const toDraft = () => props.onBack(state.kind === "result" ? problems : marks)
  const back = (primary: boolean) => (
    <Button variant={primary ? "default" : "outline"} className={primary ? "h-11" : "h-11 bg-card"} disabled={publishing} onClick={toDraft}>
      {t("admin.wf.check.back")}
    </Button>
  )

  return (
    <div className="mx-auto grid w-full max-w-3xl content-start gap-4 p-4 md:p-8">
      <nav aria-label={t("admin.wf.builder.breadcrumb")} className="flex flex-wrap items-center gap-2 text-sm">
        <button type="button" className="min-h-6 text-primary hover:underline disabled:opacity-50" disabled={publishing} onClick={props.onList}>
          {t("admin.wf.title")}
        </button>
        <span aria-hidden="true">{">"}</span>
        <button type="button" className="min-h-6 text-primary hover:underline disabled:opacity-50" disabled={publishing} onClick={toDraft}>
          {hidden ? t("admin.wf.check.thisWorkflow") : draft.name}
        </button>
        <span aria-hidden="true">{">"}</span>
        <span aria-current="page">{t("admin.wf.builder.check")}</span>
      </nav>
      <div className="grid gap-1">
        <div className="flex items-center gap-2">
          <h1 className="text-2xl font-semibold">{t("admin.wf.builder.check")}</h1>
        </div>
        <p className="text-sm text-muted-foreground">
          {hidden
            ? draft.base_version > 0
              ? t("admin.wf.check.basedDraft", { n: draft.base_version })
              : t("admin.wf.builder.neverPublished")
            : draft.base_version > 0
              ? t("admin.wf.check.subtitle", { name: draft.name, n: draft.base_version })
              : t("admin.wf.check.subtitleNew", { name: draft.name })}
        </p>
      </div>

      {state.kind === "checking" ? (
        <div role="status" className={card}>
          <p className="text-sm">{t("admin.wf.check.checking")}</p>
          <Skeleton className="h-4 w-3/4" />
          <Skeleton className="h-4 w-11/12" />
          <Skeleton className="h-4 w-1/2" />
        </div>
      ) : null}

      {state.kind === "failed" ? (
        <div role="alert" className={`${notice.danger} flex flex-wrap items-center justify-between gap-3`}>
          <div>
            {title(<CircleAlertIcon aria-hidden="true" className="size-5 text-destructive" />, t(state.unsaved ? "admin.wf.builder.unsavedTitle" : "admin.wf.check.failedTitle"))}
            <p className="text-sm">{t(state.unsaved ? "admin.wf.builder.unsavedText" : "admin.wf.check.failedText")}</p>
          </div>
          <Button variant="outline" className="h-11 bg-card" onClick={() => void check()}>
            {t("admin.wf.check.again")}
          </Button>
        </div>
      ) : null}

      {state.kind === "unconfirmed" ? (
        <div role="alert" className={`${notice.warning} flex flex-wrap items-center justify-between gap-3`}>
          <div>
            {title(<TriangleAlertIcon aria-hidden="true" className="size-5 text-nava-warning" />, t("admin.wf.check.unconfirmed", { n: version }))}
            <p className="text-sm">{t("admin.wf.check.unconfirmedText")}</p>
          </div>
          <Button variant="outline" className="h-11 bg-card" disabled={state.publishing} onClick={() => void publish(state.result)}>
            {t("admin.wf.retry")}
          </Button>
        </div>
      ) : null}

      {state.kind === "published-meanwhile" ? (
        <div role="alert" className={`${notice.warning} grid gap-2`}>
          {title(
            <TriangleAlertIcon aria-hidden="true" className="size-5 text-nava-warning" />,
            publisher ? t("admin.wf.check.meanwhile", { name: publisher, n: conflictVersion }) : t("admin.wf.check.meanwhileNoName", { n: conflictVersion }),
          )}
          <p className="text-sm">{t("admin.wf.check.meanwhileText", { base: draft.base_version, n: conflictVersion })}</p>
        </div>
      ) : null}

      {state.kind === "forbidden" || state.kind === "rejected" ? (
        <div className={`${notice.danger} grid gap-3`}>
          {title(<CircleAlertIcon aria-hidden="true" className="size-5" />, state.kind === "forbidden" ? t("admin.wf.check.forbidden") : t("admin.wf.check.rejected", { n: state.version }), "text-destructive")}
          <p className="text-sm">{t(state.kind === "forbidden" ? "admin.wf.check.forbiddenText" : "admin.wf.check.rejectedText")}</p>
        </div>
      ) : null}

      {state.kind === "refused" ? (
        <div className={`${notice.danger} grid gap-3`}>
          {title(<CircleAlertIcon aria-hidden="true" className="size-5" />, t(state.code === "change_too_large" ? "admin.wf.check.tooLarge" : "admin.wf.check.secret"), "text-destructive")}
          <p className="text-sm">{t(state.code === "change_too_large" ? "admin.wf.check.tooLargeText" : "admin.wf.check.secretText")}</p>
          {secret ? (
            <div className="flex items-start justify-between gap-3 border-t border-destructive/25 pt-2">
              <div>
                <p className="text-sm font-semibold">{secret.title}</p>
                <p className="text-sm">{secret.text}</p>
              </div>
              {secret.step !== undefined ? (
                <Button variant="link" className="h-11 shrink-0" aria-label={`${t("admin.wf.check.goTo")}: ${secret.title}`} onClick={() => props.onGoToStep(secret.step!, marks ?? [])}>
                  {t("admin.wf.check.goTo")}
                </Button>
              ) : secret.name ? (
                <Button variant="link" className="h-11 shrink-0" aria-label={`${t("admin.wf.check.goToName")}: ${secret.title}`} onClick={props.onGoToName}>
                  {t("admin.wf.check.goToName")}
                </Button>
              ) : null}
            </div>
          ) : null}
        </div>
      ) : null}

      {result && state.kind === "result" && problems.length > 0 ? (
        <div className={`${notice.danger} grid gap-3`}>
          {title(<CircleAlertIcon aria-hidden="true" className="size-5" />, t("admin.wf.check.problems", { n: problems.length }), "text-destructive")}
          <ul className="grid divide-y">
            {problems.map((p, i) => (
              <li key={i} className="flex items-start justify-between gap-3 py-2">
                <div>
                  <p className="text-sm font-semibold">{name(p.step)}</p>
                  <p className="text-sm">{(p as Mark).text ?? problemText(t, draft.body, draft.labels, props.stepTypes, p, fields)}</p>
                </div>
                <Button variant="link" className="h-11 shrink-0" aria-label={`${t("admin.wf.check.goTo")}: ${name(p.step)}`} onClick={() => goTo(p.step)}>
                  {t("admin.wf.check.goTo")}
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
              {title(<TriangleAlertIcon aria-hidden="true" className="size-5 text-nava-warning" />, t("admin.wf.check.warnings"))}
              {result.warnings
                .filter((w) => w.code === "result_hidden_for_some")
                .map((w, i) => (
                  <div key={i}>
                    <p className="text-sm font-semibold">{t("admin.wf.check.hiddenTitle")}</p>
                    <p className="text-sm">{t("admin.wf.check.hiddenText")}</p>
                    <Button variant="link" className="h-11 px-0" onClick={() => goTo(w.step)}>
                      {t("admin.wf.check.goToNamed", { step: name(w.step) })}
                    </Button>
                  </div>
                ))}
            </div>
          ) : (
            <div className={`${notice.success} grid gap-1`}>
              {title(<CircleCheckIcon aria-hidden="true" className="size-5 text-nava-success" />, t("admin.wf.check.ready"))}
              {live.off ? null : <p className="text-sm">{t("admin.wf.check.starts", { on: draft.body.trigger.on.replace(".", "_"), type, n: version })}</p>}
            </div>
          )}
          {live.off ? (
            <div className={`${notice.warning} grid gap-1`}>
              {/* Not `title`: the focus stays on the first box's heading. */}
              <h2 className="flex items-center gap-2 font-semibold">
                <TriangleAlertIcon aria-hidden="true" className="size-5 text-nava-warning" />
                {t("admin.wf.check.off")}
              </h2>
              <p className="pl-7 text-sm">{t("admin.wf.check.offText", { n: version })}</p>
            </div>
          ) : null}
          {due && due.count > 0 && !live.sameStart ? (
            <fieldset className={card}>
              <legend className="sr-only">{t("admin.wf.check.due")}</legend>
              <h3 aria-hidden="true" className="font-semibold">
                {t("admin.wf.check.due")}
              </h3>
              <p className="text-sm">{due.capped ? t("admin.wf.check.dueCapped") : t("admin.wf.check.dueCount", { n: due.count })}</p>
              {[false, true].map((include) => (
                <label key={String(include)} className="flex min-h-11 items-center gap-3 text-sm">
                  <input type="radio" name="already-due" className="size-4" checked={includeDue === include} onChange={() => setIncludeDue(include)} />
                  {include ? (due.capped ? t("admin.wf.check.dueAll") : t("admin.wf.check.dueAlso", { n: due.count })) : t(live.off ? "admin.wf.check.dueAfterOn" : "admin.wf.check.dueAfter")}
                </label>
              ))}
            </fieldset>
          ) : null}
          {result.open_runs.length > 0 ? (
            <section className={card}>
              <h3 className="font-semibold">{t("admin.wf.check.runs")}</h3>
              <p className="text-sm text-muted-foreground">{t("admin.wf.check.runsText")}</p>
              <ul className="grid divide-y">
                {result.open_runs.map((r) => (
                  <li key={r.version} className="flex justify-between gap-3 py-2 text-sm">
                    <span className="font-medium">{t("admin.wf.check.version", { n: r.version })}</span>
                    <span>{result.open_runs_capped ? t("admin.wf.failed.capped") : t("admin.wf.check.open", { n: r.count })}</span>
                  </li>
                ))}
              </ul>
            </section>
          ) : null}
        </>
      ) : null}

      <div className="flex flex-wrap justify-end gap-3">
        {state.kind === "forbidden" ? (
          <Button className="h-11" onClick={props.onList}>
            {t("admin.wf.gone.list")}
          </Button>
        ) : state.kind === "rejected" ? (
          <>
            {back(false)}
            <Button className="h-11" onClick={() => void check()}>
              {t("admin.wf.check.again")}
            </Button>
          </>
        ) : state.kind === "published-meanwhile" ? (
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
              {t("admin.wf.check.again")}
            </Button>
          </>
        ) : problems.length > 0 || state.kind === "refused" ? (
          <>
            <Button className="h-11" disabled>
              {t("admin.wf.check.publish", { n: version })}
            </Button>
            {back(true)}
          </>
        ) : (
          <>
            {back(false)}
            {state.kind === "checking" || state.kind === "result" ? (
              <Button className="h-11" disabled={state.kind !== "result" || state.publishing} onClick={() => state.kind === "result" && void publish(state.result)}>
                {t("admin.wf.check.publish", { n: version })}
              </Button>
            ) : null}
          </>
        )}
      </div>
    </div>
  )
}
