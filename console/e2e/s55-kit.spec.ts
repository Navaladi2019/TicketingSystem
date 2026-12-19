// S55 acceptance kit, Access tab part (TICK-1429; docs/acceptance/S55/README.md): steps 1 and 2 and the two-person setting,
// as two admins of acme, in the real console on a fresh seeded stack (sh docs/acceptance/S55/run-seed.sh).
// Run: npx playwright test --project s55-kit. The tests run in order and share the one request Alice files.
// Every test forbids the canary salary (seeded on a ticket, masked from everyone but HR) in any /api/ response body and in the
// text of every page, as 424242 and 424,242 (guard.forbidValue; the guard reads the bodies itself, the HAR omits them), and runs axe on each state. Screenshots go to S55_EVIDENCE (default docs/acceptance/S55/evidence).
import { mkdirSync } from "node:fs"
import { join } from "node:path"
import { fileURLToPath } from "node:url"
import type { Page } from "@playwright/test"

import { expect, test } from "./guards/fixture.ts"
import { env, signInRequester } from "./portal/stack.ts"

const EVIDENCE = process.env.S55_EVIDENCE ?? fileURLToPath(new URL("../../docs/acceptance/S55/evidence", import.meta.url))
mkdirSync(EVIDENCE, { recursive: true })
const shot = (page: Page, name: string) => page.screenshot({ path: join(EVIDENCE, `${name}.png`), fullPage: true })
const ALICE = { username: env("NAVA_ADMIN_USER", "admin@tenant-a.test"), password: env("NAVA_ADMIN_PASSWORD", "dev-only-admin-a") }
const BOB = { username: env("NAVA_ADMIN2_USER", "admin2@tenant-a.test"), password: env("NAVA_ADMIN2_PASSWORD", "dev-only-admin2") }
const CANARY = "424242"

test.describe.configure({ mode: "serial" })

/**
 * Opens a path once every /api/ response of the page before it has been read. Leaving earlier drops those bodies, and the
 * guard rightly fails a test that forbids a value when it could not check a body.
 */
const settle = new WeakMap<Page, () => Promise<void>>()
async function open(page: Page, path: string) {
  await settle.get(page)?.()
  await page.goto(path)
}
function trackApi(page: Page) {
  const pending = new Set<unknown>()
  const reads: Promise<unknown>[] = []
  const isApi = (url: string) => new URL(url).pathname.startsWith("/api/")
  page.on("request", (r) => void (isApi(r.url()) && pending.add(r)))
  page.on("requestfinished", (r) => void pending.delete(r))
  page.on("requestfailed", (r) => void pending.delete(r))
  page.on("response", (r) => void (isApi(r.url()) && reads.push(r.text().catch(() => undefined))))
  settle.set(page, async () => {
    await page.waitForLoadState("networkidle")
    await expect.poll(() => pending.size, { message: "/api/ calls still open before leaving the page" }).toBe(0)
    await Promise.all(reads)
  })
}

async function start(guard: Parameters<Parameters<typeof test>[2]>[0]["guard"], user: typeof ALICE) {
  const res = await guard.page.request.get("/console/config.json")
  const { issuer } = (await res.json()) as { issuer: string }
  guard.setOrigins(new URL(res.url()).origin, issuer)
  guard.forbidValue(CANARY)
  trackApi(guard.page)
  await signInRequester(guard.page, user)
  return guard.page
}

test("step 1: Alice edits Incident access so Contractors can read it; the impact shows the gain; Publish files a request", async ({ guard }) => {
  const page = await start(guard, ALICE)
  await open(page, "/admin/types/incident/access")
  await expect(page.getByRole("heading", { name: "Rules", exact: true })).toBeVisible()
  await guard.a11y(page, "access tab")
  // S55 step 5: nothing here mentions AI drafting (S56 adds it).
  await expect(page.locator("body")).not.toContainText(/draft with ai|describe what/i)

  await page.getByRole("button", { name: "Add a rule" }).click()
  await page.getByLabel("Rule name").fill("contractors_read")
  await page.getByRole("checkbox", { name: "read", exact: true }).check()
  // The group picker searches GET /groups?q=; by keyboard: type, ArrowDown, Enter.
  const picker = page.getByRole("combobox", { name: /Search groups: Members of/ })
  await picker.fill("Contr")
  await expect(page.getByRole("option", { name: "/Contractors" })).toBeVisible()
  await picker.press("ArrowDown")
  await picker.press("Enter")
  await expect(page.getByTestId("rule-contractors_read").getByText("Contractors").first()).toBeVisible()

  const impact = page.getByTestId("impact")
  await expect(page.getByTestId("classification")).toContainText("Widening", { timeout: 15_000 })
  await expect(page.getByTestId("reasons")).toContainText("contractors_read")
  await expect(impact.getByTestId("impact-read")).toContainText("Read")
  await expect(impact.getByTestId("impact-mask-salary")).toContainText("salary")
  await shot(page, "step1-impact-widening")
  await guard.a11y(page, "impact: widening")

  // Publish says a second approval is needed (409), and offers the request.
  const publish = page.getByRole("button", { name: "Publish access" })
  await publish.focus()
  await page.keyboard.press("Enter")
  const needs = page.getByTestId("needs-approval")
  await expect(needs).toBeVisible()
  await expect(needs).toBeFocused()
  await shot(page, "step1-needs-second-approval")
  await guard.a11y(page, "needs second approval")
  await page.getByRole("button", { name: "Request approval" }).focus()
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("request-filed")).toContainText("Request filed")
  await shot(page, "step1-request-filed")
  await guard.a11y(page, "request filed")
})

test("step 2: Alice cannot approve her own request; Bob sees who asked and the impact, and approves", async ({ guard }) => {
  const alice = await start(guard, ALICE)
  await open(alice, "/admin/access-change-requests")
  await expect(alice.getByTestId("requests-list")).toBeVisible()
  await guard.a11y(alice, "list as Alice")
  await alice.getByRole("link", { name: /^Review: incident/ }).first().click()
  await expect(alice.getByRole("button", { name: "Withdraw request" })).toBeVisible()
  await expect(alice.getByRole("button", { name: "Approve" })).toHaveCount(0)
  await expect(alice.getByRole("button", { name: "Reject" })).toHaveCount(0)
  await shot(alice, "step2-requester-view")
  await guard.a11y(alice, "detail as the requester")
})

test("step 2 (Bob): the impact is fresh, Approve publishes, the version shows Bob as publisher", async ({ guard }) => {
  const page = await start(guard, BOB)
  await open(page, "/admin/access-change-requests")
  await expect(page.getByTestId("pending-count")).toBeVisible()
  await shot(page, "step2-list-as-bob")
  await guard.a11y(page, "list as Bob")
  await page.getByRole("link", { name: /^Review: incident/ }).first().click()
  await expect(page.getByText("Requested by", { exact: true })).toBeVisible()
  await expect(page.getByTestId("impact")).toBeVisible()
  await expect(page.getByTestId("classification")).toContainText("Widening", { timeout: 15_000 })
  // What Bob approves is shown in full: the new rule, with its operation and the group it lets in.
  await expect(page.getByTestId("diff-rule-contractors_read")).toContainText("/Contractors")
  await expect(page.getByTestId("diff-rule-contractors_read")).toContainText("read")
  await shot(page, "step2-detail-as-bob")
  await guard.a11y(page, "detail as another admin")
  const approve = page.getByRole("button", { name: "Approve" })
  await approve.focus()
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("approved-banner")).toContainText("Applied as access version")
  await expect(page.getByText("Published by (approver)")).toBeVisible()
  await shot(page, "step2-approved")
  await guard.a11y(page, "approved")
})

test("setting: turning the two-person rule off files a request; it stays on until Bob approves", async ({ guard }) => {
  const alice = await start(guard, ALICE)
  await open(alice, "/admin/settings/two-person")
  const sw = alice.getByRole("switch", { name: "Require a second admin for widening access changes" })
  await expect(sw).toHaveAttribute("aria-checked", "true")
  await guard.a11y(alice, "setting on")
  await sw.focus()
  await alice.keyboard.press("Space")
  await expect(alice.getByTestId("setting-pending")).toBeVisible()
  await expect(sw).toHaveAttribute("aria-checked", "true")
  await expect(sw).toBeDisabled()
  await shot(alice, "setting-pending")
  await guard.a11y(alice, "setting pending")
})

test("setting (Bob): approves the request; the rule is off", async ({ guard }) => {
  const page = await start(guard, BOB)
  await open(page, "/admin/access-change-requests")
  await page.getByRole("link", { name: /^Review: Two-person approval/ }).first().click()
  await expect(page.getByRole("button", { name: "Approve" })).toBeVisible()
  await page.getByRole("button", { name: "Approve" }).click()
  await expect(page.getByTestId("approved-banner")).toBeVisible()
  await open(page, "/admin/settings/two-person")
  await expect(page.getByRole("switch")).toHaveAttribute("aria-checked", "false")
  await shot(page, "setting-off")
  await guard.a11y(page, "setting off")
})
