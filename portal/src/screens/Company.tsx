// The pages of a company sign-in (ADR-017-E3 E3-1, E3-4). One screen for every refusal: nothing here says why, or
// names a company.
import * as React from "react"
import { useQueryClient } from "@tanstack/react-query"
import { NavaProblem, type Me, type PortalConfig } from "@nava/sdk"
import { Button } from "@nava/ui"

import { useServices } from "../context"
import { t } from "../i18n"
import { Link, navigate, paths, startAddress, type CompanyPage } from "../router"
import { forgetSignIn } from "../session"
import { ErrorBox, ErrorText, LoadError, OUTLINE_LINK, PRIMARY_LINK, TabName, Title, useShownAgain } from "../ui"
import { SendingYou, Waiting } from "./SendingYou"
import { Card } from "./SignedOut"

interface Props {
  page: CompanyPage
  config: PortalConfig
  onSignedIn: (me: Me) => void
  onSignedOut: () => void
}

const connectionInAddress = () => new URLSearchParams(window.location.search).get("connection") ?? ""

export function Company({ page, config, onSignedIn, onSignedOut }: Props) {
  if (page === "consent") return <Consent config={config} />
  if (page === "done") return <Finishing config={config} onSignedIn={onSignedIn} onSignedOut={onSignedOut} />
  if (page === "pending") {
    return (
      <Card config={config} title={t("pending.title")}>
        <p className="mt-2">{t("company.pending.body", { tenant: config.tenant_name || t("tenant.fallback") })}</p>
        <p className="mt-4 text-muted-foreground">{t("pending.later")}</p>
      </Card>
    )
  }
  const failed = page === "failed"
  return (
    <Card key={page} config={config} title={t(failed ? "company.failed.title" : "company.unreachable.title")} describedBy="reason">
      <p id="reason" className="mt-2 text-muted-foreground">
        {t(failed ? "company.failed.body" : "company.unreachable.body")}
      </p>
      <div className="mt-6 flex flex-col gap-3">
        {failed ? (
          <Link to={paths.tickets()} className={PRIMARY_LINK}>
            {t("company.failed.again")}
          </Link>
        ) : (
          <>
            {/* A plain link, with the id in this page's address: nothing is stored in the browser. */}
            <a href={startAddress(connectionInAddress())} className={PRIMARY_LINK}>
              {t("retry")}
            </a>
            <Link to={paths.tickets()} className={OUTLINE_LINK}>
              {t("company.unreachable.back")}
            </Link>
          </>
        )}
      </div>
    </Card>
  )
}

type ConsentError = "tick" | "changed" | "later"

/** Asked before we send the browser to the company (E3-1). The box is never ticked from the address. */
function Consent({ config }: { config: PortalConfig }) {
  const { portal, leave } = useServices()
  const queryClient = useQueryClient()
  const { text, version } = config.consent
  const [agreedTo, setAgreedTo] = React.useState<string>()
  const [busy, setBusy] = React.useState(false)
  const [error, setError] = React.useState<ConsentError>()
  const box = React.useRef<HTMLInputElement>(null)
  const button = React.useRef<HTMLDivElement>(null)
  const inFlight = React.useRef(false)
  const agreed = agreedTo === version
  const outdated = agreedTo !== undefined && !agreed
  const boxError = outdated || error === "changed" ? "code.changed" : error === "tick" ? "code.tick" : undefined

  useShownAgain(() => {
    inFlight.current = false
    setBusy(false)
  })
  // No text: straight on, and nothing for Back to come back to.
  React.useEffect(() => {
    if (!text) leave(startAddress(connectionInAddress()), true)
  }, [text, leave])
  // Runs after the screen's H1 took focus, so this wins.
  React.useEffect(() => {
    if (busy) return
    if (error === "tick" || error === "changed") box.current?.focus()
    if (error === "later") button.current?.querySelector("button")?.focus()
  }, [busy, error])

  async function submit(e: React.FormEvent) {
    e.preventDefault()
    if (inFlight.current) return
    if (!agreed) {
      setError(outdated ? "changed" : "tick")
      box.current?.focus()
      return
    }
    inFlight.current = true
    setBusy(true)
    setError(undefined)
    try {
      const { location } = await portal.startCompanySignIn({ connection: connectionInAddress(), consent_version: version })
      // Still busy: the browser is leaving.
      leave(location, false)
      return
    } catch (failure) {
      setError(failure instanceof NavaProblem && failure.code === "consent_required" ? await newText() : "later")
    }
    inFlight.current = false
    setBusy(false)
  }

  async function newText(): Promise<ConsentError> {
    try {
      await queryClient.fetchQuery({ queryKey: ["portal-config"], queryFn: () => portal.config(), staleTime: 0 })
    } catch {
      return "later"
    }
    setAgreedTo(undefined)
    return "changed"
  }

  if (!text || busy) return <SendingYou config={config} />
  return (
    <Card key="consent" config={config} title={t("company.consent.title")}>
      <p className="mt-2 text-muted-foreground">{t("company.consent.body")}</p>
      <form noValidate className="mt-5 flex flex-col gap-4 border-t pt-5" onSubmit={(e) => void submit(e)}>
        {error === "later" ? <ErrorBox>{t("signin.later.noCode")}</ErrorBox> : null}
        <div>
          <p id="consent-text" className="break-words whitespace-pre-wrap">
            {text}
          </p>
          <label className="mt-2 flex min-h-11 items-center gap-3">
            <input
              ref={box}
              type="checkbox"
              required
              className={`size-5 ${boxError ? "outline-2 outline-destructive" : ""}`}
              checked={agreed}
              aria-invalid={boxError !== undefined || undefined}
              aria-describedby={boxError ? "consent-error consent-text" : "consent-text"}
              onChange={(e) => {
                setAgreedTo(e.target.checked ? version : undefined)
                setError(undefined)
              }}
            />
            {t("code.agree")}
          </label>
          {boxError ? <ErrorText id="consent-error">{t(boxError)}</ErrorText> : null}
        </div>
        <div ref={button} className="contents">
          <Button type="submit" className="w-full text-base">
            {t("signin.continue")}
          </Button>
        </div>
      </form>
    </Card>
  )
}

/** Signed in, as far as the company goes. The session is read here, not by the shared query: a 401 is a refusal. */
function Finishing({ config, onSignedIn, onSignedOut }: Omit<Props, "page">) {
  const { api } = useServices()
  const [attempt, setAttempt] = React.useState(0)
  const [broken, setBroken] = React.useState(false)
  React.useEffect(() => {
    let current = true
    api.me.get().then(
      (me) => {
        if (!current) return
        onSignedIn(me)
        navigate(paths.tickets(), true)
      },
      (failure: unknown) => {
        if (!current) return
        if (failure instanceof NavaProblem && failure.status === 401) {
          // Never "Your session has ended", here or after Start again.
          forgetSignIn()
          navigate(paths.company("failed"), true)
        } else setBroken(true)
      },
    )
    return () => {
      current = false
    }
    // The handlers change on every render; only a new attempt asks again.
  }, [api, attempt])

  if (broken) {
    return (
      <CouldNotLoad
        config={config}
        onSignedOut={onSignedOut}
        onRetry={() => {
          setBroken(false)
          setAttempt((n) => n + 1)
        }}
      />
    )
  }
  return <Waiting config={config} title={t("company.finishing.title")} body={t("company.finishing.body")} status={t("company.finishing.status")} />
}

/** S70's My tickets / Error, before we know who is signed in. */
function CouldNotLoad({ config, onRetry, onSignedOut }: { config: PortalConfig; onRetry: () => void; onSignedOut: () => void }) {
  const { portal } = useServices()
  const [stayed, setStayed] = React.useState(false)
  const name = config.tenant_name || t("tenant.fallback")
  async function signOut() {
    setStayed(false)
    try {
      await portal.logout()
      onSignedOut()
    } catch {
      setStayed(true)
    }
  }
  return (
    <TabName.Provider value={name}>
      <header className="border-b bg-card">
        <div className="mx-auto flex min-h-14 max-w-[960px] items-center justify-between gap-4 px-4 md:px-6">
          <span className="line-clamp-2 min-w-0 font-semibold break-words">{name}</span>
          <Button variant="ghost" className="shrink-0" onClick={() => void signOut()}>
            {t("signOut")}
          </Button>
        </div>
      </header>
      <main className="mx-auto flex w-full max-w-[960px] flex-col gap-6 px-4 pt-8 pb-12 md:px-6">
        {stayed ? <ErrorBox>{t("signOut.failed")}</ErrorBox> : null}
        <Title>{t("tickets.title")}</Title>
        <LoadError page={false} title={t("tickets.error.title")} onRetry={onRetry} />
      </main>
    </TabName.Provider>
  )
}
