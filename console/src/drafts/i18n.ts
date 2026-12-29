// The drafts' own message catalog (drafts/en.json), so none of their text is in the release bundle's
// catalog. Same ICU format and the same no-literals rule as the console catalog (ADR-013 D6).
import * as React from "react"
import IntlMessageFormat from "intl-messageformat"

import { useI18n, type Values } from "~/i18n/i18n"
import access from "./access/en.json"
import layout from "./layout/en.json"
import runs from "./runs/en.json"
import workflows from "./workflows/en.json"
import base from "./en.json"

// One catalog per draft, so a draft's text sits next to its screen.
const en = { ...base, ...access, ...layout, ...workflows, ...runs }

export type DraftMessageId = keyof typeof en
export type DraftTranslate = (id: DraftMessageId, values?: Values) => string

export function useDraftT(): DraftTranslate {
  const { locale } = useI18n()
  return React.useMemo(() => {
    const cache = new Map<string, IntlMessageFormat>()
    return (id, values) => {
      let fmt = cache.get(id)
      if (!fmt) {
        fmt = new IntlMessageFormat(en[id], locale)
        cache.set(id, fmt)
      }
      return String(fmt.format(values))
    }
  }, [locale])
}
