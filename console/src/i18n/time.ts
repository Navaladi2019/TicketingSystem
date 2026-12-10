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

/** "9 Dec 2026, 14:03 Europe/Berlin": the instant in the display zone, then the zone's IANA name (not "CET" or "GMT+5:30"). */
export function formatTenantDateTime(value: string | number | Date, opts: { zone: string; locale: string }): string {
  const zone = isValidZone(opts.zone) ? opts.zone : FALLBACK_ZONE
  const when = new Intl.DateTimeFormat(opts.locale, { year: "numeric", month: "short", day: "numeric", hour: "numeric", minute: "2-digit", timeZone: zone }).format(new Date(value))
  return `${when} ${zone}`
}

/** The wall-clock parts (`YYYY-MM-DDTHH:mm`) of an instant in `zone`. */
export function instantToZonedText(value: string | number | Date, zone: string): string {
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return ""
  const p = Object.fromEntries(new Intl.DateTimeFormat("en-CA", { timeZone: zone, hourCycle: "h23", year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" }).formatToParts(d).map((x) => [x.type, x.value]))
  return `${p.year}-${p.month}-${p.day}T${p.hour}:${p.minute}`
}

/**
 * The instant (ISO, UTC) at which the wall clock of `zone` shows `text` (`YYYY-MM-DDTHH:mm`), or "" when the text is
 * not a date. A time skipped by a clock change takes the offset before it; a repeated time takes the first.
 */
export function zonedTextToInstant(text: string, zone: string): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})/.exec(text)
  // Years below 1000 are not drawn by the formatter with four digits: not a date here.
  if (!m || +m[1]! < 1000) return ""
  const wall = Date.UTC(+m[1]!, +m[2]! - 1, +m[3]!, +m[4]!, +m[5]!)
  if (Number.isNaN(wall)) return ""
  const DAY = 86_400_000
  const offsetAt = (instant: number) => zonedWall(instant, zone) - instant
  const before = offsetAt(wall - DAY)
  const after = offsetAt(wall + DAY)
  // Every offset the zone uses around that day that makes the clock show `wall`; the earliest instant is the first occurrence.
  // An offset is NaN when the neighbouring day falls outside the years the formatter draws (before 1000, after 9999).
  const hits = [...new Set([before, after].filter(Number.isFinite))].map((o) => wall - o).filter((i) => zonedWall(i, zone) === wall)
  const instant = hits.length > 0 ? Math.min(...hits) : wall - (Number.isFinite(before) ? before : after)
  if (!Number.isFinite(instant)) return ""
  return new Date(instant).toISOString()
}

function zonedWall(instant: number, zone: string): number {
  const t = instantToZonedText(instant, zone)
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})/.exec(t)
  if (!m) return NaN
  return Date.UTC(+m[1]!, +m[2]! - 1, +m[3]!, +m[4]!, +m[5]!)
}
