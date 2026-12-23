// Plain-text formatting for the tenant screens. Everything here returns text; React escapes it when drawn.

/** `2026-12-20 14:10`, in UTC, as the design shows it. */
export function formatUtc(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toISOString().slice(0, 16).replace("T", " ")
}

/** Age of a provisioning row: `2h 05m`, `3d 4h`, `12m`. */
export function formatAge(iso: string, now: number): string {
  const ms = now - new Date(iso).getTime()
  if (!Number.isFinite(ms) || ms < 0) return "0m"
  const mins = Math.floor(ms / 60_000)
  const days = Math.floor(mins / 1440)
  const hours = Math.floor((mins % 1440) / 60)
  const m = mins % 60
  if (days > 0) return `${days}d ${hours}h`
  if (hours > 0) return `${hours}h ${String(m).padStart(2, "0")}m`
  return `${m}m`
}

/** The first eight characters of an id, then an ellipsis, then the last four. */
export function shortId(id: string): string {
  return id.length > 14 ? `${id.slice(0, 8)}…${id.slice(-4)}` : id
}

/** The domain an operator types to suspend: the first of the tenant's domains, else its id (the API compares in lower case). */
export function confirmTarget(t: { id: string; domains: string[] }): string {
  return t.domains[0] ?? t.id
}

/** A name shown as plain text; null or blank is the design's "Unnamed customer" (the caller supplies that text). */
export function nameOrNull(name: string | null | undefined): string | null {
  return name && name.trim() !== "" ? name : null
}

/** An audit entry's actor: `operator:<id>` has a copy button; `onboarding` has none. */
export function actorHasId(actor: string): boolean {
  return actor.startsWith("operator:")
}

export const REFERENCE_PATTERN = /^[A-Za-z0-9._/-]{1,64}$/

export const SUSPEND_REASONS = ["nonpayment", "security", "customer_request", "other"] as const
export const REACTIVATE_REASONS = ["payment_received", "incident_resolved", "customer_request", "other"] as const

/** Domains typed in one box: comma, space or newline separated, lower-cased, no repeats. */
export function parseDomains(text: string): string[] {
  return [...new Set(text.split(/[\s,;]+/).map((d) => d.trim().toLowerCase()).filter(Boolean))]
}
