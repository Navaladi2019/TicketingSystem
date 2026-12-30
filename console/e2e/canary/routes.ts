// Every console route has a canary screen, or a reason it has none (TICK-1389, CI-C5 final). The route table is
// read from the router's source (src/routes/router.tsx), so a route added there without a registerScreen call, and
// without an entry below, turns `CI-C5 canary: every console route has a canary screen or a reason` red.
//
// `extras.routes` (router.tsx) is not audited: only the drafts build passes it (src/drafts, `vite build --mode drafts`),
// which nava-core never serves, and `npm run check:drafts` keeps those routes out of dist.
import { readFileSync } from "node:fs"
import { fileURLToPath } from "node:url"

import type { Canary, Screen } from "./harness.ts"

const ROUTER = fileURLToPath(new URL("../../src/routes/router.tsx", import.meta.url))

/**
 * Routes that load no record data, so they cannot show CANARY-V and the walk's positive control would fail them.
 * One line each: why the route carries no record. A route here that gets a screen, or leaves the router, is stale
 * and turns the audit red too.
 */
export const NO_RECORD_ROUTES: Readonly<Record<string, string>> = {
  "/": "redirects to /portal; renders nothing",
  "/portal/raise": "the type picker: type names and keys only",
  "/admin": "the entity types list: type names, keys and prefixes only",
  "/admin/types/new": "a form of typed-in values and the starting definition",
  "/admin/theme": "the tenant's brand theme and a sample picture of fixed text: configuration, no record",
  "/admin/types/$key/edit": "the type's definition, not a record",
  "/admin/settings/two-person": "one on/off setting and the pending request's status and expiry: configuration, no record",
  "/admin/types/$key/access": "the policy's rules, mask field names and group ids, and an explainer that reads no record's data",
  "/admin/workflows": "workflow names, triggers, versions and states, record types' schemas and team names: configuration, no record",
  "/admin/workflows/$key": "a workflow's definition, record types' schemas and team names; its check adds only counts of records and runs",
}

/** The paths of the route table, in source order. */
export function consoleRoutes(source = readFileSync(ROUTER, "utf8")): string[] {
  const out = [...source.matchAll(/createRoute\(\{[^]*?\bpath:\s*"([^"]+)"/g)].map((m) => m[1]!)
  if (out.length === 0) throw new Error("canary: no route found in router.tsx, so the audit proves nothing")
  return out
}

const sample: Canary = { type: "canary", recordId: "00000000-0000-4000-8000-000000000000", maskedKey: "secret", visibleKey: "visible", masked: "CANARY-M-x", visible: "CANARY-V-x" }

/** Whether the console path `path` (query and hash dropped) is an instance of the route pattern `route`. */
export function matches(route: string, path: string): boolean {
  const p = path.replace(/[?#].*$/, "")
  const re = new RegExp("^" + route.split("/").map((seg) => (seg.startsWith("$") ? "[^/]+" : seg.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"))).join("/") + "/?$")
  return re.test(p)
}

/**
 * What is wrong with the coverage: routes with no screen and no reason, and stale reasons. An empty list is a pass.
 * A screen covers the route its path is an instance of; a literal route (/admin/types/new) wins over a pattern
 * (/admin/types/$key), as in the router.
 */
export function coverageGaps(routes: readonly string[], screens: readonly Pick<Screen, "name" | "path">[], allow: Readonly<Record<string, string>> = NO_RECORD_ROUTES): string[] {
  const covered = new Set<string>()
  for (const s of screens) {
    const path = typeof s.path === "function" ? s.path(sample) : s.path
    const hits = routes.filter((r) => matches(r, path))
    const literal = hits.filter((r) => !r.includes("$"))
    const route = (literal.length ? literal : hits)[0]
    if (route) covered.add(route)
  }
  const out: string[] = []
  for (const r of routes) {
    if (!covered.has(r) && !(r in allow)) out.push(`route ${r} has no canary screen: register one in screens.ts, or add it to NO_RECORD_ROUTES with the reason it carries no record`)
    if (covered.has(r) && r in allow) out.push(`route ${r} has a canary screen and is also in NO_RECORD_ROUTES: remove the stale entry`)
  }
  for (const r of Object.keys(allow)) if (!routes.includes(r)) out.push(`NO_RECORD_ROUTES names ${r}, which is not a route`)
  return out
}
