// The content of the retry dialog (Stitch: Admin / Workflow run / Retry dialog df257f9c9b65458ab8f2dfd9525e1cb1, hidden
// step cfc1aff9abc94f33bb128486c2b37039, Retry not confirmed 05c4555e241e4e229ec67ff3cf36b878). It is mounted while the
// dialog is open, so closing it drops the Idempotency-Key.
import * as React from "react"
import { Button, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@nava/ui"
import { CircleAlertIcon, Loader2Icon, TriangleAlertIcon } from "lucide-react"

import type { Translate } from "~/i18n/i18n"
import { answered, refusal } from "./answered"
import { RunError, type RunClient, type RunDetail } from "./client"

/** The 409 codes of `:retry`. Any other failure that is not a 403 or 404 leaves the retry unconfirmed. */
const REFUSED = ["already_retried", "workflow_off", "not_retryable"] as const
export type RetryRefusal = (typeof REFUSED)[number]

export function RetryDialog({ t, client, run, cancel, sending, onStarted, onRefused, onGone, onUnconfirmed }: {
  t: Translate
  client: RunClient
  run: RunDetail
  cancel: React.RefObject<HTMLButtonElement | null>
  /** True while a request is on its way, so the page doesn't close the dialog. */
  sending: React.RefObject<boolean>
  onStarted(next: RunDetail): void
  onRefused(code: RetryRefusal): Promise<void>
  onGone(why: "notFound" | "forbidden"): void
  onUnconfirmed(): void
}) {
  const [busy, setBusy] = React.useState(false)
  const [unconfirmed, setUnconfirmed] = React.useState(false)
  const key = React.useRef<string | null>(null)
  const { failure, workflow } = run
  // An answer that comes after the page was left must not move the reader. The retry itself still counts.
  const mounted = React.useRef(false)
  React.useEffect(() => {
    mounted.current = true
    return () => void (mounted.current = false)
  }, [])
  // Named only when the run failed at that step, not somewhere after it.
  const step = failure?.exact ? (run.steps.find((s) => s.key === failure.step)?.label ?? failure.step) : null

  const retry = async () => {
    if (sending.current) return
    sending.current = true
    setBusy(true)
    setUnconfirmed(false)
    key.current ??= globalThis.crypto.randomUUID()
    try {
      const next = await answered(client.retryRun(run.id, key.current))
      sending.current = false
      if (mounted.current) onStarted(next)
    } catch (error) {
      if (!mounted.current) return void (sending.current = false)
      const gone = refusal(error)
      const code = error instanceof RunError && error.status === 409 ? REFUSED.find((c) => c === error.code) : undefined
      if (gone) {
        sending.current = false
        onGone(gone)
      } else if (code) {
        await onRefused(code)
        sending.current = false
      } else {
        sending.current = false
        setUnconfirmed(true)
        onUnconfirmed()
        setBusy(false)
      }
    }
  }

  return (
    <>
      <DialogHeader>
        <DialogTitle>{t("runs.retry.title")}</DialogTitle>
        <DialogDescription>{step === null ? t("runs.retry.atHidden") : t("runs.retry.at", { step })}</DialogDescription>
      </DialogHeader>
      <p className="text-sm text-muted-foreground">{t("runs.retry.changed", { number: run.record.number, named: step === null ? "no" : "yes" })}</p>
      {workflow.current_version > workflow.version ? (
        <div className="flex gap-3 rounded-xl border border-nava-warning-border bg-nava-warning-subtle p-3 text-sm">
          <TriangleAlertIcon aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-nava-warning" />
          <p>{t("runs.retry.version", { current: workflow.current_version, version: workflow.version })}</p>
        </div>
      ) : null}
      {unconfirmed ? (
        <div role="alert" className="flex gap-3 rounded-xl border border-nava-danger/40 bg-nava-danger-subtle p-3 text-sm">
          <CircleAlertIcon aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-nava-danger" />
          <p>{t("runs.retry.unconfirmed")}</p>
        </div>
      ) : null}
      <DialogFooter>
        <DialogClose disabled={busy} render={<Button ref={cancel} variant="outline" className="h-11" />}>{t("runs.retry.cancel")}</DialogClose>
        {/* aria-disabled, not disabled: keyboard focus stays on the button while it sends. */}
        <Button
          className="h-11 aria-disabled:cursor-not-allowed"
          aria-disabled={busy}
          aria-busy={busy}
          onClick={(event) => {
            event.currentTarget.focus() // WebKit does not focus a button on click.
            void retry()
          }}
        >
          {busy ? (
            <>
              <Loader2Icon aria-hidden="true" className="size-4 motion-safe:animate-spin" />
              {t("runs.retry.sending")}
            </>
          ) : unconfirmed ? (
            t("runs.tryAgain")
          ) : (
            t("runs.retry.confirm")
          )}
        </Button>
      </DialogFooter>
    </>
  )
}
