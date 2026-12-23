import * as React from "react"
import { Button } from "@nava/ui"
import { AlertCircleIcon, CheckIcon, CopyIcon } from "lucide-react"

import { useT } from "~/i18n/i18n"

type Result = "copied" | "failed" | "unavailable" | null

/**
 * Copies a value to the clipboard. "Copied" is announced only after the write has succeeded; a refusal or a missing
 * clipboard says so. `label` is the button's accessible name. With `text`, the button shows its words (the request key's "Copy").
 */
export function CopyButton({ value, label, text, variant = "ghost" }: { value: string; label: string; text?: string; variant?: "ghost" | "outline" }) {
  const t = useT()
  const [result, setResult] = React.useState<Result>(null)
  const timer = React.useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const seq = React.useRef(0)
  React.useEffect(
    () => () => {
      seq.current++
      clearTimeout(timer.current)
    },
    [],
  )
  const copy = async () => {
    clearTimeout(timer.current)
    const mine = ++seq.current
    setResult(null)
    let next: Result
    if (!navigator.clipboard?.writeText) {
      next = "unavailable"
      await Promise.resolve()
    } else {
      try {
        await navigator.clipboard.writeText(value)
        next = "copied"
      } catch {
        next = "failed"
      }
    }
    if (mine !== seq.current) return
    setResult(next)
    timer.current = setTimeout(() => setResult(null), next === "copied" ? 2000 : 4000)
  }
  const Icon = result === "copied" ? CheckIcon : result ? AlertCircleIcon : CopyIcon
  return (
    <span className="inline-flex items-center gap-1 align-middle font-normal">
      <Button type="button" variant={variant} size={text ? "default" : "icon-xs"} aria-label={label} title={label} onClick={() => void copy()}>
        <Icon className="size-4" aria-hidden="true" />
        {text ? <span>{text}</span> : null}
      </Button>
      <span role="status" aria-live="polite" className={result === null ? "sr-only" : "text-xs text-[var(--nava-color-text-2)]"}>
        {result ? t(`copy.${result}`) : null}
      </span>
    </span>
  )
}
