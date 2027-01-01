import * as React from "react"
import { MutationCache, QueryCache, QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query"
import { NavaProblem, type Me, type NavaClient, type PortalClient, type PortalConfig } from "@nava/sdk"

import { ServicesContext, useServices } from "./context"
import { t } from "./i18n"
import { companyPageOf, navigate, paths, routeOf, usePathname } from "./router"
import { forgetSignIn, rememberSignIn, wasGuest, wasSignedIn } from "./session"
import type { Solve } from "./solver"
import { createStarts } from "./starts"
import { Company } from "./screens/Company"
import { GuestRaise } from "./screens/GuestRaise"
import { SignedIn } from "./screens/SignedIn"
import { EnterTicketCode } from "./screens/TicketCode"
import { NotAvailable, SignedOut } from "./screens/SignedOut"
import { isGuest, LoadError, TabName } from "./ui"

export interface AppProps {
  api: NavaClient
  portal: PortalClient
  solve: Solve
  leave?: (url: string, replace: boolean) => void
}

const leaveBrowser = (url: string, replace: boolean) => (replace ? window.location.replace(url) : window.location.assign(url))

export type Notice = "ended" | "guest-ended" | undefined

type Auth = { state: "unknown" } | { state: "in" } | { state: "out"; notice: Notice }

/** What the screens tell the app about who the browser is now. */
export interface Who {
  /** A customer signed in. */
  signedIn: (me?: Me) => void
  signedOut: () => void
  /** The session cookie was just replaced: nothing read for the last person stays. */
  forget: () => void
  /** A guest's session, with a saved ticket: open it. */
  guestIn: (me?: Me) => void
  /** The session isn't a customer's any more (`ended`), or isn't theirs to claim with. */
  refused: (ended: boolean) => void
}

export function App({ api, portal, solve, leave = leaveBrowser }: AppProps) {
  // `ended` is set by the one handler every query and write shares, so a 401 anywhere comes here.
  const [auth, setAuth] = React.useState<Auth>({ state: "unknown" })
  const [queryClient] = React.useState(() => {
    const onError = (error: unknown) => {
      if (!(error instanceof NavaProblem && error.status === 401)) return
      // A guest comes back with their ticket code, not by signing in (ADR-017 D12).
      if (wasGuest()) {
        navigate(paths.guestOpen(), true)
        return setAuth({ state: "out", notice: "guest-ended" })
      }
      setAuth({ state: "out", notice: wasSignedIn() ? "ended" : undefined })
    }
    return new QueryClient({
      queryCache: new QueryCache({ onError }),
      mutationCache: new MutationCache({ onError }),
      defaultOptions: { queries: { staleTime: 30_000, retry: false } },
    })
  })
  const forgetRead = React.useCallback(() => queryClient.removeQueries({ predicate: (q) => q.queryKey[0] !== "portal-config" }), [queryClient])
  // Signed out: nothing read for the last person stays in memory.
  React.useEffect(() => {
    if (auth.state === "out") forgetRead()
  }, [auth.state, forgetRead])

  const who: Who = {
    signedIn: (me) => {
      forgetRead()
      if (me) queryClient.setQueryData(["me"], me)
      rememberSignIn()
      setAuth({ state: "in" })
    },
    signedOut: () => {
      forgetSignIn()
      navigate(paths.tickets(), true)
      setAuth({ state: "out", notice: undefined })
    },
    forget: () => {
      forgetSignIn()
      forgetRead()
      setAuth({ state: "unknown" })
    },
    guestIn: (me) => {
      forgetRead()
      if (me) queryClient.setQueryData(["me"], me)
      rememberSignIn(true)
      setAuth({ state: "in" })
      const own = me?.guest_ticket
      navigate(own ? paths.ticket(own.entity_type, own.id) : paths.tickets(), true)
    },
    refused: (ended) => {
      if (!ended) forgetSignIn()
      setAuth({ state: "out", notice: ended ? "ended" : undefined })
    },
  }

  const [starts] = React.useState(createStarts)
  const services = React.useMemo(() => ({ api, portal, solve, leave, starts }), [api, portal, solve, leave, starts])
  return (
    <ServicesContext.Provider value={services}>
      <QueryClientProvider client={queryClient}>
        <Page auth={auth} who={who} />
      </QueryClientProvider>
    </ServicesContext.Provider>
  )
}

const noMethod = (config: PortalConfig) => !config.emailed_code && !config.company_sign_in && !config.guest

/**
 * A guest being started and raising their ticket. It lives here, above every screen, because it holds the ticket
 * code in memory: `asked` only by the button, `saving` while a save has no answer yet, and `saved` once there is a
 * code that must still be shown. The last two stay on screen whatever the address: gone, the answer would find no
 * form, and the code would be lost.
 */
type Raising = "asked" | "saving" | "saved" | undefined

function Page({ auth, who }: { auth: Auth; who: Who }) {
  const { api, portal } = useServices()
  const path = usePathname()
  const company = companyPageOf(path)
  const route = routeOf(path).name
  const [raising, setRaising] = React.useState<Raising>()
  const config = useQuery({ queryKey: ["portal-config"], queryFn: () => portal.config(), staleTime: 60_000 })
  const guests = config.data?.guest === true
  const flow = raising === "saving" || raising === "saved" || (raising === "asked" && route === "guestTicket" && guests)
  const byAddress = !flow && (route === "guestTicket" || ((route === "guestOpen" || route === "claim") && config.data !== undefined && !guests))
  const own = company === undefined && !flow && route !== "guestOpen" && route !== "guestTicket"
  const me = useQuery({ queryKey: ["me"], queryFn: () => api.me.get(), enabled: own && auth.state !== "out" && config.data !== undefined && !noMethod(config.data), refetchOnWindowFocus: true })
  const guest = me.data !== undefined && isGuest(me.data)
  const ticketless = guest && !me.data?.guest_ticket
  React.useEffect(() => {
    if (auth.state === "unknown" && me.data && !ticketless) rememberSignIn(guest)
  }, [auth.state, me.data, guest, ticketless])
  // Left the form: what it held goes with it.
  React.useEffect(() => {
    if (raising === "asked" && route !== "guestTicket") setRaising(undefined)
  }, [raising, route])
  // A link can't start a guest, and so can't replace a customer's session.
  React.useEffect(() => {
    if (byAddress && config.data) navigate(paths.tickets(), true)
  }, [byAddress, config.data])

  const missing = config.error instanceof NavaProblem && config.error.status === 404
  if (missing || (config.data && noMethod(config.data) && !flow)) return <NotAvailable />
  if (!config.data) return config.isError ? <Alone onRetry={() => void config.refetch()} /> : null
  const named = (screen: React.ReactNode) => <TabName.Provider value={config.data.tenant_name || t("tenant.fallback")}>{screen}</TabName.Provider>
  if (flow) {
    return named(
      <GuestRaise
        config={config.data}
        refreshConfig={async () => (await config.refetch()).data}
        who={who}
        onSaving={(saving) => setRaising((was) => (saving ? "saving" : was === "saving" ? "asked" : was))}
        onSaved={() => setRaising("saved")}
        onDone={() => setRaising(undefined)}
      />,
    )
  }
  if (byAddress) return null
  // These pages don't wait for `getMe`, and its answer never replaces them.
  if (company) return named(<Company page={company} config={config.data} onSignedIn={who.signedIn} onSignedOut={who.signedOut} />)
  if (route === "guestOpen") return named(<EnterTicketCode config={config.data} ended={auth.state === "out" && auth.notice === "guest-ended"} who={who} />)
  const signIn = (notice: Notice) => named(<SignedOut config={config.data} notice={notice} onSignedIn={who.signedIn} onRaiseAsGuest={() => setRaising("asked")} />)
  if (auth.state === "out") return signIn(auth.notice === "ended" ? "ended" : undefined)
  // A guest whose form was reloaded holds no code any more: nothing may be submitted for them.
  if (ticketless) return signIn(undefined)
  if (me.data) return <SignedIn me={me.data} config={config.data} onSignedOut={who.signedOut} onRefused={who.refused} />
  // A 401 is on its way to Sign in; anything else couldn't be loaded.
  if (me.isError && !(me.error instanceof NavaProblem && me.error.status === 401)) return named(<Alone onRetry={() => void me.refetch()} />)
  return null
}
const Alone = ({ onRetry }: { onRetry: () => void }) => (
  <main className="mx-auto w-full max-w-md px-4 pt-8 sm:pt-24">
    <LoadError onRetry={onRetry} />
  </main>
)
