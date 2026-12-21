import * as React from "react"
import { QueryClientProvider, type QueryClient } from "@tanstack/react-query"
import { createRootRoute, createRoute, createRouter, createBrowserHistory, redirect, RouterProvider, useNavigate, type RouterHistory } from "@tanstack/react-router"
import { UiLabelsProvider } from "@nava/ui"

import { ApiProvider } from "~/api/context"
import type { OperatorApi } from "~/api/operator"
import { I18nProvider, uiLabels, useT } from "~/i18n/i18n"
import { NotAllowedCard, SessionEndedCard } from "~/shared/AuthCard"
import { Shell } from "~/shell/Shell"
import { Onboard } from "~/screens/Onboard"
import { Tenant } from "~/screens/Tenant"
import { Tenants, type TenantsFilter } from "~/screens/Tenants"
import type { TenantState } from "~/api/operator"

/** What the app needs of the session: main.tsx passes the real one, a test a stand-in. */
export interface SessionView {
  phase: "starting" | "authenticated" | "redirecting" | "signed-out" | "error"
  name: string
}
export interface SessionActions {
  signInAgain: () => void
  signOut: () => void
}

const isState = (v: unknown): v is TenantState => v === "active" || v === "suspended" || v === "provisioning"

export function createAppRouter(opts: { history?: RouterHistory; forbidden: () => boolean; onSignOut: () => void; name: () => string; now?: () => number }) {
  const root = createRootRoute({
    component: function Root() {
      return opts.forbidden() ? <NotAllowedCard onSignOut={opts.onSignOut} /> : <Shell name={opts.name()} onSignOut={opts.onSignOut} />
    },
  })
  const index = createRoute({ getParentRoute: () => root, path: "/", beforeLoad: () => { throw redirect({ to: "/tenants" }) } })
  const tenants = createRoute({
    getParentRoute: () => root,
    path: "/tenants",
    validateSearch: (s: Record<string, unknown>): TenantsFilter => ({
      ...(isState(s.state) ? { state: s.state } : {}),
      ...(typeof s.domain === "string" && s.domain ? { domain: s.domain } : {}),
    }),
    component: function TenantsRoute() {
      const search = tenants.useSearch()
      const navigate = useNavigate()
      return (
        <Tenants
          filter={search}
          onFilter={(f) => void navigate({ to: "/tenants", search: f })}
          onSuspend={(id) => void navigate({ to: "/tenants/$id", params: { id }, search: { action: "suspend" } })}
          onReactivate={(id) => void navigate({ to: "/tenants/$id", params: { id }, search: { action: "reactivate" } })}
          {...(opts.now ? { now: opts.now } : {})}
        />
      )
    },
  })
  const tenant = createRoute({
    getParentRoute: () => root,
    path: "/tenants/$id",
    validateSearch: (s: Record<string, unknown>): { action?: "suspend" | "reactivate" } => (s.action === "suspend" || s.action === "reactivate" ? { action: s.action } : {}),
    component: function TenantRoute() {
      const { id } = tenant.useParams()
      const { action } = tenant.useSearch()
      return <Tenant key={id} id={id} initialAction={action} {...(opts.now ? { now: opts.now } : {})} />
    },
  })
  const onboard = createRoute({ getParentRoute: () => root, path: "/onboard", component: Onboard })
  return createRouter({
    routeTree: root.addChildren([index, tenants, tenant, onboard]),
    history: opts.history ?? createBrowserHistory(),
    defaultPreload: false,
  })
}

/** The screens, the card for an ended session, and the card for a 403. */
export function App({ api, queryClient, locale, session, actions, history, now, forbidden, onForbidden }: {
  api: OperatorApi
  queryClient: QueryClient
  locale: string
  session: SessionView
  actions: SessionActions
  history?: RouterHistory
  now?: () => number
  forbidden: boolean
  onForbidden?: () => void
}) {
  void onForbidden
  const flags = React.useRef({ forbidden, name: session.name })
  flags.current = { forbidden, name: session.name }
  const router = React.useMemo(
    () => createAppRouter({ ...(history ? { history } : {}), forbidden: () => flags.current.forbidden, name: () => flags.current.name, onSignOut: actions.signOut, ...(now ? { now } : {}) }),
    // One router for the life of the page; the flags ref carries the changing values.
    [],
  )
  // The router re-renders its root when these change.
  React.useEffect(() => {
    void router.invalidate()
  }, [router, forbidden, session.name])
  return (
    <I18nProvider locale={locale}>
      <Inner session={session} actions={actions} forbidden={forbidden}>
        <QueryClientProvider client={queryClient}>
          <ApiProvider api={api}>
            <RouterProvider router={router} />
          </ApiProvider>
        </QueryClientProvider>
      </Inner>
    </I18nProvider>
  )
}

function Inner({ session, actions, forbidden, children }: { session: SessionView; actions: SessionActions; forbidden: boolean; children: React.ReactNode }) {
  const t = useT()
  if (session.phase === "error" || session.phase === "signed-out") return <SessionEndedCard onSignIn={actions.signInAgain} />
  if (session.phase !== "authenticated") return <p role="status" className="p-8">{t("session.signingIn")}</p>
  void forbidden
  return <UiLabelsProvider labels={uiLabels(t)}>{children}</UiLabelsProvider>
}
