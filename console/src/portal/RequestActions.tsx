// The actions a requester may take on one request (TICK-1412, ADR-007-A2 A2-6): exactly what
// GET …/transitions lists, never computed here. Labels come from the tenant and render as text (SEC-S3).
import * as React from "react"
import { useMutation } from "@tanstack/react-query"
import { NavaProblem, type NavaClient } from "@nava/sdk"
import { Button, Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, Textarea } from "@nava/ui"

import { useApi } from "~/api/context"
import { useT } from "~/i18n/i18n"

export type Transition = Awaited<ReturnType<NavaClient["records"]["transitions"]["list"]>>[number]

interface Props {
  type: string
  id: string
  number: string
  /** The record version last read: it goes in `If-Match`. */
  version: number
  transitions: Transition[]
  onStart: () => void
  onDone: () => void
  onRefused: (status: 403 | 412) => void
  onGone: () => void
}

export function RequestActions({ type, id, number, version, transitions, onStart, onDone, onRefused, onGone }: Props) {
  const [chosen, setChosen] = React.useState<Transition | null>(null)
  const trigger = React.useRef<HTMLElement | null>(null)
  const [busy, setBusy] = React.useState(false)
  return (
    <>
      {transitions.length > 0 ? (
        <div className="flex flex-wrap gap-2" data-testid="request-actions">
          {transitions.map((tr) => (
            <Button
              key={tr.to}
              variant="outline"
              onClick={(e) => {
                trigger.current = e.currentTarget
                onStart()
                setChosen(tr)
              }}
            >
              {tr.label}
            </Button>
          ))}
        </div>
      ) : null}
      <Dialog
        open={chosen !== null}
        onOpenChange={(open) => {
          if (!open && !busy) setChosen(null)
        }}
      >
        {chosen ? (
          <ActionDialog
            type={type}
            id={id}
            number={number}
            version={version}
            transition={chosen}
            returnFocus={trigger}
            onBusy={setBusy}
            onClose={() => setChosen(null)}
            onDone={onDone}
            onRefused={onRefused}
            onGone={onGone}
          />
        ) : null}
      </Dialog>
    </>
  )
}

const COMMENT_MAX = 65536

function ActionDialog({
  type,
  id,
  number,
  version,
  transition,
  returnFocus,
  onBusy,
  onClose,
  onDone,
  onRefused,
  onGone,
}: {
  type: string
  id: string
  number: string
  version: number
  transition: Transition
  returnFocus: React.RefObject<HTMLElement | null>
  onBusy: (busy: boolean) => void
  onClose: () => void
  onDone: () => void
  onRefused: (status: 403 | 412) => void
  onGone: () => void
}) {
  const t = useT()
  const api = useApi()
  // The state picks the dialog, never the label: tenants rename and translate labels.
  const cancels = transition.to === "cancelled"
  const [comment, setComment] = React.useState("")
  const [failed, setFailed] = React.useState(false)
  const inFlight = React.useRef(false)
  // One submission: its Idempotency-Key and the version it was made against. Both are kept for a
  // retry after a 5xx or no answer, and renewed after any other answer or an edit.
  const submission = React.useRef<{ key: string; version: number } | null>(null)
  const safe = React.useRef<HTMLButtonElement>(null)
  const box = React.useRef<HTMLTextAreaElement>(null)

  const take = useMutation({
    mutationFn: () => {
      submission.current ??= { key: globalThis.crypto.randomUUID(), version }
      return api.records.transitions.take(type, id, transition.to, {
        version: submission.current.version,
        idempotencyKey: submission.current.key,
        ...(!cancels && comment.trim() !== "" ? { comment } : {}),
      })
    },
    onSuccess: () => {
      onClose()
      onDone()
    },
    onError: (error) => {
      const status = error instanceof NavaProblem ? error.status : undefined
      if (status !== undefined && status < 500) submission.current = null
      if (status === 401) return // the query client's sign-in handling
      if (status === 403 || status === 412) {
        onClose()
        onRefused(status)
      } else if (status === 404) {
        onClose()
        onGone()
      } else setFailed(true)
    },
    onSettled: () => {
      inFlight.current = false
      onBusy(false)
    },
  })

  const tooLong = comment.length > COMMENT_MAX
  return (
    <DialogContent className={cancels ? "sm:max-w-md" : "sm:max-w-lg"} initialFocus={() => (cancels ? safe.current : box.current)} finalFocus={() => returnFocus.current}>
      <form
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (inFlight.current || tooLong) return
          inFlight.current = true
          onBusy(true)
          setFailed(false)
          take.mutate()
        }}
      >
        <DialogHeader>
          <DialogTitle className="pr-8 break-words">
            {cancels ? t("portal.request.actions.cancel.title", { number }) : t("portal.request.actions.title", { action: transition.label, number })}
          </DialogTitle>
          {cancels ? (
            <DialogDescription>{t("portal.request.actions.cancel.body")}</DialogDescription>
          ) : transition.to === "in_progress" ? (
            <DialogDescription>{t("portal.request.actions.backToProgress")}</DialogDescription>
          ) : null}
        </DialogHeader>
        {cancels ? null : (
          <div className="flex flex-col gap-1.5">
            <label htmlFor="transition-comment" className="text-sm font-medium">
              {t("portal.request.actions.comment")}
            </label>
            <Textarea
              ref={box}
              id="transition-comment"
              rows={4}
              value={comment}
              placeholder={t("portal.request.actions.comment.placeholder")}
              readOnly={take.isPending}
              aria-invalid={tooLong || undefined}
              aria-describedby={tooLong ? "transition-comment-hint transition-comment-error" : "transition-comment-hint"}
              onChange={(e) => {
                setComment(e.target.value)
                submission.current = null
                setFailed(false)
              }}
            />
            <p id="transition-comment-hint" className="text-xs text-muted-foreground">
              {t("portal.request.actions.comment.hint")}
            </p>
            {tooLong ? <p id="transition-comment-error" className="text-sm text-destructive">{t("portal.request.comments.tooLong")}</p> : null}
          </div>
        )}
        {failed ? (
          <p role="alert" className="text-sm text-destructive">
            {t("portal.request.actions.failed")}
          </p>
        ) : null}
        <DialogFooter>
          <Button ref={safe} type="button" variant="outline" disabled={take.isPending} onClick={onClose}>
            {cancels ? t("portal.request.actions.keep") : t("portal.request.actions.dismissDialog")}
          </Button>
          <Button type="submit" disabled={take.isPending || tooLong} className={cancels ? "bg-destructive text-nava-text-inv hover:bg-destructive/90" : undefined}>
            {transition.label}
          </Button>
        </DialogFooter>
      </form>
    </DialogContent>
  )
}
