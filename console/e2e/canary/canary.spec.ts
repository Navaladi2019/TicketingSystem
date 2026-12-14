// CI-C5, the browser canary check for field masks (ADR-013 D5, TICK-1379), on the canary build
// (dist-canary, `vite build --mode canary`) against the stub stack. The two negative fixtures and the
// production-bundle check are permanent red-path tests: each must keep turning the check red.
// internal/tenancy/isolation registers these titles as Browser paths; renaming one fails
// TestBrowserPathsExist.
import { fileURLToPath } from "node:url"
import { expect, test } from "@playwright/test"

import { startStub, type Stub } from "../stub-server.ts"
import { canaryRouteHits } from "./bundle.ts"
import { encodings, registeredScreens, seedCanary, unreadable, walk } from "./harness.ts"
import "./screens.ts"
import { stubCanaryStack, type CategoryMask, type Fixture } from "./stub-stack.ts"

const dist = fileURLToPath(new URL("../../dist", import.meta.url))
const distCanary = fileURLToPath(new URL("../../dist-canary", import.meta.url))

let stub: Stub | undefined
test.afterEach(() => void stub?.server.close())

async function run(page: import("@playwright/test").Page, fixture: Fixture, mask?: CategoryMask) {
  // A red fixture waits out each screen's 5 s assertions: three portal screens and the test-only route take a while.
  test.setTimeout(120_000)
  const stack = stubCanaryStack(fixture, mask)
  const c = await seedCanary(stack)
  stub = await startStub({ dist: distCanary, api: stack.api, me: { groups: ["11111111-1111-4111-8111-111111111111"], group_paths: [{ id: "11111111-1111-4111-8111-111111111111", path: "service-desk" }] } })
  await page.goto(stub.url + "/")
  await expect(page.getByTestId("account-menu")).toBeVisible() // signed in, so the walk opens screens directly
  // Playwright resolves screen paths against baseURL; the stub picks its port at start.
  // The screens of a type with categories need the stub's type with categories, and the others the one without.
  const screens = registeredScreens().filter((s) => s.name.startsWith("categories:") === (mask !== undefined)).map((s) => ({ ...s, path: (x: typeof c) => stub!.url + (typeof s.path === "function" ? s.path(x) : s.path) }))
  return { c, violations: await walk(page, c, screens) }
}

test("CI-C5 canary: the masked role's walk is green", async ({ page }) => {
  const { violations } = await run(page, "masked")
  expect(violations).toEqual([])
})

test("CI-C5 canary red path: mask removed turns the walk red", async ({ page }) => {
  const { violations } = await run(page, "mask removed")
  expect(violations.some((v) => v.includes("CANARY-M") && v.includes("in the DOM"))).toBe(true)
  expect(violations.some((v) => v.includes("CANARY-M") && v.includes("response body"))).toBe(true)
  expect(violations.some((v) => v.includes("key secret") && v.includes("record response"))).toBe(true)
  expect(violations.some((v) => v.includes("audit entry"))).toBe(true)
})

test("CI-C5 canary red path: mask removed turns each workspace screen red (S48)", async ({ page }) => {
  const { violations } = await run(page, "mask removed")
  for (const screen of ["workspace: queue (S48)", "workspace: new ticket (S48)", "workspace: ticket (S48)", "workspace: queue, No group view (S76)"]) {
    expect(violations.some((v) => v.includes(screen) && v.includes("CANARY-M")), screen).toBe(true)
  }
})

test("CI-C5 canary red path: record not loaded turns the walk red", async ({ page }) => {
  const { violations } = await run(page, "record not loaded")
  expect(violations.some((v) => v.includes("CANARY-V is not on the screen"))).toBe(true)
  expect(violations.some((v) => v.includes("CANARY-M"))).toBe(false) // red for the positive control alone
})

test("CI-C5 canary red path: a failed record call alone turns the walk red", async ({ page }) => {
  const { violations } = await run(page, "record get fails")
  expect(violations.some((v) => v.includes("steps failed") && v.includes("canary-record shows CANARY-V"))).toBe(true)
  expect(violations.some((v) => v.includes("canary-history") || v.includes("canary-audit"))).toBe(false) // they still loaded
  expect(violations.some((v) => v.includes("CANARY-M"))).toBe(false)
})

test("CI-C5 canary: the production bundle has no test-only route, and the check is red on the canary build", () => {
  expect(canaryRouteHits(dist)).toEqual([])
  expect(canaryRouteHits(distCanary).length).toBeGreaterThan(0)
})

test("CI-C5 canary: the walk catches every encoding of CANARY-M", () => {
  const m = "CANARY-M-00000000-0000-4000-8000-000000000001"
  const e = encodings(m)
  expect(e).toContain(m)
  expect(e).toContain("%43%41%4E%41%52%59" + [...m.slice(6)].map((ch) => "%" + ch.charCodeAt(0).toString(16).toUpperCase().padStart(2, "0")).join(""))
  expect(e.some((x) => x.startsWith("\u0043\u0041"))).toBe(true)
  expect(e).toContain(Buffer.from(m).toString("base64").replace(/=+$/, ""))
})

test("CI-C5 canary (N2): an audit `remove` op on the masked path with no value stays green", async ({ page }) => {
  const { violations } = await run(page, "remove op")
  expect(violations).toEqual([])
})

test("CI-C5 canary (N3): the walk catches CANARY-M inside a JWT-like segment at any byte offset", () => {
  const m = "CANARY-M-00000000-0000-4000-8000-000000000001"
  const e = encodings(m)
  for (const lead of ['{"k":"', '{"k1":"', '{"key":"']) {
    // 6, 7 and 8 bytes of lead-in: the value sits at offset 0, 1 and 2 of its base64 group
    const segment = `h.${Buffer.from(lead + m + '"}').toString("base64url")}.s`
    expect(e.some((x) => segment.includes(x)), `lead-in ${lead}`).toBe(true)
    const std = Buffer.from(lead + m + '"}').toString("base64")
    expect(e.some((x) => std.includes(x)), `base64, lead-in ${lead}`).toBe(true)
  }
})

test("CI-C5 canary (N4): a response body that cannot be read is a violation unless the status is 3xx", () => {
  expect(unreadable({ status: 200, body: null })).toBe(true)
  expect(unreadable({ status: 500, body: null })).toBe(true)
  expect(unreadable({ status: 302, body: null })).toBe(false)
  expect(unreadable({ status: 200, body: "" })).toBe(false)
})

test("CI-C5 canary (N4): a response whose fetch failed is a violation through checkScreen", async ({ page }) => {
  const { violations } = await run(page, "history fetch fails")
  expect(violations.some((v) => v.includes("body of") && v.includes("/history") && v.includes("unreadable"))).toBe(true)
})

test("CI-C5 canary (N4): a response reached by a redirect is read, so CANARY-M behind it is caught", async ({ page }) => {
  const { violations } = await run(page, "history redirect leak")
  expect(violations.some((v) => v.includes("CANARY-M") && v.includes("history-moved"))).toBe(true)
})

test("CI-C5 canary: mask removed turns the submitted raise form red (the POST /records response is read)", async ({ page }) => {
  const { violations } = await run(page, "mask removed")
  expect(violations.some((v) => v.includes("raise a request") && v.includes("CANARY-M") && v.includes("response body"))).toBe(true)
})

// S60 (TICK-1467): the forms of a type with categories. The entity-type response is configuration and names every field,
// masked or not, as `schema` does: it is exempt. No other response and no page may name what the role cannot read.
for (const [mask, what] of [["field", "the category field"], ["category", "the category"]] as const) {
  test(`CI-C5 canary (S60): with ${what} masked, the walk of the category forms is green`, async ({ page }) => {
    const { violations } = await run(page, "masked", mask)
    expect(violations).toEqual([])
  })

  test(`CI-C5 canary (S60) red path: the mask on ${what} removed turns each category form red`, async ({ page }) => {
    const { violations } = await run(page, "mask removed", mask)
    for (const screen of ["portal raise form", "workspace new ticket", "workspace ticket"]) {
      expect(violations.some((v) => v.includes(screen) && v.includes("CANARY-M")), screen).toBe(true)
    }
    expect(violations.some((v) => v.includes("field secret in the DOM"))).toBe(true)
    if (mask === "category") expect(violations.some((v) => v.includes("field canary_category in the response body"))).toBe(true)
  })
}
