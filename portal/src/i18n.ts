import IntlMessageFormat from "intl-messageformat"

import en from "./en.json"

export type MessageId = keyof typeof en

const cache = new Map<MessageId, IntlMessageFormat>()

/** Plain text from the one catalog; React escapes it. */
export function t(id: MessageId, values?: Record<string, string | number>): string {
  let format = cache.get(id)
  if (!format) {
    format = new IntlMessageFormat(en[id], "en")
    cache.set(id, format)
  }
  return String(format.format(values))
}

/** "21 Dec 2026, 09:14" in `zone`. The page names the zone once, below. */
export function dateTime(value: string, zone: string): string {
  return new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit", timeZone: zone }).format(new Date(value))
}
