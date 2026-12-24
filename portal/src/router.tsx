// The page's few addresses, under /portal. History only: nothing is kept in the hash or the query.
import * as React from "react"

const BASE = "/portal"
const CHANGED = "nava:navigate"

export type Route = { name: "tickets" } | { name: "raise"; type: string | undefined } | { name: "ticket"; type: string; id: string }

export function routeOf(pathname: string): Route {
  const [first, type, id] = pathname.replace(/^\/portal\/?/, "").split("/").map(decodeSafe)
  if (first === "raise") return { name: "raise", type: type || undefined }
  if (first === "tickets" && type && id) return { name: "ticket", type, id }
  return { name: "tickets" }
}

function decodeSafe(part: string): string {
  try {
    return decodeURIComponent(part)
  } catch {
    return ""
  }
}

export const paths = {
  tickets: () => `${BASE}/`,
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
