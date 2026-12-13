import { keepPreviousData, useQuery } from "@tanstack/react-query"
import { describeTotal } from "@nava/sdk"
import { isRecord, type JsonSchema } from "@nava/forms-core"
import type { SortingState } from "@nava/ui"

import { useApi } from "~/api/context"
import { useCapabilities, useMe } from "~/hooks/useMe"
import { LIVE } from "~/shared/raise/data"

/** The entity types a fulfiller works: those whose capabilities carry `internal` (work-note access). */
export function useFulfilTypes() {
  const me = useMe()
  const { types, isPending, error, refetch } = useCapabilities(me.data?.tenant_id)
  return { isPending: me.isPending || isPending, error, refetch, types: types.filter((t) => t.caps?.ops.includes("internal")) }
}

/** The values of the schema's `state` enum, in the order it lists them (none when the type has no enumerated state). */
export function stateChoices(schema: JsonSchema | undefined): string[] {
  const state = isRecord(schema?.properties) ? schema.properties.state : undefined
  return isRecord(state) && Array.isArray(state.enum) ? state.enum.filter((v): v is string => typeof v === "string") : []
}

const CLOSED = new Set(["resolved", "closed", "cancelled", "canceled"])
/** The states a queue starts with: the open ones. */
export const openStates = (choices: readonly string[]): string[] => choices.filter((s) => !CLOSED.has(s))

/** Only the columns the API sorts by index: `updated_at`, `created_at` and `state`. */
export const SORTABLE = ["state", "updated_at", "created_at"] as const
export const DEFAULT_SORT = "-updated_at"

export function sortingOf(sort: string): SortingState {
  const desc = sort.startsWith("-")
  const id = desc ? sort.slice(1) : sort
  return (SORTABLE as readonly string[]).includes(id) ? [{ id, desc }] : [{ id: "updated_at", desc: true }]
}

export const sortParam = (s: SortingState): string => (s[0] ? `${s[0].desc ? "-" : ""}${s[0].id}` : DEFAULT_SORT)

export const PAGE_SIZE = 25

/** `mine`: tickets of the caller's groups. `none`: tickets with no assignment group (ADR-013-A2 A2-1). */
export type QueueView = "mine" | "none"

export interface QueueQuery {
  type: string
  view: QueueView
  groupIds: readonly string[]
  states: readonly string[]
  sort: string
  cursor: string | undefined
}

/**
 * One page of the queue: `assignment_group` in the caller's groups (view `mine`) or empty (view `none`), `state` in the chosen states.
 * The No group tab's count runs the first page of the `none` view, so it and that view share one cache entry.
 */
export function useQueuePage(q: QueueQuery, tenantId: string, enabled: boolean) {
  const api = useApi()
  return useQuery({
    queryKey: ["workspace-queue", tenantId, q.type, q.view, q.view === "mine" ? [...q.groupIds].sort() : [], [...q.states].sort(), q.sort, q.cursor ?? null],
    enabled,
    placeholderData: keepPreviousData,
    retry: false,
    ...LIVE,
    queryFn: () =>
      api.records.listPage(q.type, {
        filter: { assignment_group: q.view === "none" ? { empty: true as const } : [...q.groupIds], ...(q.states.length > 0 ? { state: [...q.states] } : {}) },
        sort: q.sort,
        pageSize: PAGE_SIZE,
        ...(q.cursor ? { cursor: q.cursor } : {}),
      }),
  })
}

/**
 * The number on the No group tab: that list's `total` for the chosen states. Absent while it loads, when it is unknown
 * and on an error (never 0). With `enabled` false (no state ticked, or no assignment group readable) nothing is asked.
 */
export function useNoGroupCount(q: Omit<QueueQuery, "view" | "cursor" | "groupIds">, tenantId: string, enabled: boolean): string | undefined {
  const page = useQueuePage({ ...q, view: "none", groupIds: [], cursor: undefined }, tenantId, enabled)
  if (!enabled || page.error || !page.data || page.isPlaceholderData) return undefined
  const total = describeTotal(page.data)
  return total.state === "unknown" ? undefined : total.text
}
