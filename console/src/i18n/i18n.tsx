// ADR-013 D6: one ICU catalog (en.json), no literal strings in components (ESLint), locale from the
// ID token, then the browser, then `en`.
import * as React from "react"
import IntlMessageFormat from "intl-messageformat"
import type { UiLabels } from "@nava/ui"

import en from "./en.json"

export type MessageId = keyof typeof en
export type Values = Record<string, string | number | Date>

const CATALOGS: Record<string, Record<string, string>> = { en }

function canonical(tag: string | undefined | null): string | null {
  if (!tag) return null
  try {
    return Intl.getCanonicalLocales(tag)[0] ?? null
  } catch {
    return null
  }
}

/** Locale for formatting: the ID token's `locale`, else the first browser language, else `en`. */
export function resolveLocale(idTokenLocale: string | undefined, browserLanguages: readonly string[]): string {
  for (const candidate of [idTokenLocale, ...browserLanguages]) {
    const tag = canonical(candidate)
    if (tag) return tag
  }
  return "en"
}

function catalogFor(locale: string): Record<string, string> {
  return CATALOGS[locale] ?? CATALOGS[locale.split("-")[0] ?? "en"] ?? en
}

export type Translate = (id: MessageId, values?: Values) => string

export function createTranslator(locale: string): Translate {
  const catalog = catalogFor(locale)
  const cache = new Map<string, IntlMessageFormat>()
  return (id, values) => {
    const source = catalog[id] ?? en[id]
    let fmt = cache.get(id)
    if (!fmt) {
      fmt = new IntlMessageFormat(source, locale)
      cache.set(id, fmt)
    }
    // Values are plain text; React escapes them when rendered. Nothing here produces markup.
    return String(fmt.format(values))
  }
}

interface I18n {
  locale: string
  t: Translate
}

const I18nContext = React.createContext<I18n | null>(null)

export function I18nProvider({ locale, children }: { locale: string; children: React.ReactNode }) {
  const value = React.useMemo(() => ({ locale, t: createTranslator(locale) }), [locale])
  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>
}

export function useI18n(): I18n {
  const v = React.useContext(I18nContext)
  if (!v) throw new Error("useI18n: wrap the app in <I18nProvider>")
  return v
}

export const useT = (): Translate => useI18n().t

/** The strings @nava/ui shows, from the catalog (ADR-013 D6; P14-01 carry-over). */
export function uiLabels(t: Translate): UiLabels {
  return {
    close: t("ui.close"),
    closeToast: t("ui.closeToast"),
    removeChip: t("ui.removeChip"),
    resizeDrawer: t("ui.resizeDrawer"),
    pagination: t("ui.pagination"),
    previousPage: t("ui.previousPage"),
    nextPage: t("ui.nextPage"),
    previous: t("ui.previous"),
    next: t("ui.next"),
    morePages: t("ui.morePages"),
    sidebar: t("ui.sidebar"),
    sidebarDescription: t("ui.sidebarDescription"),
    toggleSidebar: t("ui.toggleSidebar"),
  }
}

/** The label a field shows: the schema's label for now (per-locale labels come with the form designer). */
export function labelOf(field: { key: string; label?: string | null }): string {
  return field.label && field.label.trim() !== "" ? field.label : field.key
}

export const useLabelOf = () => labelOf
