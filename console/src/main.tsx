import * as React from "react"
import { createRoot } from "react-dom/client"

import "./styles.css"
import { App } from "./App"
import { createApi } from "./api/client"
import { createQueryClient } from "./api/query"
import { initSession, setCacheCleaner } from "./auth/session"
import { I18nProvider, resolveLocale, useT } from "./i18n/i18n"
import type { RouterExtras } from "./routes/router"
import { onChunkLoadFailure } from "./reload-guard"
import { StatePanel } from "./states/states"
import { TriangleAlertIcon } from "lucide-react"

const root = createRoot(document.getElementById("root")!)

function ConfigFailed() {
  const t = useT()
  return <StatePanel testId="state-config" icon={<TriangleAlertIcon className="size-10" />} title={t("state.server.title")} body={t("state.error.config")} alert />
}

type Started = Awaited<ReturnType<typeof initSession>> & { extras?: RouterExtras }
let started: Promise<Started> | null = null

// The sign-in runs once per page load. StrictMode (development only) runs Boot's effect twice; a second
// session.start() finds the single-use code already spent, redirects to Keycloak again and aborts the
// first token request, so the page loops forever (TICK-1453). Both runs share this one promise.
function startOnce(): Promise<Started> {
  started ??= initSession().then(async ({ session, config }) => {
    // S57 (TICK-1443): the drafts exist only in a `--mode drafts` build. VITE_NAVA_DRAFTS is unset in every
    // other build, so this compiles to nothing and the release bundle has no trace of src/drafts/.
    const extras: RouterExtras | undefined = import.meta.env.VITE_NAVA_DRAFTS ? (await import("./drafts")).draftExtras : undefined
    void session.start()
    return { session, config, ...(extras ? { extras } : {}) }
  })
  return started
}

function Boot() {
  const [update, setUpdate] = React.useState(false)
  const [ready, setReady] = React.useState<null | { extras?: RouterExtras; api: ReturnType<typeof createApi>; session: Awaited<ReturnType<typeof initSession>>["session"]; queryClient: ReturnType<typeof createQueryClient> }>(null)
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
    let live = true
    startOnce().then(
      ({ session, config, extras }) => {
        if (!live) return
        buildId = config.build_id
        const queryClient = createQueryClient()
        setCacheCleaner(() => queryClient.clear())
        setReady({ api: createApi(), session, queryClient, ...(extras ? { extras } : {}) })
      },
      () => live && setFailed(true),
    )
    return () => {
      live = false
      window.removeEventListener("vite:preloadError", onPreloadError)
    }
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

