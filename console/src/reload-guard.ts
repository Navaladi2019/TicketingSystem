// ADR-013 D4: a chunk that no longer exists means a new build is live. Reload once per build id,
// then show "Update available" instead of looping. The build id is the only app-owned storage key.
import { RELOAD_GUARD_KEY } from "~/auth/session"

export interface GuardDeps {
  storage: Pick<Storage, "getItem" | "setItem">
  reload(): void
}

/** Returns "reloading" the first time a build id fails to load a chunk, "update-available" after. */
export function onChunkLoadFailure(buildId: string, deps: GuardDeps): "reloading" | "update-available" {
  if (deps.storage.getItem(RELOAD_GUARD_KEY) === buildId) return "update-available"
  deps.storage.setItem(RELOAD_GUARD_KEY, buildId)
  deps.reload()
  return "reloading"
}
