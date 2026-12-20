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
 * Call from the query and mutation caches' onError. On `tenant_suspended` it shows the notice and drops every
 * cached answer (after the current notification, so the cache is not cleared from inside its own callback).
 * Returns true when it handled the error.
 */
export function handleSuspension(error: unknown, drop: () => void): boolean {
  if (!isTenantSuspended(error)) return false
  markSuspended(error.detail)
  queueMicrotask(drop)
  return true
}
