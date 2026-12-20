// A suspended organization (ADR-016 "What a suspension stops"): any API answer 403 with the problem code
// `tenant_suspended` replaces the whole console with one notice. Memory only. The only thing kept is the
// server's `detail` text: no tenant data, no reason.
import { useSyncExternalStore } from "react"
import { NavaProblem } from "@nava/sdk"

/** The problem code in api/errors.yaml. Matched on the code, never on the status alone. */
export const TENANT_SUSPENDED_CODE = "tenant_suspended"

export interface Suspension {
  detail: string
}

let current: Suspension | null = null
const listeners = new Set<() => void>()

function publish(next: Suspension | null) {
  current = next
  listeners.forEach((l) => l())
}

export function isTenantSuspended(error: unknown): error is NavaProblem {
  return error instanceof NavaProblem && error.status === 403 && error.code === TENANT_SUSPENDED_CODE
}

export function markSuspended(detail: string): void {
  publish({ detail })
}

export function clearSuspended(): void {
  if (current) publish(null)
}

export function getSuspension(): Suspension | null {
  return current
}

export function useSuspension(): Suspension | null {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l)
      return () => void listeners.delete(l)
    },
    () => current,
  )
}

/**
 * The one place the code is detected: wrap the `fetch` the SDK sends every request through (createApi), so
 * a query, a mutation and a direct call (a ticket save, an access check) all show the notice. Reads a clone,
 * so the SDK still reads the problem body. On `tenant_suspended` it shows the notice and calls `drop` (the
 * query cache's clear) after the current task.
 */
export function suspensionAware(inner: typeof globalThis.fetch, drop: () => void): typeof globalThis.fetch {
  return async (input, init) => {
    const res = await inner(input, init)
    if (res.status === 403) {
      try {
        const problem = (await res.clone().json()) as { code?: unknown; detail?: unknown }
        if (problem.code === TENANT_SUSPENDED_CODE) {
          markSuspended(typeof problem.detail === "string" ? problem.detail : "")
          queueMicrotask(drop)
        }
      } catch {
        // not a problem body: an ordinary 403
      }
    }
    return res
  }
}
