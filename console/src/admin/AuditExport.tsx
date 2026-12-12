import * as React from "react"
import { useMutation } from "@tanstack/react-query"
import { NavaProblem } from "@nava/sdk"
import { Button, Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@nava/ui"

import { useApi } from "~/api/context"
import { useT } from "~/i18n/i18n"
import { checkRange, EXPORT_MAX_DAYS, exportFilename, isoDay, rangeQuery } from "./audit"
import { inputClass } from "./common"

type Format = "jsonl" | "csv"
type Preset = "7" | "31" | "custom"

/** Saves a Blob through a temporary object URL. The link is a `blob:` URL: the API's address, and so a token, is never in one. */
function saveBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const a = document.createElement("a")
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 10_000)
}

/** Export (31-day cap): the SDK fetches the stream into a Blob; progress shows the bytes so far; 409 reads "already running". */
export function ExportDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const t = useT()
  const api = useApi()
  const today = React.useMemo(() => new Date(), [])
  const [preset, setPreset] = React.useState<Preset>("7")
  const [from, setFrom] = React.useState(() => isoDay(new Date(today.getTime() - 6 * 86_400_000)))
  const [to, setTo] = React.useState(() => isoDay(today))
  const [guide, setGuide] = React.useState(false)
  const pick = (p: Preset) => {
    setPreset(p)
    if (p === "custom") return
    setFrom(isoDay(new Date(today.getTime() - (Number(p) - 1) * 86_400_000)))
    setTo(isoDay(today))
  }
  const typed = (set: (v: string) => void) => (e: React.ChangeEvent<HTMLInputElement>) => {
    setPreset("custom")
    set(e.target.value)
  }
  const [format, setFormat] = React.useState<Format>("jsonl")
  const [verifiable, setVerifiable] = React.useState(true)
  const [bytes, setBytes] = React.useState(0)
  const abort = React.useRef<AbortController | null>(null)
  const problem = checkRange(from, to)

  const run = useMutation<void, unknown, void>({
    mutationFn: async () => {
      setBytes(0)
      abort.current = new AbortController()
      const { blob } = await api.audit.export({ ...rangeQuery(from, to), format, stubs: verifiable }, { onProgress: setBytes, signal: abort.current.signal })
      saveBlob(blob, exportFilename(from, to, format))
    },
  })
  React.useEffect(() => {
    if (open) run.reset()
  }, [open])
  const close = (next: boolean) => {
    if (!next) abort.current?.abort()
    onOpenChange(next)
  }
  const running = run.isPending
  const already = run.error instanceof NavaProblem && run.error.status === 409
  const problemText = problem === "tooLong" ? t("admin.audit.export.tooLong", { days: EXPORT_MAX_DAYS }) : problem === "order" ? t("admin.audit.export.order") : problem === "missing" ? t("admin.audit.export.missing") : ""

  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("admin.audit.export.title")}</DialogTitle>
          <DialogDescription>{t("admin.audit.export.lead", { days: EXPORT_MAX_DAYS })}</DialogDescription>
        </DialogHeader>
        <div className="flex flex-col gap-4 text-sm">
          <label className="flex flex-col gap-1">
            {t("admin.audit.export.range")}
            <select className={inputClass} value={preset} disabled={running} onChange={(e) => pick(e.target.value as Preset)}>
              <option value="7">{t("admin.audit.export.last7")}</option>
              <option value="31">{t("admin.audit.export.last31")}</option>
              <option value="custom">{t("admin.audit.export.custom")}</option>
            </select>
          </label>
          <div className="flex flex-wrap gap-3">
            <label className="flex flex-col gap-1">
              {t("admin.audit.export.from")}
              <input type="text" inputMode="numeric" placeholder={t("admin.audit.export.dateHint")} className={inputClass} value={from} aria-invalid={problem !== null} disabled={running} onChange={typed(setFrom)} />
            </label>
            <label className="flex flex-col gap-1">
              {t("admin.audit.export.to")}
              <input type="text" inputMode="numeric" placeholder={t("admin.audit.export.dateHint")} className={inputClass} value={to} aria-invalid={problem !== null} disabled={running} onChange={typed(setTo)} />
            </label>
          </div>
          <p aria-live="polite" data-testid="export-range-error" className="text-destructive">
            {problemText}
          </p>
          <fieldset className="flex flex-col gap-2" disabled={running}>
            <legend className="mb-1 font-medium">{t("admin.audit.export.format")}</legend>
            <label className="flex items-center gap-2">
              <input type="radio" name="export-format" checked={format === "jsonl"} onChange={() => setFormat("jsonl")} />
              {t("admin.audit.export.jsonl")}
            </label>
            <label className="flex items-center gap-2">
              <input type="radio" name="export-format" checked={format === "csv"} onChange={() => setFormat("csv")} />
              {t("admin.audit.export.csv")}
            </label>
          </fieldset>
          <label className="flex items-center gap-2">
            <input type="checkbox" checked={verifiable} disabled={running} onChange={(e) => setVerifiable(e.target.checked)} />
            {t("admin.audit.export.verifiable")}
          </label>
          <div>
            <Button type="button" variant="outline" aria-expanded={guide} aria-controls="export-guide" onClick={() => setGuide((g) => !g)}>
              {t("admin.audit.export.guide")}
            </Button>
            {guide ? (
              <p id="export-guide" data-testid="export-guide" className="mt-2 rounded-md border p-3 text-xs">
                {t("admin.audit.export.guideBody")}
              </p>
            ) : null}
          </div>
          <div aria-live="polite" data-testid="export-status">
            {running ? <p data-testid="export-progress">{t("admin.audit.export.downloading", { kb: Math.ceil(bytes / 1024) })}</p> : null}
            {already ? <p data-testid="export-running">{t("admin.audit.export.alreadyRunning")}</p> : null}
            {run.isError && !already ? <p role="alert">{t("admin.audit.export.failed")}</p> : null}
            {run.isSuccess ? <p data-testid="export-done">{t("admin.audit.export.done")}</p> : null}
          </div>
        </div>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={() => close(false)}>
            {t(running ? "admin.audit.export.stop" : "admin.audit.export.close")}
          </Button>
          <Button type="button" disabled={problem !== null || running} onClick={() => run.mutate()}>
            {t("admin.audit.export.download")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
