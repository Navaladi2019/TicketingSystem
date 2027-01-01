// Staff replace a guest's lost ticket code (S72, ADR-017-E1 E1-5, E4-5; Stitch "Console / Ticket / Guest code, …").
// The new code lives in this dialog's state and nowhere else: the call is not a query or a mutation (both keep their
// answer in the query client), and closing the dialog unmounts the state with it.
import * as React from "react"
import { NavaProblem } from "@nava/sdk"
import { Button, Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@nava/ui"
import { Loader2Icon } from "lucide-react"

import { useApi } from "~/api/context"
import { expireSession } from "~/auth/session"
import { useT } from "~/i18n/i18n"

type View =
  /** The confirm dialog. `failed`: the last try did not work, and trying again may. */
  | { at: "confirm"; failed?: boolean }
  /** 403 or 404: trying again can't help. */
  | { at: "cantReplace" }
  | { at: "code"; code: string }
  | { at: "finished" }
  | { at: "notGuest" }
  | { at: "notShown" }

interface Props {
  type: string
  id: string
  number: string
  /** `reread`: the answer said the ticket is not what the page shows, so it is read again. */
  onClose: (reread: boolean) => void
}

const groupsOf = (code: string) => code.match(/.{1,4}/g) ?? []

export function GuestCodeDialog({ open, ...props }: Props & { open: boolean }) {
  // Escape and a click outside close every state but the new code, and none while the call runs.
  const locked = React.useRef(false)
  const close = React.useRef(() => {})
  return (
    <Dialog open={open} onOpenChange={(o) => (o || locked.current ? undefined : close.current())}>
      {open ? <Content {...props} locked={locked} close={close} /> : null}
    </Dialog>
  )
}

function Content({ type, id, number, onClose, locked, close }: Props & { locked: React.MutableRefObject<boolean>; close: React.MutableRefObject<() => void> }) {
  const t = useT()
  const api = useApi()
  const [view, setView] = React.useState<View>({ at: "confirm" })
  const [busy, setBusy] = React.useState(false)
  const [copied, setCopied] = React.useState<boolean | undefined>(undefined)
  // One attempt, one Idempotency-Key: kept while the dialog tries again, new on the next open and on "Replace again".
  const key = React.useRef<string>(undefined)
  const running = React.useRef(false)
  const first = React.useRef<HTMLButtonElement>(null)
  const again = React.useRef<HTMLButtonElement>(null)

  const refused = view.at === "cantReplace"
  const titleId = React.useId()
  const textId = React.useId()
  locked.current = busy || view.at === "code"
  close.current = () => onClose(refused)

  // Confirm opens on Cancel (the dialog's initialFocus), a failure on the button that tries again, every other state
  // on its first button. Nothing moves while the call runs.
  React.useEffect(() => {
    if (view.at === "confirm" && !view.failed) return
    ;(view.at === "confirm" ? again : first).current?.focus()
  }, [view])

  const replace = async () => {
    if (running.current) return
    running.current = true
    setBusy(true)
    // A second failure has the same words: the alert goes now and comes back, so it is read out again.
    setView((v) => (v.at === "confirm" && v.failed ? { at: "confirm" } : v))
    try {
      const { code } = await api.guestTickets.reissueCode(type, id, { idempotencyKey: (key.current ??= globalThis.crypto.randomUUID()) })
      setView({ at: "code", code })
    } catch (e) {
      const status = e instanceof NavaProblem ? e.status : 0
      const problem = e instanceof NavaProblem ? e.code : ""
      if (status === 401) expireSession()
      else if (problem === "guest_ticket_closed") setView({ at: "finished" })
      else if (problem === "not_a_guest_ticket") setView({ at: "notGuest" })
      else if (problem === "code_already_issued") setView({ at: "notShown" })
      else if (status === 403 || status === 404) setView({ at: "cantReplace" })
      else setView({ at: "confirm", failed: true })
    } finally {
      running.current = false
      setBusy(false)
    }
  }
  const replaceAgain = () => {
    key.current = undefined
    void replace()
  }
  const copy = async (text: string) => {
    setCopied(undefined)
    try {
      await navigator.clipboard.writeText(text)
      setCopied(true)
    } catch {
      setCopied(false)
    }
  }

  const title = {
    confirm: "workspace.ticket.guestCode.confirm.title",
    code: "workspace.ticket.guestCode.new.title",
    finished: "workspace.ticket.guestCode.finished.title",
    notGuest: "workspace.ticket.guestCode.notGuest.title",
    notShown: "workspace.ticket.guestCode.notShown.title",
    cantReplace: "workspace.ticket.guestCode.cantReplace.title",
  } as const
  // On a result, focus moves to Close inside a dialog that is already open: the button says what happened.
  const result = view.at !== "confirm" && view.at !== "code"
  const closeButton = (variant: "default" | "outline", label: string) => (
    <Button ref={first} variant={variant} disabled={busy} aria-describedby={result ? `${titleId} ${textId}` : undefined} onClick={() => onClose(refused)}>
      {label}
    </Button>
  )
  // `focusableWhenDisabled`: focus stays on the button that was pressed while its call runs.
  const busyButton = (ref: React.Ref<HTMLButtonElement>, label: string, onClick: () => void) => (
    <Button ref={ref} disabled={busy} focusableWhenDisabled aria-busy={busy || undefined} className="aria-disabled:opacity-50" onClick={onClick}>
      {busy ? <Loader2Icon aria-hidden="true" className="motion-safe:animate-spin" /> : null}
      {label}
    </Button>
  )
  const text = (id: Parameters<typeof t>[0], values?: Record<string, string>) => <p className="text-pretty">{t(id, values)}</p>

  return (
    <DialogContent showCloseButton={false} className="sm:max-w-[32.5rem]" initialFocus={() => first.current} data-testid="guest-code-dialog">
      <DialogHeader>
        <DialogTitle id={titleId} className="tabular-nums">{t(title[view.at], { number })}</DialogTitle>
      </DialogHeader>
      <DialogDescription id={textId} render={<div />} className="flex flex-col gap-4 text-foreground">
        {view.at === "confirm" ? (
          <>
            {view.failed ? (
              <p role="alert" className="rounded-lg border border-destructive bg-nava-danger-subtle p-3 text-destructive">
                {t("workspace.ticket.guestCode.failed")}
              </p>
            ) : null}
            {text("workspace.ticket.guestCode.confirm.stops")}
            {text("workspace.ticket.guestCode.confirm.check")}
          </>
        ) : view.at === "code" ? (
          text("workspace.ticket.guestCode.new.give")
        ) : view.at === "finished" ? (
          <>
            {text("workspace.ticket.guestCode.finished.stopped", { number })}
            {text("workspace.ticket.guestCode.finished.instead")}
          </>
        ) : view.at === "notGuest" ? (
          text("workspace.ticket.guestCode.notGuest.body")
        ) : view.at === "cantReplace" ? (
          text("workspace.ticket.guestCode.cantReplace.body")
        ) : (
          <>
            {text("workspace.ticket.guestCode.notShown.dropped")}
            {text("workspace.ticket.guestCode.notShown.again")}
          </>
        )}
      </DialogDescription>
      {view.at === "code" ? (
        <>
          <div className="flex flex-wrap items-center gap-3">
            <p role="img" aria-label={groupsOf(view.code).map((g) => g.split("").join(" ")).join(", ")} className="grow rounded-lg border bg-muted px-2 py-3 text-center text-xl font-semibold tracking-wider sm:text-2xl whitespace-nowrap tabular-nums select-all">
              {groupsOf(view.code).join("-")}
            </p>
            <Button ref={first} variant="outline" onClick={() => void copy(groupsOf(view.code).join("-"))}>
              {t("workspace.ticket.guestCode.copy")}
            </Button>
          </div>
          <p role="status" className="empty:sr-only">
            {copied === true ? t("workspace.ticket.guestCode.copied") : ""}
          </p>
          {copied === false ? (
            <p role="alert" className="text-destructive">
              {t("workspace.ticket.guestCode.notCopied")}
            </p>
          ) : null}
          <p className="rounded-lg border border-nava-warning-border bg-nava-warning-subtle p-3">{t("workspace.ticket.guestCode.new.once")}</p>
        </>
      ) : null}
      <p role="status" className="sr-only">
        {busy ? t("app.loading") : ""}
      </p>
      <DialogFooter>
        {view.at === "code" ? (
          <Button onClick={() => onClose(false)}>{t("workspace.ticket.guestCode.done")}</Button>
        ) : view.at === "confirm" ? (
          <>
            {closeButton("outline", t("workspace.ticket.guestCode.cancel"))}
            {busyButton(again, t("workspace.ticket.guestCode.replace"), () => void replace())}
          </>
        ) : view.at === "notShown" ? (
          <>
            {closeButton("outline", t("workspace.ticket.guestCode.close"))}
            {busyButton(again, t("workspace.ticket.guestCode.replaceAgain"), replaceAgain)}
          </>
        ) : (
          closeButton("default", t("workspace.ticket.guestCode.close"))
        )}
      </DialogFooter>
    </DialogContent>
  )
}
