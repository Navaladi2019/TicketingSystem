// S57 acceptance kit (TICK-1443; docs/acceptance/S57/README.md): the five draft screens on the drafts dev
// server, signed in for real against a fresh stack, and the release build's silence about them. Needs
//   - a stack whose nava-core embeds this branch's console, at S57_RELEASE_URL (default http://localhost:18080);
//   - `npm run dev:drafts`, at S57_DRAFTS_URL (default http://localhost:5173).
// Run: npx playwright test --project s57-kit. Screenshots go to S57_EVIDENCE (default docs/acceptance/S57/evidence).
// Seed the stack first: sh docs/acceptance/guide/tools/seed.sh.
import { mkdirSync } from "node:fs"
import { join } from "node:path"
import { fileURLToPath } from "node:url"
import { AxeBuilder } from "@axe-core/playwright"
import { test as base, expect, type Locator, type Page } from "@playwright/test"

import { checkStorage, dumpStorage } from "./guards/storage.ts"
import { settled, SPINNER_ANIMATION } from "../../ui/e2e/settled.ts"

const DRAFTS = process.env.S57_DRAFTS_URL ?? "http://localhost:5173"
const RELEASE = process.env.S57_RELEASE_URL ?? "http://localhost:18080"
const EVIDENCE = process.env.S57_EVIDENCE ?? fileURLToPath(new URL("../../docs/acceptance/S57/evidence", import.meta.url))
mkdirSync(EVIDENCE, { recursive: true })

// The realm's dev-only users (docs/acceptance/guide/bruno/environments/local.bru).
const ALICE = { username: "alice@tenant-a.test", password: process.env.NAVA_ALICE_PASSWORD ?? "dev-only-alice" }
const BOB = { username: "bob@tenant-b.test", password: process.env.NAVA_BOB_PASSWORD ?? "dev-only-bob" }

/** Every test fails on a page error and on an API call other than the shell's own reads. */
const SHELL_READS = /^\/api\/v1\/(me(\/time-zone)?|tenant\/settings\/[a-z-]+)$/
const test = base.extend<{ api: string[] }>({
  api: [
    async ({ page }, use) => {
      const calls: string[] = []
      const errors: string[] = []
      page.on("request", (r) => {
        const u = new URL(r.url())
        if (u.pathname.startsWith("/api/")) calls.push(`${r.method()} ${u.pathname}`)
      })
      page.on("pageerror", (e) => errors.push(e.message))
      await use(calls)
      expect(errors, "page errors").toEqual([])
      expect(calls.filter((c) => !c.startsWith("GET ") || !SHELL_READS.test(c.slice(4))), "API calls beyond the shell's own reads").toEqual([])
    },
    { auto: true },
  ],
})

const shot = (page: Page, name: string) => page.screenshot({ path: join(EVIDENCE, `${name}.png`), fullPage: true })

async function signIn(page: Page, url: string, u: { username: string; password: string }) {
  await page.goto(`${url}/`)
  await expect(page.locator("#username")).toBeVisible() // Keycloak's own page
  await page.locator("#username").fill(u.username)
  if (!(await page.locator("#password").isVisible())) await page.locator("#kc-login").click()
  await page.locator("#password").fill(u.password)
  await page.locator("#kc-login").click()
  await expect(page.getByTestId("account-menu")).toBeVisible({ timeout: 30_000 })
  expect(new URL(page.url()).origin).toBe(new URL(url).origin)
}

const NAV = { queue: "Queue search and bulk select", suggestion: "AI workflow suggestion", catalog: "Service catalog and smart intake", access: "Access policy: AI draft and dry run", layout: "Form layout designer" } as const
type Draft = keyof typeof NAV

/** Signs in on the drafts dev server and opens a draft from the side menu. */
async function open(page: Page, draft: Draft) {
  await signIn(page, DRAFTS, ALICE)
  await page.getByRole("link", { name: NAV[draft] }).click()
  await expect(page).toHaveURL(`${DRAFTS}/drafts/${draft}`)
  await expect(page.locator("[data-nava-draft]")).toBeVisible()
  await expect(page.locator("[data-nava-draft]")).toHaveText("Draft")
}

/** Reaches a state the mock has but the screen cannot be clicked into: the draft's route passes the mock an extra option. */
async function withMock(page: Page, draft: Draft, option: string) {
  await page.route(`**/src/drafts/${draft}/route.tsx*`, async (route) => {
    const res = await route.fetch()
    const body = await res.text()
    const patched = body.replace(/delayMs: 150/, `delayMs: 150, ${option}`)
    expect(patched).not.toBe(body)
    await route.fulfill({ response: res, body: patched })
  })
}

/** Axe at this state (zero serious or critical, the CI-C7 bar; the rest is printed) and CI-C3 storage, plus a screenshot. */
async function check(page: Page, name: string) {
  await shot(page, name)
  await page.emulateMedia({ reducedMotion: "reduce" })
  await page.mouse.move(0, 0)
  await settled(page, [SPINNER_ANIMATION])
  const { violations } = await new AxeBuilder({ page }).analyze()
  for (const v of violations) console.log(`axe ${name}: ${v.impact} ${v.id} ${v.nodes.map((n) => n.target.join(" ")).join(" | ")}`)
  expect.soft(violations.filter((v) => v.impact === "serious" || v.impact === "critical").map((v) => v.id), `axe at ${name}`).toEqual([])
  expect.soft(checkStorage(await dumpStorage(page)), `storage at ${name}`).toEqual([])
}

/** Presses Tab (or Shift+Tab) until the element has focus: the keyboard path exists. */
async function tabTo(page: Page, target: Locator, key: "Tab" | "Shift+Tab" = "Tab") {
  for (let i = 0; i < 120; i++) {
    if (await target.evaluate((el) => el === document.activeElement).catch(() => false)) return
    await page.keyboard.press(key)
  }
  throw new Error(`Tab never reached ${target}`)
}

test.describe("sign-in and build", () => {
  test("sign-in: dev:drafts signs in through the stack's Keycloak; the Drafts menu lists five screens; a reload stays signed in", async ({ page }) => {
    await signIn(page, DRAFTS, ALICE)
    for (const name of Object.values(NAV)) await expect(page.getByRole("link", { name })).toBeVisible()
    await shot(page, "signin-drafts-menu")
    for (const draft of Object.keys(NAV) as Draft[]) {
      await page.getByRole("link", { name: NAV[draft] }).click()
      await expect(page).toHaveURL(`${DRAFTS}/drafts/${draft}`)
      await expect(page.locator("[data-nava-draft]")).toBeVisible()
    }
    await page.reload()
    await expect(page.getByTestId("account-menu")).toBeVisible()
    await expect(page.locator("#username")).toHaveCount(0)
  })

  test("tenant B also signs in on dev:drafts, and sees none of what tenant A did", async ({ page, browser }) => {
    await open(page, "suggestion")
    await page.getByRole("button", { name: "Accept & apply changes" }).click()
    await expect(page.getByTestId("suggestion-outcome")).toBeVisible()
    const other = await (await browser.newContext()).newPage()
    await signIn(other, DRAFTS, BOB)
    await other.getByRole("link", { name: NAV.suggestion }).click()
    await expect(other.getByTestId("suggestion-card")).toBeVisible()
    await shot(other, "tenant-b-untouched")
    await other.context().close()
  })

  for (const [tenant, user] of [["A", ALICE], ["B", BOB]] as const)
    test(`release: the build nava-core serves has no Drafts menu and no draft route (tenant ${tenant})`, async ({ page }) => {
      const scripts: string[] = []
      page.on("response", (r) => void (r.url().endsWith(".js") && scripts.push(r.url())))
      await signIn(page, RELEASE, user)
      await expect(page.getByText("Drafts", { exact: true })).toHaveCount(0)
      for (const d of Object.keys(NAV)) {
        await page.goto(`${RELEASE}/drafts/${d}`)
        await expect(page.getByTestId("state-not-found")).toBeVisible()
        await expect(page.locator("[data-nava-draft]")).toHaveCount(0)
      }
      await shot(page, `release-tenant-${tenant.toLowerCase()}-not-found`)
      expect(scripts.length).toBeGreaterThan(0)
      expect(scripts.filter((s) => s.includes("drafts"))).toEqual([])
      for (const s of new Set(scripts)) expect(await (await page.request.get(s)).text(), s).not.toContain("data-nava-draft")
    })
})

test.describe("8.1 AI workflow suggestion", () => {
  test("pending, accepted: nothing changes before Accept; it applies the shown values and adds history", async ({ page }) => {
    await open(page, "suggestion")
    await expect(page.getByTestId("suggestion-card")).toBeVisible()
    await expect(page.getByTestId("record-fields")).not.toContainText("Senior Underwriting")
    await check(page, "8.1-pending")
    await page.getByRole("button", { name: "Accept & apply changes" }).click()
    await expect(page.getByTestId("suggestion-outcome")).toContainText(/Accepted by Priya Nair at .+\. 2 fields changed/)
    await expect(page.getByTestId("record-fields")).toContainText("Senior Underwriting")
    await expect(page.getByTestId("record-fields")).toContainText("Standard (Low DTI 28%)")
    await page.getByRole("tab", { name: "History" }).click()
    await expect(page.getByTestId("history")).toContainText("Accepted AI suggestion")
    await check(page, "8.1-accepted")
  })

  test("rejected, by keyboard only: no reason is blocked, then a reason collapses the card and changes nothing", async ({ page }) => {
    await open(page, "suggestion")
    const before = await page.getByTestId("record-fields").innerText()
    await tabTo(page, page.getByRole("button", { name: "Reject with reason" }))
    await page.keyboard.press("Enter")
    const dialog = page.getByRole("dialog")
    await expect(dialog).toBeVisible()
    await tabTo(page, dialog.getByRole("button", { name: "Reject suggestion" }))
    await page.keyboard.press("Enter")
    await expect(dialog.getByText("Enter a reason to reject.")).toBeVisible()
    await check(page, "8.1-reject-blocked")
    await tabTo(page, dialog.getByRole("textbox"), "Shift+Tab")
    await page.keyboard.type("Needs a second income check")
    await tabTo(page, dialog.getByRole("button", { name: "Reject suggestion" }))
    await page.keyboard.press("Enter")
    await expect(page.getByTestId("suggestion-outcome")).toContainText("Needs a second income check")
    expect(await page.getByTestId("record-fields").innerText()).toBe(before)
    await check(page, "8.1-rejected")
  })

  test("accept by keyboard only", async ({ page }) => {
    await open(page, "suggestion")
    await tabTo(page, page.getByRole("button", { name: "Accept & apply changes" }))
    await page.keyboard.press("Enter")
    await expect(page.getByTestId("suggestion-outcome")).toBeVisible()
  })

  test("below threshold: no Accept", async ({ page }) => {
    await withMock(page, "suggestion", 'scenario: "below_threshold"')
    await open(page, "suggestion")
    await expect(page.getByTestId("below-threshold")).toHaveText("Confidence below threshold")
    await expect(page.getByRole("button", { name: "Accept & apply changes" })).toHaveCount(0)
    await check(page, "8.1-below-threshold")
  })

  test("run failed: error line and View run", async ({ page }) => {
    await withMock(page, "suggestion", 'scenario: "failed"')
    await open(page, "suggestion")
    await expect(page.getByTestId("run-failed")).toContainText("failed")
    await page.getByRole("button", { name: "View run" }).click()
    await expect(page.getByRole("tab", { name: /AI Runs/ })).toHaveAttribute("aria-selected", "true")
    await check(page, "8.1-run-failed")
  })
})

test.describe("8.2 access policy draft", () => {
  const box = (page: Page) => page.getByRole("textbox", { name: "Describe the access you want" })
  const WIDEN = "Underwriters may approve loans over 50000"
  const publish = (page: Page) => page.getByRole("button", { name: "Publish", exact: true })

  test("empty, generating, widening, approval requested, by keyboard only; no Publish, no self-approval; the second admin approves", async ({ page }) => {
    await open(page, "access")
    await expect(page.getByTestId("access-empty")).toBeVisible()
    await check(page, "8.2-empty")
    await tabTo(page, box(page))
    await page.keyboard.type(WIDEN)
    await page.keyboard.press("Enter")
    await expect(page.getByTestId("access-generating")).toBeVisible()
    await expect(page.getByTestId("widening-warning")).toBeVisible()
    await expect(publish(page)).toHaveCount(0)
    await expect(page.getByText("Reads 0 records")).toBeVisible()
    await check(page, "8.2-widening")
    await tabTo(page, page.getByRole("button", { name: "Request 2nd admin approval" }))
    await page.keyboard.press("Enter")
    await expect(page.getByText("Waiting for second admin")).toBeVisible()
    await expect(box(page)).toBeDisabled()
    await expect(page.getByRole("button", { name: "Approve" })).toHaveCount(0)
    await expect(publish(page)).toHaveCount(0)
    await check(page, "8.2-approval-requested")
    await page.getByRole("combobox").selectOption({ label: "Sam Okafor" })
    await page.getByRole("button", { name: "Approve" }).click()
    await expect(page.getByTestId("request-state")).toContainText("Approved")
    await check(page, "8.2-approved")
  })

  test("after one approval, a second request can be made (PR 1209 review)", async ({ page }) => {
    await open(page, "access")
    for (const acl of ["ACL v4", "ACL v5"]) {
      await page.getByRole("combobox").selectOption({ label: "Priya Nair" })
      await box(page).fill(WIDEN)
      await page.getByRole("button", { name: /^Generate/ }).click()
      await page.getByRole("button", { name: "Request 2nd admin approval" }).click()
      await expect(page.getByText("Waiting for second admin")).toBeVisible()
      await page.getByRole("combobox").selectOption({ label: "Sam Okafor" })
      await page.getByRole("button", { name: "Approve" }).click()
      await expect(page.getByText(`${acl} (current)`)).toBeVisible()
      await page.getByRole("button", { name: "Start over" }).click()
    }
  })

  test("narrowing only: no warning; Discard returns to empty", async ({ page }) => {
    await open(page, "access")
    await box(page).fill("Only Underwriters see Annual gross income")
    await page.getByRole("button", { name: "Generate AI draft" }).click()
    await expect(page.getByTestId("narrowing-note")).toBeVisible()
    await expect(page.getByTestId("widening-warning")).toHaveCount(0)
    await expect(publish(page)).toBeVisible()
    await check(page, "8.2-narrowing")
    await page.getByRole("button", { name: "Discard draft" }).click()
    await expect(page.getByTestId("access-empty")).toBeVisible()
  })

  test("a question is answered by the admin, never guessed", async ({ page }) => {
    await open(page, "access")
    await box(page).fill("Only HR sees Salary")
    await page.getByRole("button", { name: "Generate AI draft" }).click()
    await expect(page.getByTestId("access-questions")).toBeVisible()
    await expect(page.getByRole("button", { name: "Use these answers" })).toBeDisabled()
    await check(page, "8.2-question")
    await page.getByRole("radio").first().check()
    await page.getByRole("button", { name: "Use these answers" }).click()
    await expect(page.getByTestId("access-questions")).toHaveCount(0)
  })

  test("generation failed", async ({ page }) => {
    await open(page, "access")
    await box(page).fill("make it invalid")
    await page.getByRole("button", { name: "Generate AI draft" }).click()
    await expect(page.getByTestId("access-failed")).toBeVisible()
    await check(page, "8.2-failed")
  })

  test("AI off for the tenant", async ({ page }) => {
    await withMock(page, "access", 'fixture: "ai_disabled"')
    await open(page, "access")
    await box(page).fill(WIDEN)
    await page.getByRole("button", { name: "Generate AI draft" }).click()
    await expect(page.getByTestId("access-ai-off")).toBeVisible()
    await check(page, "8.2-ai-off")
  })
})

test.describe("8.3 form layout designer", () => {
  const publish = (page: Page) => page.getByRole("button", { name: /^Publish layout/ })
  const rows = (page: Page, key: string) => page.getByTestId(`section-${key}`).locator("li[data-testid^='row-']").evaluateAll((els) => els.map((e) => e.getAttribute("data-testid")!.slice(4)))

  test("default, pinned full, unplaced (Publish blocked with a reason), placed again, published", async ({ page }) => {
    await open(page, "layout")
    await expect(publish(page)).toBeEnabled()
    await check(page, "8.3-default")
    await page.getByRole("button", { name: "Move to… guardian" }).click()
    await page.getByRole("menuitem", { name: "Pinned header bar" }).click()
    await expect(page.getByTestId("pinned-count")).toContainText("6 / 6")
    await expect(page.getByTestId("pinned-full")).toBeVisible()
    await check(page, "8.3-pinned-full")
    await page.getByRole("button", { name: "Remove guardian from the pinned bar" }).click()
    await expect(page.getByTestId("unplaced-count")).toContainText("1 unplaced")
    await expect(publish(page)).toBeDisabled()
    await expect(page.getByTestId("publish-reason")).toContainText("1 field is unplaced")
    await check(page, "8.3-unplaced")
    await page.getByRole("button", { name: "Move to… guardian" }).click()
    await page.getByRole("menuitem", { name: "Addresses" }).click()
    await publish(page).click()
    await expect(page.getByTestId("layout-status")).toContainText("Layout v5 published")
    await check(page, "8.3-published")
  })

  test("by keyboard only: move a field to another section, reorder a field and a section; the preview follows at once", async ({ page }) => {
    await open(page, "layout")
    await tabTo(page, page.getByRole("button", { name: "Move full_name down" }))
    await page.keyboard.press("Enter")
    expect(await rows(page, "identity")).toEqual(["dob", "full_name", "passport_number"])
    const preview = await page.getByTestId("preview-portal").locator("[data-testid^='preview-']").evaluateAll((els) => els.map((e) => e.getAttribute("data-testid")))
    expect(preview.indexOf("preview-dob")).toBeLessThan(preview.indexOf("preview-full_name"))
    await page.getByRole("heading", { name: "Visa application" }).click()
    const moveTo = page.getByTestId("row-dob").getByRole("button", { name: "Move to… dob" })
    await tabTo(page, moveTo)
    await page.keyboard.press("Enter")
    const item = page.getByRole("menuitem", { name: "Addresses" })
    await expect(item).toBeVisible()
    for (let i = 0; i < 12 && !(await item.evaluate((e) => e === document.activeElement)); i++) await page.keyboard.press("ArrowDown")
    await page.keyboard.press("Enter")
    await expect.poll(() => rows(page, "addresses")).toContain("dob")
    await page.getByRole("heading", { name: "Visa application" }).click()
    await tabTo(page, page.getByRole("button", { name: "Move down: section Identity & DOB" }))
    await page.keyboard.press("Enter")
    await expect(page.getByTestId("section-addresses")).toContainText("Portal step 1")
  })

  test("drag does what the buttons do", async ({ page }) => {
    await open(page, "layout")
    await page.getByTestId("row-dob").dragTo(page.getByTestId("section-addresses"))
    await expect.poll(() => rows(page, "addresses")).toContain("dob")
  })

  test("AI proposal: nothing moves until Apply; the preview switches to Workspace; a section can be added", async ({ page }) => {
    await open(page, "layout")
    await page.getByRole("textbox", { name: "Describe the layout you want" }).fill("Keep the portal form short")
    await page.getByRole("button", { name: "Draft layout" }).click()
    await expect(page.getByTestId("ai-proposal")).toBeVisible()
    await expect(page.getByTestId("pinned-count")).toContainText("5 / 6")
    await check(page, "8.3-proposal")
    await page.getByRole("button", { name: "Apply proposal" }).click()
    await expect(page.getByTestId("pinned-count")).toContainText("3 / 6")
    await page.getByRole("button", { name: "Workspace", exact: true }).click()
    await expect(page.getByTestId("preview-workspace")).toBeVisible()
    await page.getByRole("button", { name: "Add section" }).click()
    await page.getByRole("textbox", { name: "Section title" }).fill("Travel plans")
    await page.getByRole("button", { name: "Add", exact: true }).click()
    await expect(page.getByTestId("section-travel_plans")).toBeVisible()
  })

  test("needs backfill: Publish disabled with the reason", async ({ page }) => {
    await withMock(page, "layout", 'compat: "needs_backfill"')
    await open(page, "layout")
    await expect(page.getByTestId("compat-badge")).toContainText("Needs backfill")
    await expect(publish(page)).toBeDisabled()
    await expect(page.getByTestId("publish-reason")).toContainText("needs a backfill")
    await check(page, "8.3-needs-backfill")
  })
})

test.describe("8.4 service catalog", () => {
  const submit = (page: Page) => page.getByRole("button", { name: /^Submit / })
  const SECRET = "kit-recovery-value-42"

  async function fillIncident(page: Page) {
    await page.locator("#cat-summary").fill("Wi-Fi is down on floor 3")
    await page.getByRole("radio", { name: /^High/ }).click()
    await page.locator("#cat-category").selectOption("Network")
    await page.locator("#cat-site").selectOption("London — Floor 3")
    await page.locator("#cat-description").fill("No network since 09:15")
    await page.locator("#cat-secret").fill(SECRET)
  }

  test("no type, type chosen with the advisory, validation error, submitted: Submit opens only when every required field passes; the secret is never shown again", async ({ page }) => {
    await open(page, "catalog")
    await expect(page.getByText("No type chosen")).toBeVisible()
    await expect(submit(page)).toHaveCount(0)
    await check(page, "8.4-no-type")
    await page.getByRole("button", { name: /Incident/ }).first().click()
    await expect(page.getByTestId("advisory")).toBeVisible()
    await expect(submit(page)).toBeDisabled()
    await check(page, "8.4-type-chosen-advisory")
    await page.locator("#cat-summary").focus()
    await page.locator("#cat-description").focus()
    await expect(page.locator("#cat-summary-err")).toBeVisible()
    await check(page, "8.4-validation-error")
    await fillIncident(page)
    await expect(page.getByTestId("required-counter")).toContainText("5/5")
    await expect(submit(page)).toBeEnabled()
    await submit(page).click()
    await expect(page.getByTestId("catalog-submitted")).toBeVisible()
    expect(await page.content()).not.toContain(SECRET)
    await check(page, "8.4-submitted")
    await page.getByRole("button", { name: "Start another request" }).click()
    expect(await page.content()).not.toContain(SECRET)
  })

  test("the describe box only pre-fills; the type and the values can be changed; nothing is submitted", async ({ page }) => {
    await open(page, "catalog")
    await page.getByRole("textbox", { name: "Describe your need" }).fill("The wifi is down")
    await page.getByRole("button", { name: "Suggest a form" }).click()
    await expect(page.getByTestId("suggested-summary")).toBeVisible()
    await check(page, "8.4-suggested")
    await page.locator("#cat-summary").fill("Mine")
    await expect(page.locator("#cat-summary")).toHaveValue("Mine")
    await page.getByRole("button", { name: /Access request/ }).click()
    await expect(submit(page)).toHaveText(/Access request/)
    await expect(page.getByTestId("catalog-submitted")).toHaveCount(0)
  })

  test("a dropped file is attached and the form is kept (PR 1209 review)", async ({ page }) => {
    await open(page, "catalog")
    await page.getByRole("button", { name: /Incident/ }).first().click()
    await page.locator("#cat-summary").fill("Wi-Fi is down")
    const data = await page.evaluateHandle(() => {
      const d = new DataTransfer()
      d.items.add(new File(["x"], "wifi.log", { type: "text/plain" }))
      return d
    })
    const zone = page.getByText("Drop logs or screenshots here, or browse")
    await zone.dispatchEvent("dragover", { dataTransfer: data })
    await zone.dispatchEvent("drop", { dataTransfer: data })
    await expect(page.getByText("wifi.log", { exact: true })).toBeVisible()
    await expect(page.locator("#cat-summary")).toHaveValue("Wi-Fi is down")
  })

  test("linking to the advisory incident skips the form and confirms the link", async ({ page }) => {
    await open(page, "catalog")
    await page.getByRole("button", { name: /Incident/ }).first().click()
    await page.getByRole("button", { name: /Link my issue to INC-0409/ }).click()
    await expect(page.getByTestId("catalog-linked")).toContainText("Linked to INC-0409")
    await check(page, "8.4-linked")
  })

  test("submit failed: the entries are kept", async ({ page }) => {
    await withMock(page, "catalog", "fail: { submit: true }")
    await open(page, "catalog")
    await page.getByRole("button", { name: /Incident/ }).first().click()
    await fillIncident(page)
    await submit(page).click()
    await expect(page.getByTestId("catalog-status")).toContainText("could not be submitted")
    await expect(page.locator("#cat-summary")).toHaveValue("Wi-Fi is down on floor 3")
    await check(page, "8.4-submit-failed")
  })

  test("by keyboard only: choose a type, fill it in, submit", async ({ page }) => {
    await open(page, "catalog")
    await tabTo(page, page.getByRole("button", { name: /Access request/ }))
    await page.keyboard.press("Enter")
    await tabTo(page, page.locator("#cat-summary"))
    await page.keyboard.type("Shared drive")
    await tabTo(page, page.getByRole("radio", { name: /^Low/ }))
    await page.keyboard.press("ArrowRight")
    await expect(page.getByRole("radio", { name: /^Medium/ })).toHaveAttribute("aria-checked", "true")
    await tabTo(page, page.locator("#cat-category"))
    await page.keyboard.type("Shared")
    await expect(page.locator("#cat-category")).toHaveValue("Shared drive")
    await tabTo(page, page.locator("#cat-description"))
    await page.keyboard.type("Please")
    await tabTo(page, submit(page))
    await page.keyboard.press("Enter")
    await expect(page.getByTestId("catalog-submitted")).toBeVisible()
  })
})

test.describe("8.5 queue", () => {
  const active = (page: Page) => page.locator("tr[data-active]")
  const status = (page: Page) => page.getByTestId("queue-status")

  test("keyboard: after opening the queue from the side menu, J and K move and Enter opens the row", async ({ page }) => {
    await open(page, "queue")
    await expect(page.getByTestId("count-all")).not.toBeEmpty()
    await page.keyboard.press("j")
    await page.keyboard.press("j")
    await page.keyboard.press("k")
    await expect(active(page)).toHaveAttribute("data-row-id", "INC-0412")
    await page.keyboard.press("Enter")
    await expect(status(page)).toContainText("Opened INC-0412")
  })

  test("Ctrl K focuses jump-to: a known number opens, an unknown one says so", async ({ page }) => {
    await open(page, "queue")
    await expect(page.getByTestId("count-all")).not.toBeEmpty()
    await check(page, "8.5-default")
    await page.keyboard.press("Control+k")
    const jump = page.getByRole("textbox", { name: "Jump to record number" })
    await expect(jump).toBeFocused()
    await page.keyboard.type("INC-0405")
    await page.keyboard.press("Enter")
    await expect(status(page)).toContainText("Opened INC-0405")
    await jump.fill("INC-9999")
    await page.keyboard.press("Enter")
    await expect(status(page)).toContainText("No record INC-9999")
    await check(page, "8.5-jump-unknown")
  })

  test("shift-click selects a range; it survives a sort and clears on a filter change; bulk assign updates the rows and Undo puts them back", async ({ page }) => {
    await open(page, "queue")
    const box = (n: string) => page.getByRole("checkbox", { name: `Select ${n}` })
    await box("INC-0411").click()
    await box("INC-0408").click({ modifiers: ["Shift"] })
    await expect(page.getByTestId("selection-bar")).toContainText("3 selected")
    await check(page, "8.5-selected")
    await page.getByRole("button", { name: /^Sort:/ }).click()
    await page.getByRole("menuitem", { name: "Number" }).click()
    await expect(page.getByTestId("selection-bar")).toContainText("3 selected")
    await page.getByRole("button", { name: /^On hold/ }).click()
    await expect(page.getByTestId("selection-bar")).toHaveCount(0)
    await page.getByRole("button", { name: /^All/ }).click()
    await box("INC-0411").click()
    await page.getByRole("button", { name: "Assign to…" }).click()
    await page.getByRole("menuitem", { name: "Alex Lin" }).click()
    const row = page.locator('tr[data-row-id="INC-0411"]')
    await expect(status(page)).toContainText("Assigned 1 record to Alex Lin")
    await expect(row).toContainText("Alex Lin")
    await check(page, "8.5-assigned-undo")
    await page.getByRole("button", { name: "Undo" }).click()
    await expect(row).toContainText("Unassigned")
  })

  test("a capped count shows a plus sign", async ({ page }) => {
    await withMock(page, "queue", "cap: 10")
    await open(page, "queue")
    await expect(page.getByTestId("count-all")).toHaveText("10+")
  })
})
