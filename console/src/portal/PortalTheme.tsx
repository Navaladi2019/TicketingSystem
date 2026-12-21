import * as React from "react"
import { useQuery } from "@tanstack/react-query"

import { useApi } from "~/api/context"
import { applyTheme, themeSheet } from "./theme"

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
    // One rule per mode: a plain :root rule would win over the dark defaults and leak light values into dark.
    const sheet = themeSheet([':root:not([data-nava-theme="dark"])', ':root[data-nava-theme="dark"]'])
    const [light, dark] = sheet.styles
    applyTheme(light!, theme.light)
    // A tenant without dark values keeps the dark defaults.
    applyTheme(dark!, theme.dark ?? {})
    return sheet.remove
  }, [theme])
  return null
}
