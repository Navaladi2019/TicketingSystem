// The production-bundle check (ADR-013 D5, TICK-1379): the test-only canary route must never ship.
// consolebundle.Check refuses the same marker when nava-core embeds or serves a bundle.
import { readdirSync, readFileSync } from "node:fs"
import { join, relative } from "node:path"

/** In every file of the canary route (src/canary/route.tsx); kept equal to consolebundle.CanaryRouteMarker. */
export const CANARY_ROUTE_MARKER = "nava-canary-test-route"
/** The route's path, in the bundle only if the route is. */
export const CANARY_ROUTE_PATH = "/__canary/"

/** The files of a vite build that hold the canary route; empty for a production build. */
export function canaryRouteHits(dist: string): string[] {
  const walk = (dir: string): string[] =>
    readdirSync(dir, { withFileTypes: true }).flatMap((e) => (e.isDirectory() ? walk(join(dir, e.name)) : [join(dir, e.name)]))
  const files = walk(dist)
  if (files.length === 0) throw new Error(`canary: ${dist} is empty, so the check proves nothing`)
  return files
    .filter((f) => {
      const text = readFileSync(f, "latin1")
      return text.includes(CANARY_ROUTE_MARKER) || text.includes(CANARY_ROUTE_PATH)
    })
    .map((f) => relative(dist, f))
}
