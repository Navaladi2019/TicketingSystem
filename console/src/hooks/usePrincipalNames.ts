import { useQueries } from "@tanstack/react-query"
import { PRINCIPALS_MAX_IDS } from "@nava/sdk"

import { useApi } from "~/api/context"
import { useT, type Translate } from "~/i18n/i18n"
import { safeLabel, shortId } from "./names"

export function chunk<T>(items: readonly T[], size: number): T[][] {
  const out: T[][] = []
  for (let i = 0; i < items.length; i += size) out.push(items.slice(i, i + size))
  return out
}

/** "User" + short id: a `null` name, and an id that did not resolve, both read this way. */
export function nameOrFallback(t: Translate, id: string, name: string | null | undefined): string {
  return safeLabel(name) || t("principal.unnamed", { shortId: shortId(id) })
}

/**
 * Names for principal ids, batched at most 100 per `GET /principals`. Ids repeat freely: they are
 * de-duplicated first. `nameOf` is safe to call for any id, resolved or not.
 */
export function usePrincipalNames(ids: readonly string[], tenantId: string) {
  const api = useApi()
  const t = useT()
  const unique = [...new Set(ids)].sort()
  const results = useQueries({
    queries: chunk(unique, PRINCIPALS_MAX_IDS).map((batch) => ({
      // The tenant is part of the key: a switch also clears the cache, but never rely on one guard.
      queryKey: ["principals", tenantId, batch],
      queryFn: () => api.principals.list(batch),
      staleTime: 5 * 60_000,
    })),
  })
  const resolved = new Map<string, string | null>()
  for (const r of results) for (const p of r.data ?? []) resolved.set(p.id, p.display_name)
  return {
    isPending: results.some((r) => r.isPending),
    nameOf: (id: string) => nameOrFallback(t, id, resolved.get(id)),
  }
}
