import { useTenantTimeZone } from "~/hooks/useTenantTimeZone"
import { useI18n } from "./i18n"
import { formatTenantDateTime } from "./time"

/** A date-time in the tenant's time zone, with the zone named next to it (ADR-013 D6). */
export function TenantDateTime({ value, tenantId }: { value: string | number | Date; tenantId: string }) {
  const { locale } = useI18n()
  const zone = useTenantTimeZone(tenantId)
  return <time dateTime={new Date(value).toISOString()}>{formatTenantDateTime(value, { zone, locale })}</time>
}
