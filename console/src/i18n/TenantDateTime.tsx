import { useDisplayTimeZone } from "~/hooks/useDisplayTimeZone"
import { useI18n } from "./i18n"
import { formatTenantDateTime } from "./time"

/** A date-time in the person's own zone, else the tenant's, else UTC, with the zone named next to it (ADR-013 D6, A1). */
export function TenantDateTime({ value }: { value: string | number | Date }) {
  const { locale } = useI18n()
  const { zone } = useDisplayTimeZone()
  return <time dateTime={new Date(value).toISOString()}>{formatTenantDateTime(value, { zone, locale })}</time>
}
