// TICK-1429: the change-request queries the list, the detail, the setting and the nav share.
import { useQuery } from "@tanstack/react-query"
import type { AccessChangeRequest } from "@nava/sdk"

import { useApi } from "~/api/context"
import { statusOf } from "./approval"
import { useTenantId } from "./common"

/** Pages followed when looking through the pending requests (50 each): 1,000 requests. */
const MAX_PAGES = 20

/**
 * Every pending request, all pages. The list has no `kind` filter and returns 50 a page, so a pending setting request
 * or a count read from the first page alone can be wrong: follow `next_cursor`. `more` is true when the cap was hit.
 */
export function usePendingRequests(enabled = true) {
  const api = useApi()
  const tenant = useTenantId()
  return useQuery({
    queryKey: ["admin", "access-requests", tenant, "pending-all"],
    enabled: enabled && tenant !== "",
    staleTime: 15_000,
    queryFn: async () => {
      const items: AccessChangeRequest[] = []
      let cursor: string | undefined
      for (let i = 0; i < MAX_PAGES; i++) {
        const page = await api.accessChangeRequests.list({ state: "pending", ...(cursor ? { cursor } : {}) })
        items.push(...page.items)
        cursor = page.next_cursor
        if (!cursor) return { items, more: false }
      }
      return { items, more: true }
    },
  })
}

/** Pending requests that can still be approved: not stale, not expired. */
export const openCount = (items: readonly AccessChangeRequest[]) => items.filter((r) => statusOf(r) === "pending").length
