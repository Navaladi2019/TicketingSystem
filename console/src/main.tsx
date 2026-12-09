import * as React from "react"
import { createRoot } from "react-dom/client"

import "./styles.css"
import { App } from "./App"
import { createApi } from "./api/client"
import { createQueryClient } from "./api/query"
import { initSession, setCacheCleaner } from "./auth/session"
import { I18nProvider, resolveLocale, useT } from "./i18n/i18n"
import { onChunkLoadFailure } from "./reload-guard"
import { followSystemTheme } from "./theme-mode"
import { StatePanel } from "./states/states"
import { TriangleAlertIcon } from "lucide-react"

followSystemTheme()

const root = createRoot(document.getElementById("root")!)

function ConfigFailed() {
  const t = useT()
  return <StatePanel testId="state-config" icon={<TriangleAlertIcon className="size-10" />} title={t("state.server.title")} body={t("state.error.config")} alert />
}

function Boot() {
  const [update, setUpdate] = React.useState(false)
  const [ready, setReady] = React.useState<null | { api: ReturnType<typeof createApi>; session: Awaited<ReturnType<typeof initSession>>["session"]; queryClient: ReturnType<typeof createQueryClient> }>(null)
  const [failed, setFailed] = React.useState(false)

  React.useEffect(() => {
    let buildId = ""
    // A chunk that no longer exists means a new build is live (D4): reload once per build id, then say so.
    const onPreloadError = (e: Event) => {
      e.preventDefault()
      const outcome = onChunkLoadFailure(buildId, { storage: window.sessionStorage, reload: () => window.location.reload() })
      if (outcome === "update-available") setUpdate(true)
    }
    window.addEventListener("vite:preloadError", onPreloadError)
    initSession().then(
      ({ session, config }) => {
        buildId = config.build_id
        const queryClient = createQueryClient()
        setCacheCleaner(() => queryClient.clear())
        setReady({ api: createApi(), session, queryClient })
        void session.start()
      },
      () => setFailed(true),
    )
    return () => window.removeEventListener("vite:preloadError", onPreloadError)
  }, [])

  if (failed) {
    return (
      <I18nProvider locale={resolveLocale(undefined, navigator.languages)}>
        <ConfigFailed />
      </I18nProvider>
    )
  }
  if (!ready) return null
  return <App {...ready} updateAvailable={update} />
}

root.render(
  <React.StrictMode>
    <Boot />
  </React.StrictMode>,
)

