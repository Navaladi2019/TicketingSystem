import { useQuery } from "@tanstack/react-query"
import type { Me } from "@nava/sdk"

import { useApi } from "~/api/context"

/** `Me` plus the field TICK-1393 adds; drop this widening once the SDK type carries it (E1-10). */
export type ConsoleMe = Me & { tenant_display_name?: string | null }

export const ME_KEY = ["me"] as const

export function useMe() {
  const api = useApi()
  return useQuery<ConsoleMe>({ queryKey: ME_KEY, queryFn: () => api.me.get(), staleTime: 60_000 })
}

export type Area = "portal" | "workspace" | "admin"

/**
 * Which nav areas to show. Interim, from the caller's groups (display only; the server decides): the
 * Portal is for everyone, the Workspace for anyone in a group, the Admin area for the `admins` group.
 * It moves to `capabilities` when a screen needs a finer rule.
 */
export function areasFor(me: Pick<Me, "group_paths">): Area[] {
  const paths = me.group_paths.map((g) => g.path.replace(/^\/+/, ""))
  const areas: Area[] = ["portal"]
  if (paths.some((p) => p !== "admins")) areas.push("workspace")
  if (paths.includes("admins")) areas.push("admin")
  return areas
}
