// Sign in, Enter code, Waiting for approval and Not available (ADR-017 D10, E1-8, E1-9). The page never learns
// whether an address is known, so nothing here can differ by address.
import * as React from "react"
import { useQueryClient } from "@tanstack/react-query"
import { NavaProblem, type PortalConfig } from "@nava/sdk"
import { Button, Input, Label } from "@nava/ui"

import type { Notice } from "../App"
import { useServices } from "../context"
import { withProof } from "../proof"
import { contactHref, safeLink } from "../format"
import { t } from "../i18n"
import { Link, navigate, paths, startAddress } from "../router"
import { BusyButton, CARD, ErrorBox, ErrorText, OUTLINE_LINK, PRIMARY_LINK, Title, useLeft, useShownAgain } from "../ui"
import { SendingYou } from "./SendingYou"

const LINK = "inline-flex min-h-11 items-center text-nava-accent-text underline"

export function NotAvailable() {
  return (
    <main className="mx-auto w-full max-w-md px-4 pt-8 pb-12 sm:pt-24">
      <section className={`${CARD} p-5 sm:p-8`}>
        <Title>{t("unavailable.title")}</Title>
        <p className="mt-2 text-muted-foreground">{t("unavailable.body")}</p>
      </section>
    </main>
  )
}

export const NOTICE_ID = "session-notice"

export function Card({ config, notice, title, describedBy, children }: { config: PortalConfig; notice?: Notice; title: string; describedBy?: string; children: React.ReactNode }) {
  const contact = config.support_contact
  const href = contactHref(contact)
  const terms = safeLink(config.terms_url)
  const privacy = safeLink(config.privacy_url)
  return (
    <main className="mx-auto w-full max-w-md px-4 pt-8 pb-12 sm:pt-24">
      {config.banner ? <p className="mb-4 rounded-lg border border-nava-warning-border bg-nava-warning-subtle p-4 text-sm break-words">{config.banner}</p> : null}
      <section className={`${CARD} p-5 sm:p-8`}>
        {notice ? (
          <p id={NOTICE_ID} role="status" className="mb-6 rounded-lg border border-primary bg-accent p-4 text-sm">
            {t(notice === "guest-ended" ? "ticketCode.ended" : "signin.ended")}
          </p>
        ) : null}
        <p className="text-sm font-semibold break-words text-muted-foreground">{config.tenant_name}</p>
        <Title className="mt-1 text-balance" describedBy={describedBy}>
          {title}
        </Title>
        {children}
      </section>
      <div className="mt-6 text-center text-sm break-words text-muted-foreground">
        {contact ? (
          <p>
            {t("footer.help")}{" "}
            {href ? (
              <a className={LINK} href={href}>
                {contact}
              </a>
            ) : (
              contact
            )}
          </p>
        ) : null}
        {terms || privacy ? (
          <p className="flex justify-center gap-4">
            {terms ? (
              <a className={LINK} href={terms}>
                {t("footer.terms")}
              </a>
            ) : null}
            {privacy ? (
              <a className={LINK} href={privacy}>
                {t("footer.privacy")}
              </a>
            ) : null}
          </p>
        ) : null}
      </div>
    </main>
  )
}

type Step = { name: "email"; notice: Notice } | { name: "code" } | { name: "pending" }

export function SignedOut({ config, notice, onSignedIn, onRaiseAsGuest }: { config: PortalConfig; notice: Notice; onSignedIn: () => void; onRaiseAsGuest?: () => void }) {
  const [step, setStep] = React.useState<Step>({ name: "email", notice })
  const [email, setEmail] = React.useState("")
  if (step.name === "code") return <EnterCode config={config} email={email} onChange={() => setStep({ name: "email", notice: undefined })} onPending={() => setStep({ name: "pending" })} onSignedIn={onSignedIn} />
  if (step.name === "pending") {
    return (
      <Card config={config} title={t("pending.title")}>
        <p className="mt-2">{t("pending.body", { tenant: config.tenant_name || t("tenant.fallback") })}</p>
        <p className="mt-4 text-muted-foreground">{t("pending.later")}</p>
      </Card>
    )
  }
  // A company's consent page that fell back to here has no guest buttons: it passes no `onRaiseAsGuest`.
  const raise = config.guest ? onRaiseAsGuest : undefined
  if (raise && !config.emailed_code && !config.company_sign_in) {
    return (
      <Card config={config} notice={step.notice} title={t("guest.only.title")}>
        <p className="mt-2 text-pretty text-muted-foreground">{t("guest.only.body")}</p>
        <div className="mt-6 flex flex-col gap-3">
          <RaiseAsGuest className={PRIMARY_LINK} label={t("guest.raise")} onRaise={raise} />
          <Link to={paths.guestOpen()} className={OUTLINE_LINK}>
            {t("guest.haveCode")}
          </Link>
        </div>
      </Card>
    )
  }
  return <SignIn config={config} notice={step.notice} email={email} onEmail={setEmail} onSent={() => setStep({ name: "code" })} onRaiseAsGuest={raise} />
}

/** The button that starts a guest: only a press does, never the address it leads to. */
function RaiseAsGuest({ className, label, onRaise }: { className: string; label: string; onRaise: () => void }) {
  return (
    <a
      href={paths.guestTicket()}
      className={className}
      onClick={(e) => {
        if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
        e.preventDefault()
        onRaise()
        navigate(paths.guestTicket())
      }}
    >
      {label}
    </a>
  )
}

const EMAIL = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

function SignIn({ config, notice, email, onEmail, onSent, onRaiseAsGuest }: { config: PortalConfig; notice: Notice; email: string; onEmail: (v: string) => void; onSent: () => void; onRaiseAsGuest: (() => void) | undefined }) {
  const { portal, solve, leave, starts } = useServices()
  const left = useLeft()
  const queryClient = useQueryClient()
  const [busy, setBusy] = React.useState(false)
  const [error, setError] = React.useState<"invalid" | "later" | "unusable">()
  const [sending, setSending] = React.useState(false)
  const submitButton = React.useRef<HTMLDivElement>(null)
  const emailed = config.emailed_code
  const consent = config.consent.text
  useShownAgain(() => {
    inFlight.current = false
    setSending(false)
    setBusy(false)
  })
  const field = React.useRef<HTMLInputElement>(null)
  const inFlight = React.useRef(false)

  async function send(address: string) {
    return withProof(portal, solve, (proof) => portal.requestCode({ email: address, ...proof }))
  }

  /** To the company's page. With a consent text the answer is our consent page, so nothing is said first. */
  async function goToCompany(url: string) {
    if (!consent) setSending(true)
    await starts.settled()
    if (!left.current) leave(url, false)
  }

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    if (inFlight.current) return
    const address = email.trim()
    if (!EMAIL.test(address)) {
      setError("invalid")
      field.current?.focus()
      return
    }
    inFlight.current = true
    setBusy(true)
    setError(undefined)
    try {
      const company = await send(address)
      // The browser is leaving: the form stays busy.
      if (company) return await goToCompany(startAddress(company.connection))
      if (emailed) onSent()
      else setError("unusable")
    } catch (failure) {
      if (failure instanceof NavaProblem && failure.status === 404) await queryClient.invalidateQueries({ queryKey: ["portal-config"] })
      const invalid = failure instanceof NavaProblem && failure.status === 422
      setError(invalid ? "invalid" : "later")
      if (invalid) field.current?.focus()
    }
    inFlight.current = false
    setBusy(false)
  }
  // With emailed code off, both refusals move focus: to the address, or to the button that tries again.
  React.useEffect(() => {
    if (error === "unusable") field.current?.focus()
    if (error === "later" && !emailed) submitButton.current?.querySelector("button")?.focus()
  }, [error, emailed])

  if (sending) return <SendingYou config={config} />

  const fieldError = error === "invalid" ? "signin.invalid" : error === "unusable" ? "signin.unusable" : undefined

  return (
    <Card config={config} notice={notice} title={t("signin.title")}>
      <p className="mt-2 text-muted-foreground">{t(emailed ? "signin.body" : "signin.body.noCode")}</p>
      <form noValidate className="mt-6 flex flex-col gap-4" onSubmit={(e) => void submit(e)}>
        {error === "later" ? <ErrorBox>{t(emailed ? "signin.later" : "signin.later.noCode")}</ErrorBox> : null}
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="email">{t("signin.email")}</Label>
          <Input
            ref={field}
            id="email"
            type="email"
            autoComplete="email"
            value={email}
            readOnly={busy}
            aria-invalid={fieldError !== undefined || undefined}
            aria-describedby={fieldError ? "email-error" : undefined}
            onChange={(e) => {
              onEmail(e.target.value)
              setError(undefined)
            }}
          />
          {fieldError ? <ErrorText id="email-error">{t(fieldError)}</ErrorText> : null}
        </div>
        <div ref={submitButton} className="contents">
          <BusyButton type="submit" className="w-full text-base" busy={busy} busyText={t("signin.checking")}>
            {t(emailed ? "signin.send" : "signin.continue")}
          </BusyButton>
        </div>
        {busy ? (
          <p role="status" className="text-center text-sm text-muted-foreground">
            {t("signin.wait")}
          </p>
        ) : null}
      </form>
      {config.sign_in_buttons.length ? (
        <>
          <p className="my-5 flex items-center gap-3 text-sm text-muted-foreground">
            <span aria-hidden="true" className="h-px flex-1 bg-border" />
            {t("signin.or")}
            <span aria-hidden="true" className="h-px flex-1 bg-border" />
          </p>
          <div className="flex flex-col gap-3">
            {config.sign_in_buttons.map((b) => (
              <a
                key={b.id}
                href={startAddress(b.id)}
                className={OUTLINE_LINK}
                onClick={(e) => {
                  // A new tab or window is the browser's to open.
                  if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
                  e.preventDefault()
                  void goToCompany(startAddress(b.id))
                }}
              >
                {t("signin.with", { label: b.label })}
              </a>
            ))}
          </div>
        </>
      ) : null}
      {onRaiseAsGuest ? (
        <div className="mt-6 border-t pt-6">
          <h2 className="font-semibold">{t("guest.noEmail")}</h2>
          <p className="mt-1 text-sm text-pretty text-muted-foreground">{t("guest.noEmail.body")}</p>
          <div className="mt-4 flex flex-col items-center gap-2">
            <RaiseAsGuest className={OUTLINE_LINK} label={t("guest.continue")} onRaise={onRaiseAsGuest} />
            <Link to={paths.guestOpen()} className={LINK}>
              {t("guest.haveCode")}
            </Link>
          </div>
        </div>
      ) : null}
    </Card>
  )
}

type CodeError = "empty" | "wrong" | "later" | "tick" | "changed"

function EnterCode({ config, email, onChange, onPending, onSignedIn }: { config: PortalConfig; email: string; onChange: () => void; onPending: () => void; onSignedIn: () => void }) {
  const { portal, starts } = useServices()
  const left = useLeft()
  const queryClient = useQueryClient()
  const [code, setCode] = React.useState("")
  // The tick is for one version of the text: it doesn't count for another.
  const [agreedTo, setAgreedTo] = React.useState<string>()
  const [busy, setBusy] = React.useState(false)
  const [error, setError] = React.useState<CodeError>()
  const field = React.useRef<HTMLInputElement>(null)
  const box = React.useRef<HTMLInputElement>(null)
  const inFlight = React.useRef(false)
  const consent = config.consent.text
  const version = config.consent.version
  const agreed = agreedTo === version
  const outdated = agreedTo !== undefined && !agreed
  const boxError = outdated || error === "changed" ? "code.changed" : error === "tick" ? "code.tick" : undefined
  const codeError = error === "empty" ? "code.empty" : error === "wrong" ? "code.wrong" : undefined

  function fail(kind: CodeError) {
    setError(kind)
    if (kind === "empty" || kind === "wrong") field.current?.focus()
    if (kind === "tick" || kind === "changed") box.current?.focus()
  }

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    if (inFlight.current) return
    const typed = code.trim()
    if (typed === "") return fail("empty")
    if (consent && !agreed) return fail(outdated ? "changed" : "tick")
    inFlight.current = true
    setBusy(true)
    setError(undefined)
    try {
      await starts.settled()
      if (left.current) return
      const out = await portal.verifyCode({ email, code: typed, ...(consent ? { consent_version: version } : {}) })
      if (out.status === "pending") onPending()
      else onSignedIn()
    } catch (failure) {
      const status = failure instanceof NavaProblem ? failure.status : 0
      if (failure instanceof NavaProblem && failure.code === "consent_required") {
        await queryClient.invalidateQueries({ queryKey: ["portal-config"] })
        setAgreedTo(undefined)
        // The box may be new: it takes focus once drawn.
        setError("changed")
      } else {
        // The address stopped being a portal: reading the settings again shows Not available.
        if (status === 404) await queryClient.invalidateQueries({ queryKey: ["portal-config"] })
        fail(status === 401 || status === 400 ? "wrong" : "later")
      }
    } finally {
      inFlight.current = false
      setBusy(false)
    }
  }
  React.useEffect(() => {
    if (error === "changed") box.current?.focus()
  }, [error])

  return (
    <Card config={config} title={t("code.title")}>
      <p className="mt-2 text-muted-foreground">{t("code.sent")}</p>
      <p className="mt-2 flex items-center gap-x-2">
        <span className="min-w-0 font-medium break-all">{email}</span>
        <Button type="button" variant="link" className="shrink-0 px-0 text-nava-accent-text underline" disabled={busy} onClick={onChange}>
          {t("code.change")}
        </Button>
      </p>
      <form noValidate className="mt-4 flex flex-col gap-4" onSubmit={(e) => void submit(e)}>
        {error === "later" ? <ErrorBox>{t("code.later")}</ErrorBox> : null}
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="code">{t("code.label")}</Label>
          <p id="code-hint" className="text-sm text-muted-foreground">
            {t("code.hint")}
          </p>
          <Input
            ref={field}
            id="code"
            autoComplete="one-time-code"
            autoCapitalize="characters"
            spellCheck={false}
            className="tracking-widest uppercase"
            value={code}
            readOnly={busy}
            aria-invalid={codeError !== undefined || undefined}
            aria-describedby={codeError ? "code-hint code-error" : "code-hint"}
            onChange={(e) => {
              setCode(e.target.value)
              setError(undefined)
            }}
          />
          {codeError ? <ErrorText id="code-error">{t(codeError)}</ErrorText> : null}
        </div>
        {consent ? (
          <div className="border-t pt-5">
            <p className="text-sm break-words whitespace-pre-wrap">{consent}</p>
            <label className="mt-1 flex min-h-11 items-center gap-3">
              <input
                ref={box}
                type="checkbox"
                required
                className={`size-5 ${boxError ? "outline-2 outline-destructive" : ""}`}
                checked={agreed}
                disabled={busy}
                aria-invalid={boxError !== undefined || undefined}
                aria-describedby={boxError ? "consent-error" : undefined}
                onChange={(e) => {
                  setAgreedTo(e.target.checked ? version : undefined)
                  setError(undefined)
                }}
              />
              {t("code.agree")}
            </label>
            {boxError ? <ErrorText id="consent-error">{t(boxError)}</ErrorText> : null}
          </div>
        ) : null}
        <BusyButton type="submit" className="w-full" busy={busy} busyText={t("code.busy")}>
          {t("code.submit")}
        </BusyButton>
      </form>
      <p className="mt-4 text-sm text-muted-foreground">{t("code.none")}</p>
    </Card>
  )
}
