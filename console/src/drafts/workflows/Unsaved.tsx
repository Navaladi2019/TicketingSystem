// What the builder shows while leaving would lose something: the question before leaving (Stitch "Leave with unsaved
// changes" cd2825e040b1499f96fcf03ad331feed), and the page that replaces the builder in a window narrower than 1024px
// (Stitch "Window too narrow, unsaved changes" 4015d8e1b0c943f087499989ae31d096).
import * as React from "react"
import { Button, Dialog, DialogClose, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@nava/ui"
import { ChevronLeftIcon, TriangleAlertIcon } from "lucide-react"

import type { DraftTranslate } from "../i18n"

export function LeaveDialog({ t, onStay, onLeave }: { t: DraftTranslate; onStay(): void; onLeave(): void }) {
  const stay = React.useRef<HTMLButtonElement>(null)
  return (
    <Dialog open onOpenChange={(open) => !open && onStay()}>
      <DialogContent showCloseButton={false} className="sm:max-w-md" initialFocus={() => stay.current}>
        <DialogHeader>
          <DialogTitle>{t("drafts.wf.leave.title")}</DialogTitle>
          <DialogDescription>{t("drafts.wf.leave.text")}</DialogDescription>
        </DialogHeader>
        <DialogFooter className="flex-col">
          <DialogClose render={<Button ref={stay} variant="outline" className="h-11" />}>{t("drafts.wf.leave.stay")}</DialogClose>
          <Button className="h-11 bg-destructive text-nava-text-inv hover:bg-destructive/90" onClick={onLeave}>
            {t("drafts.wf.leave.go")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function NarrowPage({ t, name, status, detail, onList, onRetry }: {
  t: DraftTranslate
  name: string
  /** The save status under the name; none when everything is saved. */
  status: string | undefined
  /** What the person stands to lose; none while a publish is still on its way. */
  detail: string | undefined
  onList(): void
  onRetry: (() => void) | undefined
}) {
  return (
    <div className="grid content-start gap-4 p-4">
      <button type="button" className="flex min-h-11 items-center gap-1 justify-self-start text-sm text-primary hover:underline" onClick={onList}>
        <ChevronLeftIcon aria-hidden="true" className="size-4" />
        {t("drafts.wf.title")}
      </button>
      <h1 className="text-xl font-semibold break-words">{name}</h1>
      <p role="status" className="flex items-center gap-1 text-sm text-nava-warning">
        {status ? (
          <>
            <TriangleAlertIcon aria-hidden="true" className="size-4" />
            {status}
          </>
        ) : null}
      </p>
      <div className="grid gap-3 rounded-lg border bg-card p-5">
        <h2 className="text-base font-semibold">{t("drafts.wf.narrow.title")}</h2>
        <p className="text-sm text-muted-foreground">{t("drafts.wf.narrow.text")}</p>
        {detail ? <p className="text-sm text-muted-foreground">{detail}</p> : null}
        {onRetry ? (
          <Button className="h-11" onClick={onRetry}>
            {t("drafts.wf.narrow.retry")}
          </Button>
        ) : null}
      </div>
    </div>
  )
}
