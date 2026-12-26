import { createClient, createPortalClient } from "@nava/sdk"
import axe from "axe-core"
import { expect, vi } from "vitest"
import { render } from "vitest-browser-react"

import "../../src/styles.css"
import { App } from "../../src/App"
import { fake, type Route } from "./fake"

export async function open(routes: Record<string, Route>, path = "/portal/") {
  window.history.replaceState(null, "", path)
  const server = fake(routes)
  const baseUrl = window.location.origin
  const leave = vi.fn<(url: string, replace: boolean) => void>()
  const screen = await render(
    <App leave={leave} api={createClient({ baseUrl, cookie: true, fetch: server.fetch })} portal={createPortalClient({ baseUrl, fetch: server.fetch })} solve={async () => "1"} />,
  )
  return { server, screen, leave }
}

export const text = () => document.body.textContent ?? ""

/** WCAG 2.2 A and AA, on what is on screen now. */
export async function expectAccessible() {
  // Colours are measured once transitions have ended (a spinner and a skeleton never end).
  const ending = document.getAnimations().filter((a) => a.effect?.getComputedTiming().iterations !== Infinity)
  await Promise.all(ending.map((a) => a.finished.catch(() => undefined)))
  const result = await axe.run(document.body, { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"] } })
  expect(result.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(", ")}`)).toEqual([])
}
