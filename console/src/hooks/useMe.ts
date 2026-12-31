import { useQuery, useQueries } from "@tanstack/react-query"
import type { Me, NavaClient } from "@nava/sdk"

import { useApi } from "~/api/context"
import { gate, patient, TYPES_AT_ONCE } from "~/api/patient"
import { isBlocking } from "~/states/blocking"


export const ME_KEY = ["me"] as const

export function useMe() {
  const api = useApi()
  return useQuery<Me>({ queryKey: ME_KEY, queryFn: () => api.me.get(), staleTime: 60_000 })
}

export type Area = "portal" | "workspace" | "admin"

/**
 * Which nav areas to show (display only; the server decides). The Portal is for everyone, the Admin area
 * for the `admins` group. The Workspace is for a fulfiller: someone who holds the ACL op `internal` (work-note
 * access) on at least one entity type (`GET /entity-types/{key}/capabilities`). The server reports `create`
 * only to someone with a `write` rule, so a requester gets `["read", "create", "write"]` and a fulfiller
 * `["read", "create", "write", "internal"]`: `write` cannot tell them apart. The default incident policy grants
 * `internal` to admins and the service desk, never to requesters; a tenant's own policy decides for its types.
 * Group names say nothing about it (TICK-1369 acceptance). Display only: the server decides access.
 */
export function areasFor(me: Pick<Me, "group_paths">, isFulfiller: boolean): Area[] {
  const paths = groupNames(me)
  const areas: Area[] = ["portal"]
  if (isFulfiller) areas.push("workspace")
  if (paths.includes("admins")) areas.push("admin")
  return areas
}

function groupNames(me: Pick<Me, "group_paths">): string[] {
  return me.group_paths.map((g) => g.path.replace(/^\/+/, ""))
}

/**
 * In the `auditors` group itself (not a subgroup) and not a tenant admin. It is no area: it must never add
 * `admin`, which would open every admin page. Display only: the server decides what an auditor may read.
 */
export function isAuditor(me: Pick<Me, "group_paths">): boolean {
  const paths = groupNames(me)
  return paths.includes("auditors") && !paths.includes("admins")
}

/** True when any capabilities answer carries `internal`. */
export function canFulfil(caps: ReadonlyArray<{ ops: readonly string[] } | undefined>): boolean {
  return caps.some((c) => c?.ops.includes("internal"))
}

/** One gate for each API client: every page and component that asks for the role shares its limit. */
const gates = new WeakMap<NavaClient, ReturnType<typeof gate>>()
function capabilitiesGate(api: NavaClient) {
  let one = gates.get(api)
  if (!one) gates.set(api, (one = gate(TYPES_AT_ONCE)))
  return one
}

/** The entity types' capabilities of the caller, keyed by type. Shared by the role and the portal's type picker. */
export function useCapabilities(tenantId: string | undefined) {
  const api = useApi()
  const types = useQuery({
    queryKey: ["entity-types", tenantId],
    enabled: tenantId !== undefined,
    staleTime: 60_000,
    queryFn: async () => {
      const out: { key: string; name: string }[] = []
      let cursor: string | undefined
      do {
        const page = await patient(() => api.entityTypes.list({ ...(cursor ? { cursor } : {}), limit: 200 }))
        out.push(...page.items.map((i) => ({ key: i.key, name: i.name })))
        cursor = page.next_cursor ?? undefined
      } while (cursor)
      return out
    },
  })
  const caps = useQueries({
    queries: (types.data ?? []).map((t) => ({
      queryKey: ["capabilities", tenantId, t.key],
      staleTime: 60_000,
      queryFn: () => capabilitiesGate(api)(() => patient(() => api.entityTypes.capabilities(t.key))),
    })),
  })
  // A failed background refresh keeps the data on screen (see isBlocking); only a first failure, or a lost access, is an error.
  const failed = isBlocking(types.error, types.data !== undefined) ? types : caps.find((c) => isBlocking(c.error, c.data !== undefined))
  return {
    isPending: types.isPending || caps.some((c) => c.isPending),
    /** The first failed call (the type list or one type's capabilities): a failed load is not an empty one. */
    error: (failed?.error as Error | null | undefined) ?? null,
    refetch: () => {
      void types.refetch()
      caps.forEach((c) => { if (c.isError) void c.refetch() })
    },
    types: (types.data ?? []).map((t, i) => ({ ...t, caps: caps[i]?.data })),
  }
}

/** The areas the caller can open. `isPending` while the role is still being read. */
export function useAreas(me: Me | undefined): { areas: Area[]; isPending: boolean; error: Error | null } {
  const { types, isPending, error } = useCapabilities(me?.tenant_id)
  if (!me) return { areas: ["portal"], isPending: true, error: null }
  return { areas: areasFor(me, canFulfil(types.map((t) => t.caps))), isPending, error }
}
