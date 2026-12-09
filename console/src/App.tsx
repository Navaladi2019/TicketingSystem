import * as React from "react"
import { QueryClientProvider, type QueryClient } from "@tanstack/react-query"
import { RouterProvider } from "@tanstack/react-router"
import { Button, UiLabelsProvider } from "@nava/ui"
import type { NavaClient } from "@nava/sdk"

import { ApiProvider } from "~/api/context"
import { signIn, useSession, type Session } from "~/auth/session"
import { I18nProvider, resolveLocale, uiLabels, useI18n, useT } from "~/i18n/i18n"
import { createAppRouter } from "~/routes/router"
import { SignInErrorState, Spinner, StatePanel, UpdateAvailableState } from "~/states/states"
import { LogOutIcon } from "lucide-react"

function Gate({ queryClient, updateAvailable }: { queryClient: QueryClient; updateAvailable: boolean }) {
  const session = useSession()
  const t = useT()
  const router = React.useMemo(() => createAppRouter(queryClient), [queryClient])
  if (updateAvailable) return <UpdateAvailableState onReload={() => window.location.reload()} />
  switch (session.phase) {
    case "authenticated":
      return <RouterProvider router={router} />
    case "signed-out":
      return (
        <StatePanel testId="state-signed-out" icon={<LogOutIcon className="size-10" />} title={t("state.signedOut.title")} body={t("state.signedOut.body")}>
          <Button onClick={() => void signIn("/")}>{t("state.sessionExpired.action")}</Button>
        </StatePanel>
      )
    case "error":
      return <SignInErrorState error={session.error ?? "callback"} onSignIn={() => void signIn("/")} />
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

export function App({ queryClient, api, session, updateAvailable }: { queryClient: QueryClient; api: NavaClient; session: Session; updateAvailable: boolean }) {
  const state = React.useSyncExternalStore(session.subscribe, session.getSnapshot)
  const locale = resolveLocale(state.claims.locale, navigator.languages)
  return (
    <I18nProvider locale={locale}>
      <Labels>
        <QueryClientProvider client={queryClient}>
          <ApiProvider api={api}>
            <Gate queryClient={queryClient} updateAvailable={updateAvailable} />
          </ApiProvider>
        </QueryClientProvider>
      </Labels>
    </I18nProvider>
  )
}
