import { useQuery } from "@tanstack/react-query"
import { NavaProblem } from "@nava/sdk"

import { useApi } from "~/api/context"
import { FALLBACK_ZONE, isValidZone } from "~/i18n/time"

/**
 * The tenant's time zone from GET /tenant/settings/time-zone. That endpoint is tenant-admin only, so
 * for anyone else (403) the console shows UTC and says so: never the browser's zone.
 */
export function useTenantTimeZone(tenantId: string): string {
  const api = useApi()
  const q = useQuery({
    queryKey: ["tenant-time-zone", tenantId],
    queryFn: async () => {
      try {
        return (await api.tenantSettings.getTimeZone()).time_zone
      } catch (e) {
        if (e instanceof NavaProblem && e.status === 403) return FALLBACK_ZONE
        throw e
      }
    },
    staleTime: 10 * 60_000,
  })
  return q.data && isValidZone(q.data) ? q.data : FALLBACK_ZONE
}
