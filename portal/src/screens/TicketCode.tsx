// Enter ticket code and Claim a ticket (ADR-017 D12). The code is read from its field, sent in a body and dropped:
// it never goes in an address, browser storage or the query cache, which is why neither screen uses a mutation.
import * as React from "react"
import { useQueryClient } from "@tanstack/react-query"
import { NavaProblem, type ClaimedTicket, type PortalConfig } from "@nava/sdk"
import { Input, Label } from "@nava/ui"

import type { Who } from "../App"
import { useServices } from "../context"
import { useKey } from "../data"
import { t, type MessageId } from "../i18n"
import { withProof } from "../proof"
import { Link, paths } from "../router"
import { BackLink, BusyButton, CARD, ErrorBox, ErrorText, Title, useLeft } from "../ui"
import { Card, NOTICE_ID } from "./SignedOut"

const complete = (code: string) => code.replace(/[\s-]/g, "").length === 12
const statusOf = (e: unknown) => (e instanceof NavaProblem ? e.status : 0)

type Refusal = "incomplete" | "wrong" | "gone" | "notFound" | "tooMany" | "unavailable"
const MESSAGE: Record<Refusal, MessageId> = {
  incomplete: "ticketCode.incomplete",
  wrong: "ticketCode.wrong",
  gone: "ticketCode.gone",
  notFound: "claim.notFound",
  tooMany: "ticketCode.tooMany",
  unavailable: "ticketCode.unavailable",
}
const ofField = (r: Refusal | undefined) => r === "incomplete" || r === "wrong" || r === "gone" || r === "notFound"

/** The one field: one input, so pasting works, and what was typed isn't rewritten. */
const CodeField = React.forwardRef<HTMLInputElement, { code: string; busy: boolean; refusal: Refusal | undefined; onChange: (code: string) => void; notice?: string | undefined }>(function CodeField({ code, busy, refusal, onChange, notice }, ref) {
  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor="ticket-code">{t("ticketCode.label")}</Label>
      <p id="ticket-code-hint" className="text-sm text-pretty text-muted-foreground">
        {t("ticketCode.hint")}
      </p>
      <Input
        ref={ref}
        id="ticket-code"
        autoComplete="off"
        autoCapitalize="characters"
        spellCheck={false}
        className="tracking-widest uppercase"
        value={code}
        readOnly={busy}
        aria-invalid={ofField(refusal) || undefined}
        aria-describedby={[ofField(refusal) ? "ticket-code-error" : "", "ticket-code-hint", notice ?? ""].join(" ").trim()}
        onChange={(e) => onChange(e.target.value)}
      />
      {ofField(refusal) ? <ErrorText id="ticket-code-error">{t(MESSAGE[refusal!])}</ErrorText> : null}
    </div>
  )
})

/** The state the two screens share: one request at a time, and where focus goes when it is refused. */
function useCodeForm(first?: Refusal) {
  const [code, setCode] = React.useState("")
  const [busy, setBusy] = React.useState(false)
  const [refusal, setRefusal] = React.useState<Refusal | undefined>(first)
  const field = React.useRef<HTMLInputElement>(null)
  const button = React.useRef<HTMLDivElement>(null)
  const inFlight = React.useRef(false)
  React.useEffect(() => field.current?.focus(), [])
  React.useEffect(() => {
    if (ofField(refusal)) field.current?.focus()
    else if (refusal) button.current?.querySelector("button")?.focus()
  }, [refusal])

  /** `send` answers why it was refused, or nothing once this screen is done with. */
  async function submit(e: React.FormEvent, send: (code: string) => Promise<Refusal | undefined>) {
    e.preventDefault()
    if (inFlight.current) return
    if (!complete(code)) {
      setRefusal("incomplete")
      field.current?.focus()
      return
    }
    inFlight.current = true
    setBusy(true)
    setRefusal(undefined)
    const refused = await send(code.trim())
    inFlight.current = false
    setBusy(false)
    setRefusal(refused)
  }

  const edit = (value: string) => {
    setCode(value)
    setRefusal(undefined)
  }
  return { code, busy, refusal, field, button, edit, submit }
}

export function EnterTicketCode({ config, ended, who, gone = false }: { config: PortalConfig; ended: boolean; who: Who; gone?: boolean }) {
  const { api, portal, solve, starts } = useServices()
  const left = useLeft()
  const queryClient = useQueryClient()
  // The notice is for the arrival: a new try replaces the session it speaks of.
  const [notice] = React.useState(ended)
  const form = useCodeForm(gone ? "gone" : undefined)

  async function open(code: string): Promise<Refusal | undefined> {
    await starts.settled()
    if (left.current) return undefined
    try {
      await withProof(portal, solve, (proof) => portal.lookUpGuest({ code, ...proof }))
    } catch (failure) {
      const status = statusOf(failure)
      // Guests were turned off: reading the settings again leaves this screen.
      if (status === 404) await queryClient.invalidateQueries({ queryKey: ["portal-config"] })
      return status === 401 ? "wrong" : status === 429 ? "tooMany" : "unavailable"
    }
    // The cookie is now the guest's: whatever was read for the person before goes.
    who.forget()
    try {
      const me = await api.me.get()
      if (!me.guest_ticket) return "gone"
      await api.records.get(me.guest_ticket.entity_type, me.guest_ticket.id)
      who.guestIn(me)
    } catch (failure) {
      return statusOf(failure) === 401 ? "gone" : "unavailable"
    }
  }

  return (
    <Card config={config} notice={notice ? "guest-ended" : undefined} title={t("ticketCode.title")}>
      <p className="mt-2 text-pretty text-muted-foreground">{t("ticketCode.body")}</p>
      <form noValidate className="mt-6 flex flex-col gap-4" onSubmit={(e) => void form.submit(e, open)}>
        {form.refusal && !ofField(form.refusal) ? <ErrorBox>{t(MESSAGE[form.refusal])}</ErrorBox> : null}
        <CodeField ref={form.field} code={form.code} busy={form.busy} refusal={form.refusal} onChange={form.edit} notice={notice ? NOTICE_ID : undefined} />
        <div ref={form.button} className="contents">
          <BusyButton type="submit" className="w-full" busy={form.busy} busyText={t("ticketCode.checking")}>
            {t("ticketCode.open")}
          </BusyButton>
        </div>
        <p role="status" className={form.busy ? "text-center text-sm text-muted-foreground" : "sr-only"}>
          {form.busy ? (
            <>
              <span className="sr-only">{t("ticketCode.checking")} </span>
              {t("ticketCode.wait")}
            </>
          ) : null}
        </p>
      </form>
      <p className="mt-4 text-sm text-pretty text-muted-foreground">{t("ticketCode.lost")}</p>
      <Link to={paths.tickets()} className="mt-2 inline-flex min-h-11 items-center text-nava-accent-text underline">
        {t("guest.signIn")}
      </Link>
    </Card>
  )
}

export function ClaimPage({ onRefused }: { onRefused: (ended: boolean) => void }) {
  const { api } = useServices()
  const key = useKey()
  const queryClient = useQueryClient()
  const form = useCodeForm()
  const [moved, setMoved] = React.useState<ClaimedTicket>()
  // One key per code, kept across a retry.
  const idempotency = React.useRef<string | null>(null)

  async function claim(code: string): Promise<Refusal | undefined> {
    try {
      setMoved(await api.guestTickets.claim(code, { idempotencyKey: (idempotency.current ??= globalThis.crypto.randomUUID()) }))
      void queryClient.invalidateQueries({ queryKey: ["tickets", ...key] })
    } catch (failure) {
      const status = statusOf(failure)
      if (status === 401 || status === 403) {
        onRefused(status === 401)
        return undefined
      }
      return status === 404 ? "notFound" : status === 429 ? "tooMany" : "unavailable"
    }
  }

  if (moved) {
    return (
      // Keyed: a new heading, so focus moves to it.
      <div key="moved" className="flex max-w-xl flex-col items-start">
        <BackLink />
        <Title className="mt-2" describedBy="moved">
          {t("claim.moved.title")}
        </Title>
        <p id="moved" className="mt-2 text-pretty text-muted-foreground">
          {t("claim.moved.body", { number: moved.number })}
        </p>
        <Link to={paths.ticket(moved.entity_type, moved.id)} className="mt-6 inline-flex min-h-11 items-center justify-center rounded-lg bg-primary px-5 text-sm font-medium text-primary-foreground outline-none hover:bg-nava-accent-hover focus-visible:ring-3 focus-visible:ring-ring/50">
          {t("claim.moved.open")}
        </Link>
      </div>
    )
  }
  return (
    <div className="flex max-w-xl flex-col gap-6">
      <div>
        <BackLink />
        <Title>{t("claim.title")}</Title>
        <p className="mt-2 text-pretty text-muted-foreground">{t("claim.body")}</p>
      </div>
      <form noValidate className="flex flex-col items-start gap-4" onSubmit={(e) => void form.submit(e, claim)}>
        {form.refusal && !ofField(form.refusal) ? <ErrorBox className="self-stretch">{t(MESSAGE[form.refusal])}</ErrorBox> : null}
        <div className="self-stretch">
          <CodeField
            ref={form.field}
            code={form.code}
            busy={form.busy}
            refusal={form.refusal}
            onChange={(value) => {
              idempotency.current = null
              form.edit(value)
            }}
          />
        </div>
        <div ref={form.button} className="contents">
          <BusyButton type="submit" className="px-5" busy={form.busy} busyText={t("claim.moving")}>
            {t("claim.submit")}
          </BusyButton>
        </div>
        <p role="status" className="sr-only">
          {form.busy ? t("claim.moving.status") : ""}
        </p>
      </form>
    </div>
  )
}
