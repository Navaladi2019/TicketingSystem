import * as React from "react"
import { QueryClientProvider, type QueryClient } from "@tanstack/react-query"
import { RouterProvider } from "@tanstack/react-router"
import { UiLabelsProvider } from "@nava/ui"
import type { NavaClient } from "@nava/sdk"

import { ApiProvider } from "~/api/context"
import { signIn, signOut, switchTenant, useSession, type Session } from "~/auth/session"
import { ME_KEY } from "~/hooks/useMe"
import { I18nProvider, resolveLocale, uiLabels, useI18n } from "~/i18n/i18n"
import { createAppRouter, type RouterExtras } from "~/routes/router"
import { SignedOutState, SignInErrorState, Spinner, SuspensionGate, UpdateAvailableState } from "~/states/states"

function Gate({ queryClient, updateAvailable, extras }: { queryClient: QueryClient; updateAvailable: boolean; extras?: RouterExtras }) {
  const session = useSession()
  // The tenant's name for the sign-in card, kept in memory only while this page lives.
  const lastTenant = React.useRef<string | null>(null)
  const me = queryClient.getQueryData<{ tenant_display_name?: string | null }>(ME_KEY)
  if (me?.tenant_display_name) lastTenant.current = me.tenant_display_name
  const router = React.useMemo(() => createAppRouter(queryClient, undefined, undefined, extras), [queryClient, extras])
  if (updateAvailable) return <UpdateAvailableState onReload={() => window.location.reload()} />
  switch (session.phase) {
    case "authenticated":
      // Suspended: the notice replaces the shell, so no screen is mounted and none can ask the API anything.
      return (
        <SuspensionGate onOtherAccount={() => void switchTenant()}>
          <RouterProvider router={router} />
        </SuspensionGate>
      )
    case "signed-out":
      return <SignedOutState tenant={lastTenant.current} onSignIn={() => void signIn("/")} />
    case "error":
      return <SignInErrorState error={session.error ?? "callback"} tenant={lastTenant.current} onSignIn={() => (session.error === "refused" ? signOut() : void signIn("/"))} />
    default:
      return (
        <div className="grid min-h-svh place-items-center">
          <Spinner />
        </div>
      )
  }
}

function Labels({ children }: { children: React.ReactNode }) {
  const { t } = useI18n()
  return <UiLabelsProvider labels={uiLabels(t)}>{children}</UiLabelsProvider>
}

export function App({ queryClient, api, session, updateAvailable, extras }: { queryClient: QueryClient; api: NavaClient; session: Session; updateAvailable: boolean; extras?: RouterExtras }) {
  const state = React.useSyncExternalStore(session.subscribe, session.getSnapshot)
  const locale = resolveLocale(state.claims.locale, navigator.languages)
  return (
    <I18nProvider locale={locale}>
      <Labels>
        <QueryClientProvider client={queryClient}>
          <ApiProvider api={api}>
            <Gate queryClient={queryClient} updateAvailable={updateAvailable} {...(extras ? { extras } : {})} />
          </ApiProvider>
        </QueryClientProvider>
      </Labels>
    </I18nProvider>
  )
}
