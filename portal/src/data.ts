// Reads through the public API only. Query keys carry the tenant and the person.
import { useQueries, useQuery } from "@tanstack/react-query"
import { formSchemaOf, isRecord, parseCategories, parseLayout, type JsonSchema } from "@nava/forms-core"
import { RateLimited, type Capabilities, type NavaClient } from "@nava/sdk"

import { useServices, useSession } from "./context"

export const useKey = () => {
  const { me } = useSession()
  return [me.tenant_id, me.user_id] as const
}

/** Refetch on focus and every 30 s. */
export const LIVE = { staleTime: 0, refetchOnWindowFocus: true, refetchInterval: 30_000 } as const

/**
 * The reads there are one of per ticket type go a few at a time, and a 429 is waited out: a session's own limit
 * is a burst of 20, so a tenant with many types would otherwise fail its own page.
 */
function fewAtATime(limit: number) {
  let running = 0
  const waiting: (() => void)[] = []
  return async <T,>(read: () => Promise<T>): Promise<T> => {
    while (running >= limit) await new Promise<void>((done) => waiting.push(done))
    running++
    try {
      for (let tries = 1; ; tries++) {
        try {
          return await read()
        } catch (e) {
          if (!(e instanceof RateLimited) || tries === 6) throw e
          await new Promise((done) => setTimeout(done, Math.min(e.retryAfter ?? 1, 30) * 1000))
        }
      }
    } finally {
      running--
      waiting.shift()?.()
    }
  }
}

export const inTurn = fewAtATime(3)

async function listTypes(api: NavaClient) {
  const out: { key: string; name: string }[] = []
  let cursor: string | undefined
  do {
    const page = await inTurn(() => api.entityTypes.list({ ...(cursor ? { cursor } : {}), limit: 200 }))
    out.push(...page.items.map((i) => ({ key: i.key, name: i.name })))
    cursor = page.next_cursor ?? undefined
  } while (cursor)
  return out
}

/** The ticket types open to the customer, each with what they may do with it, in the API's order. */
export function useTypes() {
  const { api } = useServices()
  const key = useKey()
  const list = useQuery({ queryKey: ["types", ...key], queryFn: () => listTypes(api), staleTime: 60_000 })
  const caps = useQueries({
    queries: (list.data ?? []).map((type) => ({ queryKey: ["capabilities", ...key, type.key], queryFn: () => inTurn(() => api.entityTypes.capabilities(type.key)), staleTime: 60_000 })),
  })
  const failed = list.isError || caps.some((c) => c.isError)
  const ready = list.data !== undefined && caps.every((c) => c.data !== undefined)
  return {
    failed,
    ready,
    types: ready ? list.data.map((type, i) => ({ ...type, caps: caps[i]!.data as Capabilities })) : [],
    retry: () => {
      if (list.isError) void list.refetch()
      caps.forEach((c) => c.isError && void c.refetch())
    },
  }
}

export const canRaise = (caps: Capabilities) => caps.ops.includes("create")

async function readType(api: NavaClient, type: string) {
  const v = await inTurn(() => api.entityTypes.get(type))
  const base = (isRecord(v.schema) ? v.schema : {}) as JsonSchema
  return {
    base,
    schema: formSchemaOf(v),
    fixedColumns: (isRecord(v.fixed_columns) ? v.fixed_columns : {}) as Record<string, string>,
    categories: parseCategories(v.categories),
    layout: parseLayout(v.layout),
  }
}

export type TypeDetail = Awaited<ReturnType<typeof readType>>

export function useTypeQueries(types: readonly string[]) {
  const { api } = useServices()
  const key = useKey()
  return useQueries({ queries: types.map((type) => ({ queryKey: ["type", ...key, type], queryFn: () => readType(api, type), staleTime: 60_000 })) })
}
