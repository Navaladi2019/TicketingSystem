import * as React from "react"
import { Button } from "@nava/ui"
import { AlertCircleIcon, CheckIcon, CopyIcon } from "lucide-react"

import { useT } from "~/i18n/i18n"

type Result = "copied" | "failed" | "unavailable" | null

/**
 * Copies a person's full id (the explainer takes it). Stitch "Shared / Copy id button / States".
 * "Copied" is said only once the clipboard write has succeeded; a refusal or a missing clipboard says so instead.
 */
export function CopyIdButton({ id, name, surface = "default" }: { id: string; name: string; surface?: "default" | "warning" }) {
  const t = useT()
  const [result, setResult] = React.useState<Result>(null)
  const timer = React.useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  // Bumped by each click and on unmount: a write that finishes after either is ignored.
  const seq = React.useRef(0)
  React.useEffect(
    () => () => {
      seq.current++
      clearTimeout(timer.current)
    },
    [],
  )
  const label = t("ui.copyId.label", { name })
  const copy = async () => {
    clearTimeout(timer.current)
    const mine = ++seq.current
    // Emptied first, so a second copy is announced again.
    setResult(null)
    let next: Result
    if (!navigator.clipboard?.writeText) {
      next = "unavailable"
      await Promise.resolve() // a separate render from the empty one above, so a repeat is announced again
    } else {
      try {
        await navigator.clipboard.writeText(id)
        next = "copied"
      } catch {
        next = "failed"
      }
    }
    if (mine !== seq.current) return
    setResult(next)
    timer.current = setTimeout(() => setResult(null), next === "copied" ? 2000 : 4000)
  }
  const tone =
    result === "copied"
      ? "bg-[var(--nava-color-success-subtle)] text-[var(--nava-color-success)]"
      : result
        ? "bg-[var(--nava-color-danger-subtle)] text-[var(--nava-color-danger)]"
        : surface === "warning"
          ? "text-[var(--nava-color-warning)] hover:bg-black/5"
          : "text-[var(--nava-color-text-3)] hover:border-[var(--nava-color-border)] hover:bg-[var(--nava-color-surface-sunken)] hover:text-[var(--nava-color-text)]"
  const Icon = result === "copied" ? CheckIcon : result ? AlertCircleIcon : CopyIcon
  return (
    <span className="inline-flex items-center gap-1 align-middle font-normal">
      <Button
        type="button"
        variant="ghost"
        size="icon-xs"
        className={`relative size-6 after:absolute after:-inset-2.5 after:content-[''] motion-reduce:transition-none ${tone}`}
        aria-label={label}
        title={label}
        onClick={() => void copy()}
      >
        <Icon className="size-3.5" aria-hidden="true" />
      </Button>
      <span
        role="status"
        aria-live="polite"
        // The region is always there (a live region must exist before its text); the pill only when there is text.
        className={
          result === null
            ? undefined
            : result === "copied"
              ? "rounded-full border border-[var(--nava-color-success)]/30 bg-[var(--nava-color-success-subtle)] px-2 text-xs text-[var(--nava-color-success)]"
              : "rounded-full bg-[var(--nava-color-danger-subtle)] px-2 text-xs text-[var(--nava-color-danger)]"
        }
      >
        {result ? t(`ui.copyId.${result}`) : null}
      </span>
    </span>
  )
}

/** Stands in for `{name}` while a sentence is translated, so the actor can be drawn (with its button) where the sentence puts it. */
export const ACTOR = "\u0000actor\u0000"

/**
 * A translated sentence written with `name: ACTOR`: the first actor is the name plus its Copy id button (none without
 * an `id`, as for the system); any later one is the name alone.
 */
export function ActorSentence({ text, name, id }: { text: string; name: string; id: string | undefined }) {
  const parts = text.split(ACTOR)
  return (
    <>
      {parts.map((part, i) => (
        <React.Fragment key={i}>
          {i > 0 ? (
            <>
              <span>{name}</span>
              {i === 1 && id ? <CopyIdButton id={id} name={name} /> : null}
            </>
          ) : null}
          {part}
        </React.Fragment>
      ))}
    </>
  )
}
