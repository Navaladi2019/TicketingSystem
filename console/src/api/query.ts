import { MutationCache, QueryCache, QueryClient } from "@tanstack/react-query"
import { NavaProblem } from "@nava/sdk"

import { expireSession, markApiAccepted } from "~/auth/session"
import { handleSuspension } from "~/auth/suspension"

/** A 401 that survived the SDK's one retry ends the session (top-level sign-in redirect). */
function onError(error: unknown) {
  if (error instanceof NavaProblem && error.status === 401) expireSession()
}

export function createQueryClient(): QueryClient {
  // A suspended organization (403 tenant_suspended) shows the full-screen notice and empties the cache.
  const drop = () => {
    void client.cancelQueries()
    client.clear()
  }
  const onFail = (error: unknown) => {
    if (!handleSuspension(error, drop)) onError(error)
  }
  const client: QueryClient = new QueryClient({
    queryCache: new QueryCache({ onError: onFail, onSuccess: () => markApiAccepted() }),
    mutationCache: new MutationCache({ onError: onFail, onSuccess: () => markApiAccepted() }),
    defaultOptions: {
      queries: {
        staleTime: 30_000,
        retry: (count, error) => !(error instanceof NavaProblem && error.status >= 400 && error.status < 500) && count < 2,
      },
    },
  })
  return client
}
