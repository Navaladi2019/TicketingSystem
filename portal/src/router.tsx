// The page's few addresses, under /portal. History only: nothing is kept in the hash or the query.
import * as React from "react"

const BASE = "/portal"
const CHANGED = "nava:navigate"

export type Route = { name: "tickets" } | { name: "raise"; type: string | undefined } | { name: "ticket"; type: string; id: string } | { name: "claim" } | { name: "guestTicket" } | { name: "guestOpen" }

export function routeOf(pathname: string): Route {
  const [first, type, id] = pathname.replace(/^\/portal\/?/, "").split("/").map(decodeSafe)
  if (first === "raise") return { name: "raise", type: type || undefined }
  if (first === "tickets" && type && id) return { name: "ticket", type, id }
  if (first === "claim") return { name: "claim" }
  if (first === "guest" && type === "ticket") return { name: "guestTicket" }
  if (first === "guest" && type === "open") return { name: "guestOpen" }
  return { name: "tickets" }
}

function decodeSafe(part: string): string {
  try {
    return decodeURIComponent(part)
  } catch {
    return ""
  }
}

/** Where company sign-in starts in the browser. It reads only `connection` (ADR-017-E3 E3-1). */
export const startAddress = (connection: string) => `${BASE}/sso/start?connection=${encodeURIComponent(connection)}`

const COMPANY = ["consent", "done", "failed", "pending", "unreachable"] as const
export type CompanyPage = (typeof COMPANY)[number]

/** The fixed addresses a company sign-in comes back to (E3-4). */
export const companyPageOf = (pathname: string): CompanyPage | undefined => COMPANY.find((page) => pathname === `${BASE}/company/${page}`)

export const paths = {
  company: (page: CompanyPage) => `${BASE}/company/${page}`,
  tickets: () => `${BASE}/`,
  claim: () => `${BASE}/claim`,
  // Not /portal/guest: the API answers there.
  guestTicket: () => `${BASE}/guest/ticket`,
  guestOpen: () => `${BASE}/guest/open`,
  raise: (type?: string) => (type ? `${BASE}/raise/${encodeURIComponent(type)}` : `${BASE}/raise`),
  ticket: (type: string, id: string) => `${BASE}/tickets/${encodeURIComponent(type)}/${encodeURIComponent(id)}`,
}

export function navigate(to: string, replace = false) {
  window.history[replace ? "replaceState" : "pushState"](null, "", to)
  window.dispatchEvent(new Event(CHANGED))
}

export function usePathname(): string {
  return React.useSyncExternalStore(
    (onChange) => {
      window.addEventListener("popstate", onChange)
      window.addEventListener(CHANGED, onChange)
      return () => {
        window.removeEventListener("popstate", onChange)
        window.removeEventListener(CHANGED, onChange)
      }
    },
    () => window.location.pathname,
  )
}

export function Link({ to, onClick, ...props }: React.ComponentProps<"a"> & { to: string }) {
  return (
    <a
      {...props}
      href={to}
      onClick={(e) => {
        onClick?.(e)
        // A new tab or window is the browser's to open.
        if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
        e.preventDefault()
        navigate(to)
      }}
    />
  )
}
