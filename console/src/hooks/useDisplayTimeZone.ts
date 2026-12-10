import { FALLBACK_ZONE, isValidZone } from "~/i18n/time"
import { useMe } from "~/hooks/useMe"

export type DisplayZone = {
  zone: string
  /** Whose zone is in force: the person's own, the tenant's, or UTC when neither is usable. */
  source: "user" | "tenant" | "utc"
  /** The person's saved zone when this browser does not recognise it (the notice names it). */
  rejected?: string
}

/**
 * The zone every time is shown in (ADR-013-A1 A1-4): `Me.time_zone` when the browser knows it, else
 * `Me.tenant_time_zone` (ADR-013-E2), else UTC. Neither is ever the browser's own zone, and the admin-only
 * settings route is never called. While `Me` loads this is UTC; the shell renders no time before `Me`.
 */
export function useDisplayTimeZone(): DisplayZone {
  const me = useMe().data
  const own = me?.time_zone
  const tenant = me?.tenant_time_zone
  const rejected = own && !isValidZone(own) ? { rejected: own } : {}
  if (own && isValidZone(own)) return { zone: own, source: "user" }
  if (tenant && isValidZone(tenant)) return { zone: tenant, source: "tenant", ...rejected }
  return { zone: FALLBACK_ZONE, source: "utc", ...rejected }
}
