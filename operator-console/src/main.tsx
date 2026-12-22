import * as React from "react"
import { createRoot } from "react-dom/client"
import { useSyncExternalStore } from "react"

import "./styles.css"
import { App } from "./App"
import { createOperatorApi } from "./api/operator"
import { initSession, getToken, expireSession, markApiAccepted, type Session } from "./auth/session"
import { I18nProvider, resolveLocale, useT } from "./i18n/i18n"
import { createQueryClient } from "./shared/query"
import { followSystemTheme } from "./theme-mode"

followSystemTheme()

function ConfigFailed() {
  const t = useT()
  return <p role="alert" className="p-8">{t("state.config")}</p>
}

let forbiddenListeners = new Set<() => void>()
let forbiddenNow = false
const markForbidden = () => {
  forbiddenNow = true
  forbiddenListeners.forEach((l) => l())
}

function Boot({ session }: { session: Session }) {
  const snap = useSyncExternalStore(session.subscribe, session.getSnapshot)
  const forbidden = useSyncExternalStore(
    (l) => {
      forbiddenListeners.add(l)
      return () => forbiddenListeners.delete(l)
    },
    () => forbiddenNow,
  )
  const [parts] = React.useState(() => {
    const queryClient = createQueryClient(markForbidden)
    // The one place that names the browser's transport: the API module takes it as an argument.
    // eslint-disable-next-line no-restricted-properties
    const transport: typeof globalThis.fetch = (...args) => globalThis.fetch(...args)
    const api = createOperatorApi({ baseUrl: window.location.origin, getToken, fetch: transport, onUnauthorized: expireSession, onAccepted: markApiAccepted })
    return { queryClient, api }
  })
  const locale = resolveLocale(snap.claims.locale, navigator.languages)
  return (
    <App
      api={parts.api}
      queryClient={parts.queryClient}
      locale={locale}
      session={{ phase: snap.phase, name: snap.claims.name ?? "" }}
      actions={{ signInAgain: () => void session.signInAgain(), signOut: () => session.signOut() }}
      forbidden={forbidden}
    />
  )
}

const root = createRoot(document.getElementById("root")!)
initSession().then(
  ({ session }) => {
    void session.start()
    root.render(
      <React.StrictMode>
        <Boot session={session} />
      </React.StrictMode>,
    )
  },
  () =>
    root.render(
      <I18nProvider locale={resolveLocale(undefined, navigator.languages)}>
        <ConfigFailed />
      </I18nProvider>,
    ),
)
