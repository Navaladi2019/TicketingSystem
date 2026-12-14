// The registered screens of the canary walk (PLAN-014 C4). Each screen task adds its screens here with
// registerScreen; see README.md. S46 has no record screens, so the only one is the test-only route of the
// canary build (src/canary/route.tsx), which loads the record, its history and its audit entries.
import { expect, type Page } from "@playwright/test"

import { registerScreen, type Canary } from "./harness.ts"

/** The test-only route's screen. It is not in the production bundle nava-core serves, so the real-stack walk leaves it out by this name. */
export const TEST_ONLY_ROUTE = "test-only route: record, history, audit (S46)"

registerScreen(
  TEST_ONLY_ROUTE,
  (c) => `/__canary/${c.type}/${c.recordId}`,
  async (page, c) => {
    await expect(page.getByTestId("nava-canary-test-route")).toHaveAttribute("data-canary-done", "1")
    // CANARY-V in each part on its own: a screen whose record call failed but whose history or audit
    // carried the value must not pass on the walk's page-wide positive control (TICK-1379 review N1).
    for (const part of ["canary-record", "canary-history", "canary-audit"]) {
      await expect(page.getByTestId(part), `${part} shows CANARY-V`).toContainText(c.visible, { timeout: 5_000 })
    }
  },
)

// S47 portal screens (TICK-1382). Each shows CANARY-V and, as the masked role, never CANARY-M or the key.
registerScreen(
  "portal: my requests (S47)",
  () => "/portal",
  async (page, c) => {
    // With more than one raisable type the list opens on the first by key: pick the canary type (the stub has one, so no dropdown).
    await expect(page.getByTestId("area-portal")).toBeVisible({ timeout: 5_000 })
    await page.waitForLoadState("networkidle") // the type list has loaded, so the dropdown is there if there is one
    const picker = page.getByTestId("area-portal").locator("select")
    if (await picker.count()) await picker.selectOption(c.type)
    await expect(page.getByTestId("my-requests")).toContainText(c.visible, { timeout: 5_000 })
  },
)

registerScreen(
  "portal: raise a request (S47)",
  (c) => `/portal/raise/${c.type}`,
  async (page, c) => {
    await expect(page.getByTestId("raise-form")).toContainText(c.visible, { timeout: 5_000 })
    // The masked field is not in capabilities.writable, so the form must not offer it.
    await expect(page.getByLabel(c.maskedKey)).toHaveCount(0)
    // Submit it, so the POST /records response is read too.
    await page.getByLabel("Title").fill("canary request")
    await page.getByLabel(c.visible).fill(c.visible)
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect(page.getByTestId("request-view")).toBeVisible({ timeout: 5_000 })
  },
)

registerScreen(
  "portal: request view (S47)",
  (c) => `/portal/requests/${c.type}/${c.recordId}`,
  async (page, c) => {
    await expect(page.getByTestId("request-details")).toContainText(c.visible, { timeout: 5_000 })
    // CANARY-V in each part on its own: a history or comments call that failed must not pass because the part is visible.
    // The history names the changed field by its label, which the stub sets to CANARY-V; the stub's comment carries it.
    await expect(page.getByTestId("request-history")).toContainText(c.visible, { timeout: 5_000 })
    await expect(page.getByTestId("request-comments")).toContainText(c.visible, { timeout: 5_000 })
  },
)

// S48 workspace screens (TICK-1384). The queue lists the canary record by its summary (CANARY-V) and never the masked key.
registerScreen(
  "workspace: queue (S48)",
  () => "/workspace",
  async (page, c) => {
    await expect(page.getByTestId("queue-table")).toContainText(c.visible, { timeout: 5_000 })
  },
)

registerScreen(
  "workspace: new ticket (S48)",
  () => "/workspace/new",
  async (page, c) => {
    await expect(page.getByTestId("raise-form")).toContainText(c.visible, { timeout: 5_000 })
    // The masked field is not in capabilities.writable, so the form must not offer it.
    await expect(page.getByLabel(c.maskedKey)).toHaveCount(0)
    // Submit it, so the POST /records response is read, then back to the queue, where CANARY-V is listed.
    await page.getByLabel("Title").fill("canary ticket")
    await page.getByLabel(c.visible).fill(c.visible)
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect(page.getByTestId("ticket-view")).toBeVisible({ timeout: 5_000 })
    await page.getByRole("link", { name: "Back to the queue" }).click()
    await expect(page.getByTestId("queue-table")).toContainText(c.visible, { timeout: 5_000 })
  },
)

// S48 ticket page (TICK-1385). It shows CANARY-V in its details, conversation and history, each on its own, and never CANARY-M or the key.
registerScreen(
  "workspace: ticket (S48)",
  (c) => `/workspace/tickets/${c.type}/${c.recordId}`,
  async (page, c) => {
    for (const part of ["ticket-details", "ticket-conversation", "ticket-history"]) {
      if (part === "ticket-history") await page.getByRole("tab", { name: "History" }).click()
      await expect(page.getByTestId(part), `${part} shows CANARY-V`).toContainText(c.visible, { timeout: 5_000 })
    }
    // The schema still names the masked field: the details and the edit form must not (it would show an empty, misleading field).
    await expect(page.getByTestId("ticket-details")).not.toContainText(c.maskedKey, { timeout: 5_000 })
  },
)

// S76 (ADR-013-A2): the No group view lists the canary record by its summary (CANARY-V), and never the masked key.
registerScreen(
  "workspace: queue, No group view (S76)",
  () => "/workspace?view=none",
  async (page, c) => {
    await expect(page.getByRole("tab", { name: /^No group/ })).toHaveAttribute("aria-selected", "true", { timeout: 5_000 })
    await expect(page.getByTestId("queue-table")).toContainText(c.visible, { timeout: 5_000 })
  },
)

// S60 (TICK-1467, ADR-015 D11): the Raise form, New ticket and the ticket page on a type with categories. Walked on their
// own (names start "categories:") with the canary in the category field `secret`, once with that field masked and once
// with the category masked (stub-stack.ts). The harness checks Canary.hidden: none of those names in any response or on
// the page, except the entity-type response, which is configuration (as `schema` is) and names every field.
/**
 * Chooses the category when the role may read it, and returns how many controls the form drew for fields it may not
 * read. Asserted after the submit, so a leaking server's responses are still read.
 */
async function followCategory(page: Page, c: Canary): Promise<number> {
  const category = page.getByLabel("canary_category")
  let leaked = 0
  if (c.hidden?.includes("canary_category")) leaked += await category.count()
  else {
    await category.selectOption("hardware")
    // The control: the form followed the choice, so the absent masked field was asked for and left out.
    await expect(page.getByLabel("canary_serial")).toBeVisible({ timeout: 5_000 })
  }
  return leaked + (await page.getByLabel(c.maskedKey).count())
}

async function raise(page: Page, c: Canary, text: string): Promise<number> {
  await expect(page.getByTestId("raise-form")).toContainText(c.visible, { timeout: 5_000 })
  const leaked = await followCategory(page, c)
  await page.getByLabel("Title").fill(text)
  await page.getByLabel(c.visible).fill(c.visible)
  await page.getByRole("button", { name: "Submit request" }).click()
  return leaked
}

registerScreen(
  "categories: portal raise form (S60)",
  (c) => `/portal/raise/${c.type}`,
  async (page, c) => {
    const leaked = await raise(page, c, "canary request")
    await expect(page.getByTestId("request-details")).toContainText(c.visible, { timeout: 5_000 })
    expect(leaked, "controls for fields the role may not read").toBe(0)
  },
)

registerScreen(
  "categories: workspace new ticket (S60)",
  () => "/workspace/new",
  async (page, c) => {
    const leaked = await raise(page, c, "canary ticket")
    await expect(page.getByTestId("ticket-details")).toContainText(c.visible, { timeout: 5_000 })
    expect(leaked, "controls for fields the role may not read").toBe(0)
  },
)

registerScreen(
  "categories: workspace ticket (S60)",
  (c) => `/workspace/tickets/${c.type}/${c.recordId}`,
  async (page, c) => {
    for (const part of ["ticket-details", "ticket-conversation", "ticket-history"]) {
      if (part === "ticket-history") await page.getByRole("tab", { name: "History" }).click()
      await expect(page.getByTestId(part), `${part} shows CANARY-V`).toContainText(c.visible, { timeout: 5_000 })
    }
    if (!c.hidden?.includes("canary_category")) await expect(page.getByLabel("canary_serial")).toHaveValue("S1")
  },
)
