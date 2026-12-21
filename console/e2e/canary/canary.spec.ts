// CI-C5, the browser canary check for field masks (ADR-013 D5, TICK-1379, TICK-1389), on the production build
// (dist, the bundle nava-core serves) against the stub stack. The two negative fixtures, the route audit and the
// production-bundle check are permanent red-path tests: each must keep turning the check red.
// internal/tenancy/isolation registers these titles as Browser paths; renaming one fails
// TestBrowserPathsExist.
import { mkdtempSync, writeFileSync } from "node:fs"
import { tmpdir } from "node:os"
import { join } from "node:path"
import { fileURLToPath } from "node:url"
import { deflateRawSync, gzipSync } from "node:zlib"
import { expect, test } from "@playwright/test"

import { startStub, type Stub } from "../stub-server.ts"
import { canaryRouteHits } from "./bundle.ts"
import { downloadText, encodings, registeredScreens, seedCanary, unreadable, walk } from "./harness.ts"
import { consoleRoutes, coverageGaps } from "./routes.ts"
import "./screens.ts"
import { stubCanaryStack, type CategoryMask, type Fixture } from "./stub-stack.ts"

const dist = fileURLToPath(new URL("../../dist", import.meta.url))

let stub: Stub | undefined
test.afterEach(() => void stub?.server.close())

async function run(page: import("@playwright/test").Page, fixture: Fixture, mask?: CategoryMask) {
  // A red fixture waits out each screen's 5 s assertions, and the audit screen looks for its entry for 30 s.
  test.setTimeout(240_000)
  const stack = stubCanaryStack(fixture, mask)
  const c = await seedCanary(stack)
  stub = await startStub({ dist, api: stack.api, me: { groups: ["11111111-1111-4111-8111-111111111111"], group_paths: [{ id: "11111111-1111-4111-8111-111111111111", path: "service-desk" }, { id: "22222222-2222-4222-8222-222222222222", path: "admins" }] } })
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

test("CI-C5 canary red path: mask removed turns every registered screen red", async ({ page }) => {
  const { violations } = await run(page, "mask removed")
  // The type's Fields and Categories tabs read the type's definition, never a record, so a server that forgets a record mask cannot reach them.
  for (const { name } of registeredScreens().filter((s) => !["admin: entity type, fields (S49)", "admin: entity type, categories (S61)"].includes(s.name) && !s.name.startsWith("categories:"))) {
    expect(violations.some((v) => v.includes(`screen ${name}:`) && v.includes("CANARY-M")), name).toBe(true)
  }
  // The export body, in both formats (TICK-1389): the harness reads each download.
  expect(violations.filter((v) => v.includes("CANARY-M in the download")).length).toBe(2)
})

test("CI-C5 canary red path: record not loaded turns the walk red", async ({ page }) => {
  const { violations } = await run(page, "record not loaded")
  expect(violations.some((v) => v.includes("CANARY-V is not on the screen"))).toBe(true)
  expect(violations.some((v) => v.includes("CANARY-M"))).toBe(false) // red for the positive control alone
})

test("CI-C5 canary red path: a failed record call alone turns the walk red", async ({ page }) => {
  // Only GET /records/{type}/{id} fails: the lists, history, comments and audit still carry CANARY-V. Each record
  // screen checks its details part on its own (eachShows), so neither screen passes on another part's CANARY-V.
  const { violations } = await run(page, "record get fails")
  expect(violations.some((v) => v.includes("screen portal: request view (S47): steps failed") && v.includes("request-details"))).toBe(true)
  expect(violations.some((v) => v.includes("screen workspace: ticket (S48): steps failed") && v.includes("ticket-details"))).toBe(true)
  // The screens that never read that one record stay green.
  for (const name of ["portal: my requests (S47)", "workspace: queue (S48)", "admin: audit log and export (S49)"]) expect(violations.some((v) => v.includes(`screen ${name}:`)), name).toBe(false)
  expect(violations.some((v) => v.includes("CANARY-M"))).toBe(false)
})

test("CI-C5 canary: the production bundle has no test-only route, and the check is red on the canary build", () => {
  // TICK-1389 retired the test-only route: no build has it now. The check stays, so it cannot come back unseen;
  // its red path is a bundle that holds the marker.
  expect(canaryRouteHits(dist)).toEqual([])
  const bad = mkdtempSync(join(tmpdir(), "canary-bundle-"))
  writeFileSync(join(bad, "index-1234abcd.js"), `const r="nava-canary-test-route"`)
  expect(canaryRouteHits(bad)).toEqual(["index-1234abcd.js"])
})

// TICK-1389: every console route has a canary screen or a one-line reason it carries no record.
test("CI-C5 canary: every console route has a canary screen or a reason", () => {
  const routes = consoleRoutes()
  expect(routes.length).toBeGreaterThanOrEqual(14)
  expect(coverageGaps(routes, registeredScreens())).toEqual([])
})

test("CI-C5 canary red path: a route added without a canary screen turns the audit red", () => {
  const routes = [...consoleRoutes(), "/workspace/reports/$type"]
  expect(coverageGaps(routes, registeredScreens())).toEqual([expect.stringContaining("route /workspace/reports/$type has no canary screen")])
  // Read from source the same way: a new createRoute in router.tsx is found.
  const src = `createRoute({ getParentRoute: () => root, path: "/portal" })\ncreateRoute({\n  getParentRoute: () => root,\n  path: "/admin/reports",\n  component: X })`
  expect(consoleRoutes(src)).toEqual(["/portal", "/admin/reports"])
  // A stale reason is red too.
  expect(coverageGaps(["/portal"], [{ name: "p", path: "/portal" }], { "/portal": "x", "/gone": "y" })).toEqual([
    expect.stringContaining("route /portal has a canary screen and is also in NO_RECORD_ROUTES"),
    expect.stringContaining("NO_RECORD_ROUTES names /gone"),
  ])
})

/** A zip archive of `files`, each deflated (method 8), with a central directory: what an xlsx is. */
function zip(files: Record<string, string>): Buffer {
  const locals: Buffer[] = []
  const centrals: Buffer[] = []
  let offset = 0
  for (const [name, text] of Object.entries(files)) {
    const n = Buffer.from(name)
    const data = deflateRawSync(Buffer.from(text))
    const l = Buffer.alloc(30)
    l.writeUInt32LE(0x04034b50, 0); l.writeUInt16LE(8, 8); l.writeUInt32LE(data.length, 18); l.writeUInt16LE(n.length, 26)
    const c = Buffer.alloc(46)
    c.writeUInt32LE(0x02014b50, 0); c.writeUInt16LE(8, 10); c.writeUInt32LE(data.length, 20); c.writeUInt16LE(n.length, 28); c.writeUInt32LE(offset, 42)
    locals.push(l, n, data)
    centrals.push(c, n)
    offset += 30 + n.length + data.length
  }
  const cd = Buffer.concat(centrals)
  const end = Buffer.alloc(22)
  end.writeUInt32LE(0x06054b50, 0); end.writeUInt16LE(Object.keys(files).length, 8); end.writeUInt16LE(Object.keys(files).length, 10); end.writeUInt32LE(cd.length, 12); end.writeUInt32LE(offset, 16)
  return Buffer.concat([...locals, cd, end])
}

// TICK-1379 review N4 (binary export formats): a compressed export is unpacked before the leak check, and a file
// the walk cannot decode is unread, never passed.
test("CI-C5 canary: a download is unpacked (gzip, zip, xlsx) before the leak check, and an undecodable one is unread", () => {
  const m = "CANARY-M-00000000-0000-4000-8000-000000000001"
  expect(downloadText(Buffer.from(`a,${m}\n`))).toContain(m)
  expect(downloadText(gzipSync(Buffer.from(`{"v":"${m}"}`)))).toContain(m)
  const xlsx = zip({ "[Content_Types].xml": "<Types/>", "xl/sharedStrings.xml": `<sst><si><t>${m}</t></si></sst>` })
  expect(downloadText(xlsx)).toContain(m)
  expect(downloadText(gzipSync(zip({ "a.csv": m })))).toContain(m)
  // An xlsx's pictures and thumbnail are binary: skipped, so they do not turn a text-only leak check into "unread".
  const png = String.fromCharCode(0x89) + "PNG\r\n"
  expect(downloadText(zip({ "xl/media/image1.png": png, "docProps/thumbnail.jpeg": png, "xl/sharedStrings.xml": m }))).toContain(m)
  expect(() => downloadText(Buffer.from([0xff, 0xfe, 0x00, 0xd8, 0x00]))).toThrow(/binary/)
  expect(() => downloadText(xlsx.subarray(0, xlsx.length - 30))).toThrow(/zip/)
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
