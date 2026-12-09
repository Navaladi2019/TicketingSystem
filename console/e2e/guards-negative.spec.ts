// TICK-1378 acceptance: each console guard turns red on what it exists to catch. These run the real
// checkers on a real browser that was made to misbehave; they pass when the guard reports the breach.
// The air-gap guard's (CI-C10) negative tests are in test/airgap.test.mjs (it scans files, not a browser).
import { readFileSync } from "node:fs"
import { fileURLToPath } from "node:url"
import { expect, test, type Page } from "@playwright/test"

import { axeProblems } from "./guards/a11y.ts"
import { SPEC } from "./guards/fixture.ts"
import { checkHar, checkLogs, loadContractFile, type Har } from "./guards/har.ts"
import { secondTabDropped } from "./guards/session.ts"
import { checkStorage, dumpStorage } from "./guards/storage.ts"
import { startStub, TENANTS, type Stub } from "./stub-server.ts"

const dist = fileURLToPath(new URL("../dist", import.meta.url))
let stub: Stub | undefined
test.afterEach(() => void stub?.server.close())

async function signedIn(page: Page, s: Stub) {
  await page.goto(s.url + "/")
  await expect(page.getByTestId("account-menu")).toBeVisible()
}

test("CI-C1 turns red on a raw fetch to an unlisted path, an operator call and the display name in a URL or log", async ({ browser }, info) => {
  stub = await startStub({ dist })
  const harPath = info.outputPath("negative.har")
  const context = await browser.newContext({ recordHar: { path: harPath, content: "omit" } })
  const page = await context.newPage()
  const navigations = new Set<string>()
  context.on("request", (r) => void (r.isNavigationRequest() && navigations.add(r.url())))
  const logs: string[] = []
  page.on("console", (m) => logs.push(m.text()))
  await signedIn(page, stub)
  await page.evaluate(async (name) => {
    /* eslint-disable no-restricted-globals -- the raw fetch calls CI-C1 exists to catch */
    await fetch("/internal/debug").catch(() => {})
    // Claims to be a page load: CI-C1 decides navigations from the browser, not from this header.
    await fetch("/internal/page", { headers: { Accept: "text/html" } }).catch(() => {})
    await fetch("/api/v1/operator/tenants", { method: "POST" }).catch(() => {})
    await fetch(`/api/v1/me?who=${encodeURIComponent(name)}`).catch(() => {})
    /* eslint-enable no-restricted-globals */
    console.log(`tenant is ${name}`)
  }, TENANTS.acme.tenant_display_name)
  await context.close()
  const har = JSON.parse(readFileSync(harPath, "utf8")) as Har
  const problems = checkHar(har, loadContractFile(SPEC), { consoleOrigin: stub.url, issuer: `${stub.url}/realms/nava`, forbidden: [TENANTS.acme.tenant_display_name], navigations })
  expect(problems.some((p) => p.includes("/internal/debug") && p.includes("neither the bundle"))).toBe(true)
  expect(problems.some((p) => p.includes("/internal/page") && p.includes("neither the bundle"))).toBe(true)
  expect(problems.some((p) => p.includes("/api/v1/operator/tenants") && p.includes("operator API"))).toBe(true)
  expect(problems.some((p) => p.includes("/api/v1/me") && p.includes('carries "Acme Corp"'))).toBe(true)
  expect(checkLogs(logs, [TENANTS.acme.tenant_display_name])).toHaveLength(1)
  // The clean part of the same run passes: config.json, assets, the OIDC calls, /api/v1/me.
  expect(problems).toHaveLength(4)
})

test("CI-C3 turns red on a token written to sessionStorage, the PKCE record in localStorage, a cookie and IndexedDB", async ({ page }) => {
  stub = await startStub({ dist })
  await signedIn(page, stub)
  expect(checkStorage(await dumpStorage(page))).toEqual([])
  await page.evaluate(async () => {
    sessionStorage.setItem("nava.oidc.pending", JSON.stringify({ state: "s", verifier: "v", nonce: "n", expires: 1, access_token: "eyJhbGciOiJSUzI1NiJ9.eyJzdWIiOiJ4In0.c2ln" }))
    sessionStorage.setItem("token", "eyJhbGciOiJSUzI1NiJ9.eyJzdWIiOiJ4In0.c2ln")
    localStorage.setItem("nava.oidc.pending", "{}")
    document.cookie = "kc=eyJhbGciOiJSUzI1NiJ9.eyJzdWIiOiJ4In0.c2ln; path=/"
    await new Promise<void>((resolve) => {
      const r = indexedDB.open("cache", 1)
      r.onupgradeneeded = () => r.result.createObjectStore("q")
      r.onsuccess = () => {
        r.result.close()
        resolve()
      }
    })
  })
  const problems = checkStorage(await dumpStorage(page)).join("\n")
  expect(problems).toContain('sessionStorage: key "token" is not on the allowlist')
  expect(problems).toContain('sessionStorage: "token" holds a JWT-shaped value')
  expect(problems).toContain("nava.oidc.pending has fields [access_token, expires, nonce, state, verifier]")
  expect(problems).toContain("localStorage: the PKCE record may live only in sessionStorage")
  expect(problems).toContain('cookie "kc" holds a JWT-shaped value')
  expect(problems).toContain('IndexedDB "cache"')
})

test("CI-C4 turns red on a second tab that keeps its token", async ({ context }) => {
  stub = await startStub({ dist })
  const page = await context.newPage()
  await signedIn(page, stub)
  const deaf = await context.newPage()
  await deaf.addInitScript(() => {
    // A tab that never hears the logout: no BroadcastChannel at all.
    ;(window as unknown as { BroadcastChannel?: unknown }).BroadcastChannel = undefined
  })
  await signedIn(deaf, stub)
  await page.getByRole("button", { name: /account menu/ }).click()
  await page.getByRole("menuitem", { name: "Sign out" }).click()
  expect(await secondTabDropped(deaf, 2_000)).toEqual(["CI-C4: the second tab never showed the signed-out state after the first tab signed out"])
})

test("CI-C7 turns red on an axe violation", async ({ page }) => {
  stub = await startStub({ dist })
  await signedIn(page, stub)
  expect(await axeProblems(page)).toEqual([])
  await page.evaluate(() => {
    const b = document.createElement("button") // no accessible name: button-name, critical
    document.querySelector("main")?.append(b) ?? document.body.append(b)
  })
  expect((await axeProblems(page)).some((p) => p.startsWith("button-name (critical)"))).toBe(true)
})
