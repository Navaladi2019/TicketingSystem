// A guest from "Continue without email" to their ticket code (ADR-017 D12, E1-3, E4). The code is held here, in
// memory, and shown only once the ticket exists.
//
// It reads with its own query client: the app's answers any 401 by leaving the screen, and here that would throw
// away what the person typed.
import * as React from "react"
import { QueryClient, QueryClientProvider, useQueryClient } from "@tanstack/react-query"
import { NavaProblem, type Me, type PortalConfig } from "@nava/sdk"
import { Button } from "@nava/ui"
import { isValidZone, type Values } from "@nava/ui/forms"

import type { Who } from "../App"
import { SessionContext, useServices } from "../context"
import { canRaise, useTypes } from "../data"
import { t } from "../i18n"
import { withProof } from "../proof"
import { Link, paths } from "../router"
import { BusyButton, CARD, ErrorText, OUTLINE_LINK, TabName, Title, useLeft } from "../ui"
import { FormLoading, RaiseForm } from "./Raise"
import { useTenantTheme } from "./SignedIn"
import { Card } from "./SignedOut"
import { EnterTicketCode } from "./TicketCode"

type View =
  | { name: "consent"; changed?: boolean }
  | { name: "starting" }
  | { name: "noStart"; types?: { expired: boolean } }
  | { name: "form" }
  | { name: "already" }
  | { name: "gone" }
  | { name: "code"; number: string | undefined }

interface Held {
  code: string
  me: Me
}

/** The consent text is newer than the one accepted: the person reads it before a guest is started. */
const CHANGED = Symbol("consent changed")

/** The person left while a guest was starting. */
const LEFT = Symbol("left")

const statusOf = (e: unknown) => (e instanceof NavaProblem ? e.status : 0)

interface Props {
  config: PortalConfig
  refreshConfig: () => Promise<PortalConfig | undefined>
  who: Who
  /** A save was sent, or answered. */
  onSaving: (saving: boolean) => void
  /** There is a code to show: this stays on screen whatever the address. */
  onSaved: () => void
  onDone: () => void
}

export function GuestRaise({ config, refreshConfig, who, onSaving, onSaved, onDone }: Props) {
  const { api, portal, solve, starts } = useServices()
  const left = useLeft()
  const [queryClient] = React.useState(() => new QueryClient({ defaultOptions: { queries: { staleTime: Number.POSITIVE_INFINITY, retry: false, refetchOnWindowFocus: false, refetchOnReconnect: false } } }))
  const [view, setView] = React.useState<View>(() => (config.consent.text ? { name: "consent" } : { name: "starting" }))
  const held = React.useRef<Held | null>(null)
  /** The first guest of this form: what was read for them serves any later one, so the form is never redrawn. */
  const [reader, setReader] = React.useState<Me>()
  const agreed = React.useRef<string | undefined>(undefined)
  const expired = React.useRef(false)
  /** A save got no clear answer: the ticket may exist, under the held code. */
  const unclear = React.useRef(false)
  const [late, setLate] = React.useState(false)
  const starting = React.useRef(false)
  const formBox = React.useRef<HTMLDivElement>(null)
  /** The consent text came back over a filled form. */
  const overForm = React.useRef(false)
  React.useEffect(() => {
    if (view.name === "consent") overForm.current = reader !== undefined
    else if (view.name === "form" && overForm.current) {
      overForm.current = false
      // Accepted again: sending is the next step.
      formBox.current?.querySelector<HTMLButtonElement>("button[type=submit]")?.focus()
    }
  }, [view.name])

  async function newGuest(): Promise<string> {
    const start = async (version: string | undefined) => {
      // An abandoned start's cookie must not replace this one's.
      await starts.settled()
      const guest = await withProof(portal, solve, (proof) => {
        // Left before it was sent: it never is.
        if (left.current) throw LEFT
        return starts.track(portal.startGuest({ ...proof, ...(version ? { consent_version: version } : {}) }))
      })
      if (left.current) throw LEFT
      return guest
    }
    try {
      return (await start(agreed.current)).code
    } catch (failure) {
      // Guests were turned off: the fresh settings take this screen away.
      if (statusOf(failure) === 404) await refreshConfig()
      if (!(failure instanceof NavaProblem && failure.code === "consent_required")) throw failure
      const fresh = await refreshConfig()
      agreed.current = undefined
      if (fresh && !fresh.consent.text) return (await start(undefined)).code
      throw CHANGED
    }
  }

  /** The session cookie is the new guest's from here on. */
  async function hold(code: string): Promise<Me> {
    who.forget()
    const me = await api.me.get()
    held.current = { code, me }
    expired.current = false
    unclear.current = false
    return me
  }

  async function start() {
    if (starting.current) return
    starting.current = true
    setView({ name: "starting" })
    try {
      const me = await hold(await newGuest())
      setReader((first) => first ?? me)
      setView({ name: "form" })
    } catch (failure) {
      setView(failure === CHANGED ? { name: "consent", changed: true } : { name: "noStart" })
    } finally {
      starting.current = false
    }
  }
  React.useEffect(() => {
    if (view.name === "starting") void start()
    // Once, on arrival without a consent text.
  }, [])

  async function showCode(number?: string) {
    // The person must get the code: without the number, if it can't be read.
    const read = () => api.me.get().then((me) => me.guest_ticket?.number)
    const known = number ?? (await read().catch(read).catch(() => undefined))
    onSaved()
    setView({ name: "code", number: known })
  }

  function tooLate() {
    expired.current = true
    setLate(true)
  }

  /** Leaving the form waits for the answer, so a ticket saved meanwhile still gets its code shown. */
  async function save(...args: Parameters<typeof create>) {
    onSaving(true)
    try {
      await create(...args)
    } finally {
      onSaving(false)
    }
  }

  /** Never sends without a held code: the ticket would be saved and its code lost. */
  async function create(type: string, data: Values, key: () => string, renewKey: () => void) {
    setLate(false)
    const code = held.current!.code
    if (expired.current) {
      // An earlier save may have worked: look the held code up first, so there can't be two tickets.
      if (unclear.current) {
        try {
          await withProof(portal, solve, (proof) => portal.lookUpGuest({ code, ...proof }))
          return await showCode()
        } catch (failure) {
          // Guests were turned off: the fresh settings take this screen away.
          if (statusOf(failure) === 404) await refreshConfig()
          if (statusOf(failure) !== 401) throw new Error("could not look up", { cause: failure })
        }
      }
      try {
        await hold(await newGuest())
      } catch (failure) {
        if (failure === CHANGED) return setView({ name: "consent", changed: true })
        throw new Error("could not start", { cause: failure })
      }
      renewKey()
    } else {
      // Another tab may have replaced the session: a ticket saved under it would not open with this code.
      let now: Me
      try {
        now = await api.me.get()
      } catch (failure) {
        if (statusOf(failure) === 401) return tooLate()
        throw new Error("could not check the session", { cause: failure })
      }
      if (now.user_id !== held.current!.me.user_id) {
        return now.guest_ticket && !unclear.current ? setView({ name: "already" }) : tooLate()
      }
    }
    let number: string
    try {
      number = (await api.records.create(type, data, { idempotencyKey: key() })).number
    } catch (failure) {
      const status = statusOf(failure)
      if (status === 401) return tooLate()
      // The one ticket is saved, and the held code opens it.
      if (failure instanceof NavaProblem && failure.code === "guest_ticket_exists") return await showCode()
      if (status === 0 || status >= 500 || (failure instanceof NavaProblem && failure.code === "idempotency_in_flight")) unclear.current = true
      throw failure
    }
    await showCode(number)
  }

  if (view.name === "gone") return <EnterTicketCode config={config} ended={false} gone who={{ ...who, guestIn: (me) => (onDone(), who.guestIn(me)) }} />
  if (view.name === "code") {
    return (
      <YourCode
        config={config}
        code={held.current!.code}
        number={view.number}
        onKept={() => {
          held.current = null
          onDone()
          who.guestIn()
        }}
      />
    )
  }
  if (view.name === "noStart") {
    const { types } = view
    return (
      <NoStart
        config={config}
        onRetry={() => {
          // A guest who could not read the ticket types is still a guest: read them again, and start no other.
          if (!types || types.expired) {
            if (types) setReader(undefined)
            queryClient.removeQueries()
            return void start()
          }
          queryClient.removeQueries()
          setView({ name: "form" })
        }}
      />
    )
  }
  if (view.name === "already") {
    return (
      <Already
        config={config}
        onOpen={async () => {
          try {
            const me = await api.me.get()
            onDone()
            who.guestIn(me)
          } catch (failure) {
            if (statusOf(failure) === 401) return setView({ name: "gone" })
            onDone()
            who.guestIn()
          }
        }}
      />
    )
  }

  const consent =
    view.name === "consent" ? (
      <Consent
        key={config.consent.version}
        config={config}
        changed={view.changed === true}
        onAgree={(version) => {
          agreed.current = version
          // With a form already filled, the person sends it again; the guest is started then.
          if (reader) setView({ name: "form" })
          else void start()
        }}
      />
    ) : null

  if (!reader) {
    return (
      consent ?? (
        <Shell config={config}>
          <FormLoading frame={GuestFrame} />
        </Shell>
      )
    )
  }
  return (
    <QueryClientProvider client={queryClient}>
      {consent}
      <div ref={formBox} hidden={consent !== null}>
        <ThemedSession config={config} me={reader}>
          <Shell config={config}>
            <GuestForm late={late} create={save} onNoTypes={(isExpired) => setView({ name: "noStart", types: { expired: isExpired } })} />
          </Shell>
        </ThemedSession>
      </div>
    </QueryClientProvider>
  )
}

const BACK = (
  <Link to={paths.tickets()} className="inline-flex min-h-11 items-center text-sm text-nava-accent-text underline">
    {t("guest.signIn")}
  </Link>
)

const Plain = ({ children }: { children: React.ReactNode }) => <div className="flex max-w-xl flex-col gap-6">{children}</div>

/** The form's heading and notice. At module level: a new frame would redraw the form and lose what was typed. */
function GuestFrame({ children }: { children: React.ReactNode }) {
  return (
    <Plain>
      <div>
        {BACK}
        <Title>{t("raise.title")}</Title>
      </div>
      {/* Above the first field, so it's read before submitting. */}
      <section className="rounded-lg border border-nava-warning-border bg-nava-warning-subtle p-4 text-sm">
        <h2 className="font-semibold">{t("guest.notice.title")}</h2>
        <p className="mt-1 text-pretty">{t("guest.notice.body")}</p>
      </section>
      {children}
    </Plain>
  )
}

const nameOf = (config: PortalConfig) => config.tenant_name || t("tenant.fallback")

/** The signed-in header without its controls: a guest has no list and nothing to sign out of yet. */
function Shell({ config, children }: { config: PortalConfig; children: React.ReactNode }) {
  const name = nameOf(config)
  return (
    <TabName.Provider value={name}>
      <header className="border-b bg-card">
        <div className="mx-auto flex min-h-14 max-w-[960px] items-center px-4 md:px-6">
          <span className="line-clamp-2 font-semibold break-words">{name}</span>
        </div>
      </header>
      <main className="mx-auto w-full max-w-[960px] px-4 pt-8 pb-12 md:px-6">{children}</main>
    </TabName.Provider>
  )
}

function ThemedSession({ config, me, children }: { config: PortalConfig; me: Me; children: React.ReactNode }) {
  useTenantTheme(me.tenant_id)
  const zone = [me.time_zone, me.tenant_time_zone].find((z): z is string => !!z && isValidZone(z)) ?? "UTC"
  return <SessionContext.Provider value={{ me, config, zone }}>{children}</SessionContext.Provider>
}

interface FormProps {
  late: boolean
  create: (type: string, data: Values, key: () => string, renewKey: () => void) => Promise<unknown>
  /** Nothing can be raised. `expired` when the session ended before the types were read. */
  onNoTypes: (expired: boolean) => void
}

function GuestForm({ late, create, onNoTypes }: FormProps) {
  const { types, ready, failed } = useTypes()
  const queryClient = useQueryClient()
  const open = types.filter((x) => canRaise(x.caps))
  const [chosen, setChosen] = React.useState<string>()
  const found = open.length === 1 ? open[0] : open.find((x) => x.key === chosen)
  const none = failed || (ready && open.length === 0)
  React.useEffect(() => {
    if (none) onNoTypes(queryClient.getQueryCache().findAll().some((q) => statusOf(q.state.error) === 401))
  }, [none])

  if (none) return null
  if (!ready) return <FormLoading frame={GuestFrame} />
  if (!found) {
    return (
      <GuestFrame>
        <p id="choose" className="text-muted-foreground">
          {t("raise.choose")}
        </p>
        <ul aria-labelledby="choose" className={`${CARD} divide-y`}>
          {open.map((x) => (
            <li key={x.key}>
              <button type="button" className="flex min-h-14 w-full items-center px-4 py-3 text-left break-words text-nava-accent-text underline" onClick={() => setChosen(x.key)}>
                {x.name}
              </button>
            </li>
          ))}
        </ul>
      </GuestFrame>
    )
  }
  return <RaiseForm type={found.key} caps={found.caps} guest={{ frame: GuestFrame, late, back: BACK, create: (data, key, renewKey) => create(found.key, data, key, renewKey) }} />
}

function NoStart({ config, onRetry }: { config: PortalConfig; onRetry: () => void }) {
  const button = React.useRef<HTMLDivElement>(null)
  return (
    <TabName.Provider value={nameOf(config)}>
      <Card config={config} title={t("guest.noStart.title")} describedBy="reason">
        <p id="reason" className="mt-2 text-pretty text-muted-foreground">
          {t("guest.noStart.body")}
        </p>
        <div ref={button} className="mt-6 flex flex-col gap-3">
          <Button className="w-full text-base" onClick={onRetry}>
            {t("retry")}
          </Button>
          <Link to={paths.tickets()} className={OUTLINE_LINK}>
            {t("guest.signIn")}
          </Link>
        </div>
      </Card>
    </TabName.Provider>
  )
}

function Already({ config, onOpen }: { config: PortalConfig; onOpen: () => Promise<void> }) {
  const [busy, setBusy] = React.useState(false)
  return (
    <Card config={config} title={t("guest.already.title")} describedBy="reason">
      <p id="reason" className="mt-2 text-pretty text-muted-foreground">
        {t("guest.already.body")}
      </p>
      <BusyButton
        className="mt-6 w-full text-base"
        busy={busy}
        busyText={t("ticketCode.checking")}
        onClick={() => {
          if (busy) return
          setBusy(true)
          void onOpen()
        }}
      >
        {t("guest.already.open")}
      </BusyButton>
      <p className="mt-4 text-sm text-pretty text-muted-foreground">{t("guest.already.lost")}</p>
    </Card>
  )
}

function Consent({ config, changed, onAgree }: { config: PortalConfig; changed: boolean; onAgree: (version: string) => void }) {
  const [agreed, setAgreed] = React.useState(false)
  const [refused, setRefused] = React.useState(false)
  const box = React.useRef<HTMLInputElement>(null)
  // The words for a changed text stay until the tick.
  const error = agreed ? undefined : changed ? "code.changed" : refused ? "code.tick" : undefined
  React.useEffect(() => {
    if (changed) box.current?.focus()
  }, [changed])
  return (
    <Card config={config} title={t("guest.consent.title")}>
      <p className="mt-2 text-muted-foreground">{t("guest.consent.body")}</p>
      <form
        noValidate
        className="mt-5 flex flex-col gap-4 border-t pt-5"
        onSubmit={(e) => {
          e.preventDefault()
          if (!agreed) {
            setRefused(true)
            box.current?.focus()
            return
          }
          onAgree(config.consent.version)
        }}
      >
        <div>
          <p className="text-sm break-words whitespace-pre-wrap">{config.consent.text}</p>
          <label className="mt-1 flex min-h-11 items-center gap-3">
            <input
              ref={box}
              type="checkbox"
              required
              className={`size-5 ${error ? "outline-2 outline-destructive" : ""}`}
              checked={agreed}
              aria-invalid={error !== undefined || undefined}
              aria-describedby={error ? "consent-error" : undefined}
              onChange={(e) => setAgreed(e.target.checked)}
            />
            {t("code.agree")}
          </label>
          {error ? <ErrorText id="consent-error">{t(error)}</ErrorText> : null}
        </div>
        <Button type="submit" className="w-full text-base">
          {t("guest.consent.continue")}
        </Button>
      </form>
    </Card>
  )
}

function YourCode({ config, code, number, onKept }: { config: PortalConfig; code: string; number: string | undefined; onKept: () => void }) {
  const [copied, setCopied] = React.useState<boolean>()
  const groups = code.match(/.{1,4}/g) ?? []
  const dashed = groups.join("-")
  // Closing or reloading the tab would lose the code: the browser asks first.
  React.useEffect(() => {
    const warn = (e: BeforeUnloadEvent) => {
      e.preventDefault()
      e.returnValue = ""
    }
    window.addEventListener("beforeunload", warn)
    return () => window.removeEventListener("beforeunload", warn)
  }, [])

  async function copy() {
    setCopied(undefined)
    try {
      await navigator.clipboard.writeText(dashed)
      setCopied(true)
    } catch {
      setCopied(false)
    }
  }

  return (
    <TabName.Provider value={nameOf(config)}>
      <Card config={config} title={t("yourCode.title")} describedBy="saved">
        <p id="saved" className="mt-2 text-pretty text-muted-foreground">
          {number ? t("yourCode.saved", { number }) : t("yourCode.saved.noNumber")}
        </p>
        {/* One line at 320 px. Read one character at a time, with a pause between groups. */}
        <p role="img" aria-label={groups.map((g) => g.split("").join(" ")).join(", ")} className="mt-6 rounded-lg border bg-muted px-0.5 py-4 text-center text-xl font-semibold whitespace-nowrap min-[360px]:text-2xl min-[360px]:tracking-wide sm:tracking-widest select-all">
          {dashed}
        </p>
        {/* Always here: a screen reader announces text added to a line it already knows. */}
        <p role="status" className={copied ? "mt-3 text-sm font-medium text-[var(--nava-color-success)]" : "sr-only"}>
          {copied ? t("yourCode.copied") : ""}
        </p>
        {copied === false ? (
          <div className="mt-3">
            <ErrorText>{t("yourCode.notCopied")}</ErrorText>
          </div>
        ) : null}
        <Button className="mt-4 w-full text-base" onClick={() => void copy()}>
          {t("yourCode.copy")}
        </Button>
        <section className="mt-4 rounded-lg border border-nava-warning-border bg-nava-warning-subtle p-4 text-sm">
          <h2 className="font-semibold">{t("yourCode.noEmail.title")}</h2>
          <p className="mt-1 text-pretty">{t("yourCode.noEmail.body")}</p>
        </section>
        <Button variant="outline" className="mt-4 h-auto min-h-11 w-full bg-card text-base whitespace-normal" onClick={onKept}>
          {t("yourCode.kept")}
        </Button>
      </Card>
    </TabName.Provider>
  )
}
