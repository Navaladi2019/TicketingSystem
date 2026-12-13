// The registered screens of the canary walk (PLAN-014 C4). Each screen task adds its screens here with
// registerScreen; see README.md. S46 has no record screens, so the only one is the test-only route of the
// canary build (src/canary/route.tsx), which loads the record, its history and its audit entries.
import { expect } from "@playwright/test"

import { registerScreen } from "./harness.ts"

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

// S49 admin screens (TICK-1387). The stub answers for an admin whom the mask hides the field from.
// The Fields page shows CANARY-V through the field title; the type's schema is not masked, so it also names the masked key but never its value.
registerScreen(
  "admin: entity type, fields (S49)",
  (c) => `/admin/types/${c.type}`,
  async (page, c) => {
    await expect(page.getByRole("list", { name: "Fields" })).toContainText(c.visible, { timeout: 5_000 })
  },
)
// S49 audit log and export (TICK-1388). The log shows CANARY-V in an expanded entry's diff; the export downloads the same lines; the walk's harness reads every download itself, so a CANARY-M in the file turns it red.
registerScreen(
  "admin: audit log and export (S49)",
  () => "/admin/audit",
  async (page, c) => {
    await page.getByRole("button", { name: /^Entry / }).first().click({ timeout: 5_000 })
    await expect(page.getByTestId("audit-diff"), "the expanded entry shows CANARY-V").toContainText(c.visible, { timeout: 5_000 })
    // The export: a download of the stream, through the SDK (the harness reads the file).
    await page.getByRole("button", { name: "Export", exact: true }).click()
    const download = page.waitForEvent("download")
    await page.getByRole("button", { name: "Download export" }).click()
    await download
    await expect(page.getByTestId("export-done")).toBeVisible({ timeout: 5_000 })
  },
)
// Left out on purpose, each shows no record data, so it cannot show CANARY-V and the walk's positive control would fail it:
// - /admin (entity types list): type names, keys and prefixes only.
// - /admin/types/new: a form of typed-in values and the starting definition.
// - /admin/types/$key/edit: the type's definition, not a record.
// - /admin/types/$key/access: the policy's rules, mask field names and group ids, and an explainer that reads no record's data.
// - the States and Versions tabs of the type page: the state model and version numbers.
// S76 (ADR-013-A2): the No group view lists the canary record by its summary (CANARY-V), and never the masked key.
registerScreen(
  "workspace: queue, No group view (S76)",
  () => "/workspace?view=none",
  async (page, c) => {
    await expect(page.getByRole("tab", { name: /^No group/ })).toHaveAttribute("aria-selected", "true", { timeout: 5_000 })
    await expect(page.getByTestId("queue-table")).toContainText(c.visible, { timeout: 5_000 })
  },
)
