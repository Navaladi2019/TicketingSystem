// TICK-1597 part 3: the WebKit page-load retry in the real-stack canary walk (canary/walk-all.ts), in Chromium,
// Firefox and WebKit. A small server stands in for the console and Keycloak and can leave chosen page loads
// unanswered, which is what WebKit 327297 looks like from the test. The wait is 5 s here instead of 15 s: the walk
// re-sends every request, so an answered load can take a few seconds on a busy machine.
import { randomUUID } from "node:crypto"
import { createServer } from "node:http"
import type { AddressInfo } from "node:net"
import { expect, test as base, type Page, type Route } from "@playwright/test"

import type { Canary, Screen } from "./canary/harness.ts"
import { walkAll } from "./canary/walk-all.ts"

const STALL = 5_000
const AUTH = "/realms/nava/protocol/openid-connect/auth"
const LOGIN = "/realms/nava/login-actions/authenticate"

interface Stack {
  url: string
  canary: Canary
  /** Page loads to leave unanswered, as "path#n": the nth request for that path. "path#*" is every one. */
  held: Set<string>
  /** Page loads whose HTML carries CANARY-M, the same way. */
  leaks: Set<string>
  hits: Map<string, number>
}

const test = base.extend<{ stack: Stack }>({
  stack: async ({}, use) => {
    const canary: Canary = { type: "canary", recordId: randomUUID(), maskedKey: "secret", visibleKey: "visible", masked: `CANARY-M-${randomUUID()}`, visible: `CANARY-V-${randomUUID()}` }
    const stack: Stack = { url: "", canary, held: new Set(), leaks: new Set(), hits: new Map() }
    const server = createServer((req, res) => {
      const u = new URL(req.url ?? "/", "http://x")
      const signedIn = /session=1/.test(req.headers.cookie ?? "")
      const html = (body: string) => void res.writeHead(200, { "content-type": "text/html" }).end(`<!doctype html><html lang="en"><title>page</title>${body}</html>`)
      if (u.pathname === LOGIN) return void res.writeHead(302, { location: "/portal", "set-cookie": "session=1; Path=/" }).end()
      if (u.pathname === AUTH) return html(`<form method="post" action="${LOGIN}"><input id="username" name="username"><input id="password" name="password" type="password"><button id="kc-login">Sign in</button></form>`)
      if (!["/portal", "/portal/one", "/workspace/one"].includes(u.pathname)) return void res.writeHead(404).end()
      const n = (stack.hits.get(u.pathname) ?? 0) + 1
      stack.hits.set(u.pathname, n)
      const on = (s: Set<string>) => s.has(`${u.pathname}#${n}`) || s.has(`${u.pathname}#*`)
      if (on(stack.held)) return // never answered
      if (!signedIn) return html(`<script>location.assign("${AUTH}?state=one-time")</script>`)
      html(`<button data-testid="account-menu">Account</button><p>${canary.visible}</p>${on(stack.leaks) ? `<p>${canary.masked}</p>` : ""}`)
    })
    await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve))
    stack.url = `http://127.0.0.1:${(server.address() as AddressInfo).port}`
    await use(stack)
    server.closeAllConnections()
    await new Promise<void>((resolve) => server.close(() => resolve()))
  },
  baseURL: async ({ stack }, use) => use(stack.url),
})

/** Every screen the walk ran the steps of, in order. */
const stepped: string[] = []
test.beforeEach(() => void stepped.splice(0))
test.setTimeout(120_000)
const screen = (path: string): Screen => ({
  name: path,
  path,
  steps: async (page) => {
    stepped.push(path)
    // WebKit never reports network idle under the walk's route, so checkScreen would wait its full 15 s on every screen.
    page.waitForLoadState = async () => {}
    await expect(page.getByTestId("account-menu")).toBeVisible()
  },
})

async function run(page: Page, stack: Stack) {
  const lines: string[] = []
  // A load that is not retried must not wait for the test's own timeout.
  page.setDefaultNavigationTimeout(STALL * 3)
  const result = await walkAll(page.context().browser()!, page, stack.canary, {
    portal: [screen("/portal/one")],
    staff: [screen("/workspace/one")],
    admin: { username: "admin@tenant.test", password: "stub-only" },
    stall: { stallMs: STALL, log: (l) => void lines.push(l) },
  }).catch((e: Error) => String(e))
  return { result, lines }
}

test("a first load of /portal that never answers is opened once more in WebKit, and nowhere else", async ({ page, stack, browserName }) => {
  stack.held.add("/portal#1")
  const { result, lines } = await run(page, stack)
  if (browserName === "webkit") {
    expect(result).toEqual([])
    expect(stepped).toEqual(["/portal/one", "/workspace/one"])
    expect(lines).toHaveLength(1)
    expect(lines[0]).toContain("a first load of /portal that never answers")
    expect(lines[0]).toMatch(/path: \/portal$/)
  } else {
    expect(result).toMatch(/Timeout/)
    expect(stack.hits.get("/portal")).toBe(1)
    expect(lines).toEqual([])
  }
})

test("a walk with no stall opens nothing twice", async ({ page, stack }) => {
  const { result, lines } = await run(page, stack)
  expect(result).toEqual([])
  expect(lines).toEqual([])
  expect(stack.hits.get("/portal/one")).toBe(1)
  expect(stack.hits.get("/workspace/one")).toBe(1)
})

test.describe("WebKit only", () => {
  test.skip(({ browserName }) => browserName !== "webkit", "the retry is WebKit only")

  // The failure of run 52694304709. The requester opens /portal twice (signed out, then signed in), so the admin's first is the third.
  test("the admin's first load of /portal is retried too", async ({ page, stack }) => {
    stack.held.add("/portal#3")
    const { result, lines } = await run(page, stack)
    expect(result).toEqual([])
    expect(stepped).toEqual(["/portal/one", "/workspace/one"])
    expect(lines).toHaveLength(1)
  })

  test("a /portal that stalls twice fails with a message that says so", async ({ page, stack }) => {
    stack.held.add("/portal#*")
    const { result, lines } = await run(page, stack)
    expect(result).toMatch(/\/portal stalled twice/)
    expect(stack.hits.get("/portal")).toBe(2)
    expect(lines).toHaveLength(1)
  })

  test("a screen that stalls twice fails with a message that says so", async ({ page, stack }) => {
    stack.held.add("/workspace/one#*")
    const { result } = await run(page, stack)
    expect(result).toMatch(/\/workspace\/one stalled twice/)
    expect(stack.hits.get("/workspace/one")).toBe(2)
  })

  test("a screen's abandoned load is no unread body, and every screen is still checked", async ({ page, stack }) => {
    stack.held.add("/portal/one#1")
    const { result, lines } = await run(page, stack)
    expect(result).toEqual([])
    expect(stepped).toEqual(["/portal/one", "/workspace/one"])
    expect(lines).toHaveLength(1)
  })

  test("the load that replaces an abandoned one is still checked", async ({ page, stack }) => {
    stack.held.add("/portal/one#1")
    stack.leaks.add("/portal/one#2")
    const { result } = await run(page, stack)
    expect(result).toContainEqual(expect.stringMatching(/screen \/portal\/one: CANARY-M \(plain\) in the response body/))
    expect(result).toContainEqual(expect.stringMatching(/screen \/portal\/one: CANARY-M in the DOM/))
  })

  // What the bug does on the real stack: the server answers and the walk reads the body, but WebKit never takes the answer.
  test("an answer WebKit never took does not block the walk, and its body is still checked", async ({ page, stack }) => {
    stack.leaks.add("/portal/one#1")
    let stuck = 0
    const route = page.route.bind(page)
    page.route = (url, handler, options) =>
      route(url, (r: Route, request) => {
        if (stuck === 0 && request.isNavigationRequest() && request.url().endsWith("/portal/one")) {
          stuck++
          r.fulfill = () => new Promise<void>(() => {})
        }
        return handler(r, request)
      }, options)
    const { result, lines } = await run(page, stack)
    expect(stuck).toBe(1)
    expect(lines).toHaveLength(1)
    expect(stepped).toEqual(["/portal/one", "/workspace/one"])
    expect(result).toEqual([expect.stringMatching(/screen \/portal\/one: CANARY-M \(plain\) in the response body/)])
  })
})
