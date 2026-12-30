// TICK-1597 part 2: the sign-in step's WebKit retry (openSignIn in e2e/guards/stall.ts), in Chromium, Firefox and
// WebKit. Two small servers, one per origin as on the real stack: a console whose /portal sends the browser on to
// the provider, and a Keycloak stand-in that can hold that page request without ever answering it, which is what
// WebKit 327297 looks like from the test. The wait is 2 s here instead of 15 s, except where the default is tested.
import { readFileSync } from "node:fs"
import { createServer, type RequestListener, type ServerResponse } from "node:http"
import type { AddressInfo } from "node:net"
import type { Page } from "@playwright/test"

import { expect, SPEC, test as guarded } from "./guards/fixture.ts"
import { checkHar, loadContractFile, type Har } from "./guards/har.ts"
import { retryStalledLoads, withoutAbandoned } from "./guards/stall.ts"
import { signInRequester } from "./portal/stack.ts"

const STALL = 2_000
const USER = { username: "user@tenant.test", password: "stub-only" }
const AUTH = "/realms/nava/protocol/openid-connect/auth"

/** What the Keycloak stand-in does with the page request the console sends the browser on with. */
type Provider = "form" | "held-first" | "held-always" | "error" | "no-form"

interface SignInStack {
  url: string
  issuer: string
  provider: Provider
  /** How many times the browser asked for /portal before it was signed in, and for the provider's page. */
  hits: { portal: number; auth: number }
}

async function listen(handler: RequestListener) {
  const server = createServer(handler)
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve))
  return {
    url: `http://127.0.0.1:${(server.address() as AddressInfo).port}`,
    close: async () => {
      server.closeAllConnections()
      await new Promise<void>((resolve) => server.close(() => resolve()))
    },
  }
}

// No Cross-Origin-Opener-Policy here: the process switch it causes takes WebKit up to 2 s on a busy laptop, as long as the wait.
const html = (res: ServerResponse, status: number, body: string) =>
  void res.writeHead(status, { "content-type": "text/html" }).end(`<!doctype html><html lang="en"><title>page</title>${body}</html>`)

const test = guarded.extend<{ stack: SignInStack }>({
  stack: async ({}, use) => {
    const hits = { portal: 0, auth: 0 }
    const stack: SignInStack = { url: "", issuer: "", provider: "form", hits }
    const provider = await listen((req, res) => {
      const path = new URL(req.url ?? "/", "http://x").pathname
      if (path === AUTH) {
        hits.auth++
        if (stack.provider === "held-always" || (stack.provider === "held-first" && hits.auth === 1)) return // never answered
        if (stack.provider === "error") return html(res, 500, "<p>provider error</p>")
        if (stack.provider === "no-form") return html(res, 200, "<p>provider page</p>")
        return html(res, 200, '<form method="post" action="/realms/nava/login-actions/authenticate"><input id="username" name="username"><input id="password" name="password" type="password"><button id="kc-login">Sign in</button></form>')
      }
      if (path === "/realms/nava/login-actions/authenticate") return void res.writeHead(302, { location: `${stack.url}/portal?code=x` }).end()
      res.writeHead(404).end()
    })
    const app = await listen((req, res) => {
      const u = new URL(req.url ?? "/", "http://x")
      if (u.pathname === "/console/config.json") return void res.writeHead(200, { "content-type": "application/json" }).end("{}")
      if (u.pathname !== "/portal") return void res.writeHead(404).end()
      if (u.searchParams.has("code")) return html(res, 200, '<button data-testid="account-menu">Account</button>')
      hits.portal++
      // As the console does: read the runtime config, then leave for the provider with a one-time state.
      return html(res, 200, `<script>fetch("/console/config.json").then(() => location.assign("${provider.url}${AUTH}?state=one-time-" + Math.random()))</script>`)
    })
    stack.url = app.url
    stack.issuer = `${provider.url}/realms/nava`
    await use(stack)
    await app.close()
    await provider.close()
  },
  baseURL: async ({ stack }, use) => use(stack.url),
})
test.use({ stallMs: STALL })

/** A test that expects no sign-in form must not wait for it until the test's own timeout. */
const signInFails = async (page: Page) => {
  page.setDefaultTimeout(STALL * 3)
  return String(await signInRequester(page, USER).then(() => "signed in", (e: Error) => e))
}

test("a sign-in page that never answers is asked for once more in WebKit, and nowhere else", async ({ guard, stack, browserName }) => {
  guard.setOrigins(stack.url, stack.issuer)
  stack.provider = "held-first"
  if (browserName === "webkit") {
    await signInRequester(guard.page, USER)
    expect(stack.hits).toEqual({ portal: 2, auth: 2 })
    expect(guard.stalls).toHaveLength(1)
    expect(guard.stalls[0]).toContain("a sign-in page that never answers")
    expect(guard.stalls[0]).toContain(AUTH)
    expect(guard.stalls[0]).not.toContain("?")
    expect(guard.stalls[0]).not.toContain("one-time")
  } else {
    expect(await signInFails(guard.page)).toMatch(/Timeout/)
    expect(stack.hits).toEqual({ portal: 1, auth: 1 })
    expect(guard.stalls).toEqual([])
    await guard.page.goto("about:blank") // Chromium cannot run the guard's last checks on a page that is still leaving
  }
})

test("a sign-in page that answers is asked for once", async ({ guard, stack }) => {
  guard.setOrigins(stack.url, stack.issuer)
  await signInRequester(guard.page, USER)
  expect(stack.hits).toEqual({ portal: 1, auth: 1 })
  expect(guard.stalls).toEqual([])
})

test.describe("WebKit only", () => {
  test.skip(({ browserName }) => browserName !== "webkit", "the retry is WebKit only")

  test("a sign-in that stalls twice fails with a message that says so", async ({ guard, stack }) => {
    guard.setOrigins(stack.url, stack.issuer)
    stack.provider = "held-always"
    const error = await signInFails(guard.page)
    expect(error).toMatch(/sign-in.* stalled twice/)
    expect(error).not.toContain("one-time")
    expect(stack.hits).toEqual({ portal: 2, auth: 2 })
    expect(guard.stalls).toHaveLength(1)
  })

  for (const provider of ["error", "no-form"] as const)
    test(`a provider that answered (${provider}) is not asked again`, async ({ guard, stack }) => {
      guard.setOrigins(stack.url, stack.issuer)
      stack.provider = provider
      const error = await signInFails(guard.page)
      expect(error).toMatch(/Timeout/)
      expect(error).toContain("#username") // it failed where it does today: waiting for the form
      expect(stack.hits).toEqual({ portal: 1, auth: 1 })
      expect(guard.stalls).toEqual([])
    })

  // The canary walk on the real stack signs in on a page the guard did not make, so nothing configured it.
  test("a page outside the guard is retried too, after the default 15 s", async ({ page, stack }) => {
    stack.provider = "held-first"
    const started = Date.now()
    await signInRequester(page, USER)
    expect(Date.now() - started).toBeGreaterThanOrEqual(15_000)
    expect(stack.hits).toEqual({ portal: 2, auth: 2 })
  })

  test("the HAR check skips only the abandoned sign-in request: an off-contract call still fails it", async ({ browser, stack }, info) => {
    stack.provider = "held-first"
    const harPath = info.outputPath("sign-in-stall.har")
    const context = await browser.newContext({ baseURL: stack.url, recordHar: { path: harPath, content: "omit" } })
    const page = await context.newPage()
    const navigations = new Set<string>()
    context.on("request", (r) => void (r.isNavigationRequest() && navigations.add(r.url())))
    const abandoned: string[] = []
    retryStalledLoads(page, { stallMs: STALL, test: "har", log: () => {}, abandoned })
    await signInRequester(page, USER)
    await page.evaluate(async () => {
      /* eslint-disable-next-line no-restricted-globals -- the raw fetch CI-C1 exists to catch */
      await fetch("/internal/debug").catch(() => {})
    })
    await context.close()
    const har = JSON.parse(readFileSync(harPath, "utf8")) as Har
    expect(abandoned).toHaveLength(1)

    const auths = (h: Har) => h.log.entries.filter((e) => new URL(e.request.url).pathname === AUTH)
    const kept = withoutAbandoned(har, abandoned)
    expect(auths(har)).toHaveLength(2)
    expect(auths(kept)).toHaveLength(1)
    expect(auths(kept)[0]!.request.url).not.toBe(abandoned[0])
    expect(kept.log.entries).toHaveLength(har.log.entries.length - 1)

    const problems = checkHar(kept, loadContractFile(SPEC), { consoleOrigin: stack.url, issuer: stack.issuer, navigations })
    expect(problems).toHaveLength(1)
    expect(problems[0]).toContain("/internal/debug")
  })
})
