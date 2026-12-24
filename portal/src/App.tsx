import * as React from "react"
import { MutationCache, QueryCache, QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query"
import { NavaProblem, type NavaClient, type PortalClient, type PortalConfig } from "@nava/sdk"

import { ServicesContext, useServices } from "./context"
import { t } from "./i18n"
import { navigate, paths } from "./router"
import { forgetSignIn, rememberSignIn, wasSignedIn } from "./session"
import type { Solve } from "./solver"
import { SignedIn } from "./screens/SignedIn"
import { NotAvailable, SignedOut } from "./screens/SignedOut"
import { LoadError, TabName } from "./ui"

export interface AppProps {
  api: NavaClient
  portal: PortalClient
  solve: Solve
}

export type Notice = "ended" | undefined

export function App({ api, portal, solve }: AppProps) {
  // `ended` is set by the one handler every query and write shares, so a 401 anywhere comes here.
  const [auth, setAuth] = React.useState<{ state: "unknown" } | { state: "in" } | { state: "out"; notice: Notice }>({ state: "unknown" })
  const [queryClient] = React.useState(() => {
    const onError = (error: unknown) => {
      if (!(error instanceof NavaProblem && error.status === 401)) return
      setAuth({ state: "out", notice: wasSignedIn() ? "ended" : undefined })
    }
    return new QueryClient({
      queryCache: new QueryCache({ onError }),
      mutationCache: new MutationCache({ onError }),
      defaultOptions: { queries: { staleTime: 30_000, retry: false } },
    })
  })
  // Signed out: nothing read for the last person stays in memory.
  React.useEffect(() => {
    if (auth.state === "out") queryClient.removeQueries({ predicate: (q) => q.queryKey[0] !== "portal-config" })
  }, [auth.state, queryClient])

  const services = React.useMemo(() => ({ api, portal, solve }), [api, portal, solve])
  return (
    <ServicesContext.Provider value={services}>
      <QueryClientProvider client={queryClient}>
        <Page
          auth={auth}
          onIn={() => {
            queryClient.removeQueries({ predicate: (q) => q.queryKey[0] !== "portal-config" })
            rememberSignIn()
            setAuth({ state: "in" })
          }}
          onOut={() => {
            forgetSignIn()
            navigate(paths.tickets(), true)
            setAuth({ state: "out", notice: undefined })
          }}
        />
      </QueryClientProvider>
    </ServicesContext.Provider>
  )
}

const noMethod = (config: PortalConfig) => !config.emailed_code

function Page({ auth, onIn, onOut }: { auth: { state: "unknown" | "in" | "out"; notice?: Notice }; onIn: () => void; onOut: () => void }) {
  const { api, portal } = useServices()
  const config = useQuery({ queryKey: ["portal-config"], queryFn: () => portal.config(), staleTime: 60_000 })
  const me = useQuery({ queryKey: ["me"], queryFn: () => api.me.get(), enabled: auth.state !== "out" && config.data !== undefined && !noMethod(config.data), refetchOnWindowFocus: true })
  React.useEffect(() => {
    if (auth.state === "unknown" && me.data) rememberSignIn()
  }, [auth.state, me.data])

  const missing = config.error instanceof NavaProblem && config.error.status === 404
  if (missing || (config.data && noMethod(config.data))) return <NotAvailable />
  if (!config.data) return config.isError ? <Alone onRetry={() => void config.refetch()} /> : null
  const named = (screen: React.ReactNode) => <TabName.Provider value={config.data.tenant_name || t("tenant.fallback")}>{screen}</TabName.Provider>
  if (auth.state === "out") return named(<SignedOut config={config.data} notice={auth.notice} onSignedIn={onIn} />)
  if (me.data) return <SignedIn me={me.data} config={config.data} onSignedOut={onOut} />
  // A 401 is on its way to Sign in; anything else couldn't be loaded.
  if (me.isError && !(me.error instanceof NavaProblem && me.error.status === 401)) return named(<Alone onRetry={() => void me.refetch()} />)
  return null
}

const Alone = ({ onRetry }: { onRetry: () => void }) => (
  <main className="mx-auto w-full max-w-md px-4 pt-8 sm:pt-24">
    <LoadError onRetry={onRetry} />
  </main>
)
