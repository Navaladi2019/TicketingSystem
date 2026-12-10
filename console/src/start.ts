// The console's start-up, once per page load. Kept out of main.tsx so a test can run it without mounting React.
import type { RouterExtras } from "./routes/router"
import type { Session } from "./auth/session"
import type { ConsoleConfig } from "./auth/oidc"

export interface Started {
  session: Session
  config: ConsoleConfig
  extras?: RouterExtras
}

export function createStarter(
  init: () => Promise<{ session: Session; config: ConsoleConfig }>,
  /** Loads the drafts, in a drafts build only; undefined in every other build. */
  loadExtras: (() => Promise<RouterExtras>) | undefined,
): () => Promise<Started> {
  let started: Promise<Started> | null = null
  // StrictMode (development only) runs Boot's effect twice; a second session.start() finds the single-use sign-in
  // code spent, redirects again and aborts the first token request, so the page loops forever (TICK-1453).
  // Both runs share this one promise. A drafts chunk that fails to load rejects it too, and Boot shows the
  // error screen instead of a blank page; the session is started only after the drafts have loaded.
  return () => {
    started ??= init().then(async ({ session, config }) => {
      const extras = loadExtras ? await loadExtras() : undefined
      void session.start()
      return { session, config, ...(extras ? { extras } : {}) }
    })
    return started
  }
}
