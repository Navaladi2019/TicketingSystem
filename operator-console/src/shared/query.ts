import { MutationCache, QueryCache, QueryClient } from "@tanstack/react-query"

import { OperatorProblem } from "~/api/operator"

export const isForbidden = (e: unknown): boolean => e instanceof OperatorProblem && e.status === 403
export const isNotFound = (e: unknown): boolean => e instanceof OperatorProblem && e.status === 404

/**
 * One client for the app. No automatic retry (a refused request is not repeated behind the operator's back).
 * A 403 from any query or mutation calls `onForbidden`, which shows the "Not allowed" card for the whole app.
 */
export function createQueryClient(onForbidden: () => void = () => {}): QueryClient {
  return new QueryClient({
    queryCache: new QueryCache({ onError: (e) => isForbidden(e) && onForbidden() }),
    mutationCache: new MutationCache({ onError: (e) => isForbidden(e) && onForbidden() }),
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false, staleTime: 0, gcTime: 5 * 60_000 } },
  })
}
