// The registered screens of the canary walk (PLAN-014 C4). Each screen task adds its screens here with
// registerScreen; see README.md. routes.ts fails the walk's spec when a console route has neither a screen here
// nor a reason in NO_RECORD_ROUTES. Every screen runs on the stub stack (canary.spec.ts) and on the real stack
// (real-stack.spec.ts): its steps must hold on both.
import { expect, type Page } from "@playwright/test"

import { copyEveryId, downloadText, eachShows, registerScreen, type Canary } from "./harness.ts"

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
    // CANARY-V in each part on its own: a history or comments call that failed must not pass because another part shows it.
    // The history names the changed field by its label, which the canary type sets to CANARY-V; the canary's comment carries it.
    await eachShows(page, c, ["request-details", "request-history", "request-comments"])
    // TICK-1387: the comment and history rows carry a copy-id button; each must copy a principal id and nothing else.
    await copyEveryId(page, "request-comments")
    await copyEveryId(page, "request-history")
    // TICK-1412: an action's dialog, where the record offers one, shows the record's number and no field of it.
    const actions = page.getByTestId("request-actions").getByRole("button")
    if ((await actions.count()) > 0) {
      await actions.first().click()
      await expect(page.getByRole("dialog")).toBeVisible({ timeout: 5_000 })
      await page.keyboard.press("Escape")
      await expect(page.getByRole("dialog")).toHaveCount(0)
    }
  },
)

// S48 workspace screens (TICK-1384). The queue lists the canary record by its summary (CANARY-V) and never the masked key.
// The path names the type: on the real stack the queue opens on the first type the caller fulfils.
registerScreen(
  "workspace: queue (S48)",
  (c) => `/workspace?type=${c.type}`,
  async (page, c) => {
    await expect(page.getByTestId("queue-table")).toContainText(c.visible, { timeout: 5_000 })
  },
)

registerScreen(
  "workspace: new ticket (S48)",
  // `create` opens the type's form: with more than one type (the real stack), the screen otherwise shows a type picker.
  (c) => `/workspace/new?type=${c.type}&create=${c.type}`,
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
    // With more than one type (the real stack) the queue opens on the first: pick the canary type.
    // The queue renders its table (one type, the stub) or its type picker first (more than one, the real stack): wait for either.
    const picker = page.locator("select").filter({ has: page.locator(`option[value="${c.type}"]`) })
    await page.getByTestId("queue-table").or(picker).first().waitFor({ timeout: 5_000 })
    if (await picker.count()) await picker.first().selectOption(c.type, { timeout: 5_000 })
    await expect(page.getByTestId("queue-table")).toContainText(c.visible, { timeout: 5_000 })
  },
)

// S48 ticket page (TICK-1385). It shows CANARY-V in its details, conversation and history, each on its own, and never CANARY-M or the key.
registerScreen(
  "workspace: ticket (S48)",
  (c) => `/workspace/tickets/${c.type}/${c.recordId}`,
  async (page, c) => {
    await eachShows(page, c, ["ticket-details", "ticket-conversation"])
    await copyEveryId(page, "ticket-conversation")
    await page.getByRole("tab", { name: "History" }).click()
    await eachShows(page, c, ["ticket-history"])
    await copyEveryId(page, "ticket-history")
    // The schema still names the masked field: the details and the edit form must not (it would show an empty, misleading field).
    await expect(page.getByTestId("ticket-details")).not.toContainText(c.maskedKey, { timeout: 5_000 })
  },
)

// S76 (ADR-013-A2): the No group view lists a record with no group by its summary (CANARY-V), and never the masked key.
registerScreen(
  "workspace: queue, No group view (S76)",
  (c) => `/workspace?type=${c.type}&view=none`,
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

// S49 admin screens (TICK-1387), walked by an admin whom the mask hides the field from.
// The Fields page shows CANARY-V through the field title; the type's schema is not masked, so it also names the masked key but never its value.
registerScreen(
  "admin: entity type, fields (S49)",
  (c) => `/admin/types/${c.type}`,
  async (page, c) => {
    await expect(page.getByRole("list", { name: "Fields" })).toContainText(c.visible, { timeout: 5_000 })
  },
)

// S61 (TICK-1472): the Categories tab is configuration (field names, never values). It stays in the DOM, hidden, after
// the walk goes back to Fields, so the check at the end reads both.
registerScreen(
  "admin: entity type, categories (S61)",
  (c) => `/admin/types/${c.type}`,
  async (page) => {
    await page.getByRole("tab", { name: "Categories" }).click()
    await expect(page.getByTestId("categories-tab").or(page.getByTestId("categories-no-selector"))).toBeVisible({ timeout: 5_000 })
    await page.getByRole("tab", { name: "Fields" }).click()
  },
)

// S55 (TICK-1429): the access change requests. They hold rules and counts about masked fields, never a record. The
// requester's display name carries CANARY-V; a body that carried CANARY-M turns them red.
// Stub only ("approvals:" is left out of the real-stack walk, as "categories:" is): a request needs a widening change
// and a second approver on a stack, which the canary's single admin cannot file. README.md says so.
registerScreen(
  "approvals: access change requests (S55)",
  () => "/admin/access-change-requests",
  async (page, c) => {
    await expect(page.getByText(c.visible).first()).toBeVisible({ timeout: 5_000 })
  },
)

registerScreen(
  "approvals: access change request (S55)",
  () => "/admin/access-change-requests/0a000000-0000-4000-8000-0000000000a1",
  async (page, c) => {
    await expect(page.getByTestId("impact")).toContainText("Masked fields", { timeout: 5_000 })
    await expect(page.getByText(c.visible).first()).toBeVisible()
  },
)

// S89 (TICK-1947): the run page. It shows the record's number and title, and what a run shows depends on field masks, so
// the title carries CANARY-V; a body that carried CANARY-M turns it red.
// Stub only ("runs:" is left out of the real-stack walk): the canary's stack starts no workflow run. README.md says so.
registerScreen(
  "runs: workflow run (S89)",
  () => "/admin/workflow-runs/0c000000-0000-4000-8000-0000000000c1",
  async (page, c) => {
    await expect(page.getByRole("heading", { level: 1, name: "Canary escalation" })).toBeVisible({ timeout: 5_000 })
    await expect(page.getByText(c.visible).first()).toBeVisible({ timeout: 5_000 })
  },
)

// S88 (TICK-1970): the board of one workflow. Its lists show each record's number and title, so the title carries
// CANARY-V; a body that carried CANARY-M turns it red. Stub only, as the run page above is.
registerScreen(
  "runs: workflow board (S88)",
  () => "/admin/workflows/canary_escalation/board",
  async (page, c) => {
    await expect(page.getByRole("tabpanel")).toContainText(c.visible, { timeout: 5_000 })
  },
)

/** Opens the log's record entries one by one until one's diff shows CANARY-V (the canary's update). The real stack writes audit entries after the commit, so it reloads until one has landed. */
async function openCanaryEntry(page: Page, c: Canary) {
  const deadline = Date.now() + 30_000
  for (;;) {
    await page.getByRole("group", { name: "Filters" }).getByLabel("Subject").selectOption("record", { timeout: 5_000 })
    const entries = page.getByRole("button", { name: /^Entry / })
    await entries.first().waitFor({ timeout: 5_000 }).catch(() => {})
    const n = Math.min(await entries.count(), 25)
    for (let i = 0; i < n; i++) {
      await entries.nth(i).click()
      if (await page.getByTestId("audit-diff").filter({ hasText: c.visible }).count()) return
    }
    if (Date.now() > deadline) throw new Error("audit-diff: no record entry in the log shows CANARY-V")
    await page.waitForTimeout(1_000)
    await page.reload()
  }
}

/** Downloads the export in one format and requires CANARY-V in the file: an empty export must not pass. The harness reads the same file for CANARY-M. */
async function exportShows(page: Page, c: Canary, format: string) {
  await page.getByRole("radio", { name: format }).check()
  const download = page.waitForEvent("download", { timeout: 30_000 })
  await page.getByRole("button", { name: "Download export" }).click()
  const d = await download
  const text = downloadText(await (await import("node:fs/promises")).readFile(await d.path()))
  if (!text.includes(c.visible)) throw new Error(`export (${format}): no CANARY-V in the file, so the check proves nothing`)
  await expect(page.getByTestId("export-done")).toBeVisible({ timeout: 5_000 })
}

// S49 audit log and export (TICK-1388). The log shows CANARY-V in the canary entry's diff; the export, in both
// formats, holds CANARY-V; the harness reads every download itself, so a CANARY-M in either file turns it red.
registerScreen(
  "admin: audit log and export (S49)",
  () => "/admin/audit",
  async (page, c) => {
    await openCanaryEntry(page, c)
    await expect(page.getByTestId("audit-diff"), "the canary's entry shows CANARY-V").toContainText(c.visible, { timeout: 5_000 })
    await page.getByRole("button", { name: "Export", exact: true }).click()
    await exportShows(page, c, "JSON Lines for verification")
    await exportShows(page, c, "CSV for spreadsheets")
  },
)
