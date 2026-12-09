import { FALLBACK_ZONE, isValidZone } from "~/i18n/time"
import { useMe } from "~/hooks/useMe"

/**
 * The tenant's time zone from `Me.tenant_time_zone` (ADR-013-E2), the same for every role. It never
 * calls the admin-only time-zone route. UTC applies only when the zone string is not a valid IANA zone,
 * and the UI still names it. While `Me` loads this is UTC too; the shell renders no time before `Me`.
 */
export function useTenantTimeZone(): string {
  const zone = useMe().data?.tenant_time_zone
  return zone && isValidZone(zone) ? zone : FALLBACK_ZONE
}
