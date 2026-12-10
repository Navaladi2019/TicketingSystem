// ADR-013 D6, A1: dates are shown in the person's own zone, else the tenant's, never the browser's, and the zone is named.

export const FALLBACK_ZONE = "UTC"

export function isValidZone(zone: string): boolean {
  try {
    new Intl.DateTimeFormat("en", { timeZone: zone })
    return true
  } catch {
    return false
  }
}

/** "9 Dec 2026, 14:03 CET": the instant in the display zone, with the zone's short name. */
export function formatTenantDateTime(value: string | number | Date, opts: { zone: string; locale: string }): string {
  const zone = isValidZone(opts.zone) ? opts.zone : FALLBACK_ZONE
  return new Intl.DateTimeFormat(opts.locale, { year: "numeric", month: "short", day: "numeric", hour: "numeric", minute: "2-digit", timeZone: zone, timeZoneName: "short" }).format(new Date(value))
}
