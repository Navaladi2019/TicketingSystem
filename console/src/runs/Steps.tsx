// The steps of a run as a list (Stitch: Admin / Workflow run / Notices and step rows d94bc0ea9b124d078461056886848a62).
import { CheckIcon, CircleAlertIcon, EyeOffIcon, HistoryIcon, SquareIcon, XIcon } from "lucide-react"

import { StepIcon, typeName } from "~/admin/workflows/parts"
import type { Translate } from "~/i18n/i18n"
import type { RunDetail, RunStep } from "./client"
import { failureText, resultName, useShortTime } from "./parts"

function detail(t: Translate, run: RunDetail, step: RunStep, time: (iso: string) => string): string {
  const type = typeName(t, step.type)
  if (step.status === "stopped") return t("runs.step.stopped", { type })
  if (step.status === "failed") return run.failure?.step === step.key ? t("runs.step.failed", { type, reason: failureText(t, "short", run.failure.code) }) : type
  if (step.status === "current") {
    if (run.state === "needs_attention") return t("runs.step.notFinished", { type })
    if (step.waiting_until) return t("runs.step.waitingUntil", { type, time: time(step.waiting_until) })
    return type
  }
  const result = step.type === "end" ? resultName(run.result) : null
  if (result !== null) return t("runs.step.result", { type, result })
  return step.exit_label ? t("runs.step.wentTo", { type, way: step.exit_label }) : type
}

/** A retried run starts at its first row, unless rows before it were not recorded (specs section 4). */
function rowText(t: Translate, run: RunDetail, step: RunStep, time: (iso: string) => string, first: boolean): string {
  const text = detail(t, run, step, time)
  return first && run.retry_of && !run.earlier_steps_missing ? t("runs.step.retried", { text }) : text
}

const circle = "z-10 flex size-8 shrink-0 items-center justify-center rounded-full"

function Mark({ step, attention }: { step: RunStep; attention: boolean }) {
  if (step.status === "failed")
    return (
      <span className={`${circle} bg-nava-danger text-nava-text-inv`}>
        <XIcon aria-hidden="true" className="size-4" />
      </span>
    )
  if (step.status === "current")
    return attention ? (
      <span className={`${circle} bg-nava-warning text-nava-text-inv`}>
        <CircleAlertIcon aria-hidden="true" className="size-4" />
      </span>
    ) : (
      <span className={`${circle} bg-primary text-primary-foreground`}>
        <StepIcon type={step.type} />
      </span>
    )
  return <span className={`${circle} bg-muted`}>{step.status === "stopped" ? <SquareIcon aria-hidden="true" className="size-3" /> : <CheckIcon aria-hidden="true" className="size-4" />}</span>
}

// The line that joins a row's mark to the next one.
const row = "relative flex gap-4 px-5 py-4 [&:not(:last-child)]:after:absolute [&:not(:last-child)]:after:top-12 [&:not(:last-child)]:after:-bottom-4 [&:not(:last-child)]:after:left-9 [&:not(:last-child)]:after:w-px [&:not(:last-child)]:after:bg-border"

export function Steps({ t, run }: { t: Translate; run: RunDetail }) {
  const { time } = useShortTime()
  const attention = run.state === "needs_attention"
  return (
    <ol>
      {run.earlier_steps_missing ? (
        <li className={row}>
          <span className={`${circle} bg-muted`}>
            <HistoryIcon aria-hidden="true" className="size-4" />
          </span>
          <span className="grid gap-0.5">
            <span className="text-sm font-medium">{t("runs.step.earlier")}</span>
            <span className="text-sm text-muted-foreground">{t("runs.step.earlierWhy")}</span>
          </span>
        </li>
      ) : null}
      {run.steps.map((step, i) => {
        const current = step.status === "current"
        const tone = step.status === "failed" ? "bg-nava-danger-subtle" : current ? (attention ? "bg-nava-warning-subtle" : "bg-nava-accent-subtle/50") : ""
        return (
          // A retried or repeated key is still one row each.
          <li key={`${i}:${step.key}`} aria-current={current ? "step" : undefined} className={`${row} ${tone}`}>
            <Mark step={step} attention={attention} />
            <span className="flex min-w-0 flex-1 flex-col gap-0.5 sm:flex-row sm:justify-between sm:gap-4">
              <span className="grid min-w-0 gap-0.5">
                <span className="text-sm font-medium break-words">{step.label ?? step.key}</span>
                <span className="text-sm text-muted-foreground [overflow-wrap:anywhere]">{rowText(t, run, step, time, i === 0)}</span>
              </span>
              <time dateTime={step.at} className="shrink-0 text-sm text-muted-foreground">
                {time(step.at)}
              </time>
            </span>
          </li>
        )
      })}
      {run.further_steps_hidden ? (
        <li className={`${row} items-center border-t`}>
          <span className={circle}>
            <EyeOffIcon aria-hidden="true" className="size-4" />
          </span>
          <span className="text-sm text-muted-foreground">{t("runs.step.hidden")}</span>
        </li>
      ) : null}
    </ol>
  )
}
