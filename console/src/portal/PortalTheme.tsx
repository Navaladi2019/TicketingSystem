import * as React from "react"
import { useQuery } from "@tanstack/react-query"

import { useApi } from "~/api/context"
import { applyTheme, themeRule } from "./theme"

export const themeKey = (tenantId: string) => ["tenant-theme", tenantId] as const

/**
 * The tenant's theme on the hosted portal (ADR-007-A2 A2-5). Mounted only after sign-in and only on portal
 * pages; leaving them or changing tenant removes it. A failed read leaves the defaults.
 */
export function PortalTheme({ tenantId }: { tenantId: string }) {
  const api = useApi()
  const theme = useQuery({ queryKey: themeKey(tenantId), queryFn: () => api.tenantSettings.getTheme() }).data
  React.useLayoutEffect(() => {
    if (!theme) return
    const rule = themeRule(":root")
    const root = document.documentElement
    // Dark values only under dark mode; a tenant without them keeps the dark defaults.
    const apply = () => applyTheme(rule.style, root.getAttribute("data-nava-theme") === "dark" ? (theme.dark ?? {}) : theme.light)
    apply()
    const mode = new MutationObserver(apply)
    mode.observe(root, { attributeFilter: ["data-nava-theme"] })
    return () => {
      mode.disconnect()
      rule.remove()
    }
  }, [theme])
  return null
}
