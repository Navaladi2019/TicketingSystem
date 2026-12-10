// TICK-1384 (S48): the fulfiller's queue and New ticket on the built console against the stub, in Chromium,
// Firefox and WebKit: page forward and back, filter by state, raise a ticket from the queue (a double click
// creates one record), keyboard-only, and axe at every state. The same flows against the real stack run in the
// S48 acceptance kit.
import { fileURLToPath } from "node:url"

import { expect, test } from "./guards/fixture.ts"
import { countCreates } from "./portal/journey.ts"
import { startStub, TENANTS, type Stub } from "./stub-server.ts"
import { workspaceApi } from "./workspace/api.ts"

const dist = fileURLToPath(new URL("../dist", import.meta.url))
const GROUP = "11111111-1111-4111-8111-111111111111"

let stub: Stub | undefined
test.afterEach(() => void stub?.server.close())

async function begin(guard: import("./guards/fixture.ts").Guard) {
  stub = await startStub({ dist, api: workspaceApi().api, me: { groups: [GROUP], group_paths: [{ id: GROUP, path: "service-desk" }] } })
  guard.setOrigins(stub.url, `${stub.url}/realms/nava`)
  guard.forbid(TENANTS.acme.tenant_display_name)
  return stub
}

test("S48 queue (stub): page forward and back, filter by state, axe at every state", async ({ guard }) => {
  test.slow()
  const s = await begin(guard)
  const { page } = guard
  await page.goto(s.url + "/workspace")
  const table = page.getByTestId("queue-table")
  await expect(page.getByTestId("account-menu")).toBeVisible({ timeout: 15_000 })
  await expect(table).toBeVisible({ timeout: 15_000 })
  // Open states only by default: the three resolved tickets are not in the 27 listed.
  await expect(table).toContainText("INC0001")
  await expect(page.getByRole("status").filter({ hasText: "27 tickets" })).toBeVisible()
  await guard.a11y(page, "workspace queue")
  await page.getByRole("button", { name: "Next" }).click()
  await expect(table).toContainText("INC0026")
  await expect(table).not.toContainText("INC0001")
  await page.getByRole("button", { name: "Previous" }).click()
  await expect(table).toContainText("INC0001")
  await page.getByLabel("resolved").check()
  await expect(page.getByRole("status").filter({ hasText: "30 tickets" })).toBeVisible()
  await page.getByLabel("new", { exact: true }).uncheck()
  await page.getByLabel("in_progress").uncheck()
  await expect(table).toContainText("INC0028")
  await expect(table).not.toContainText("INC0001")
  await guard.a11y(page, "workspace queue, filtered by state")
  await page.getByLabel("resolved").uncheck()
  await expect(page.getByTestId("queue-empty")).toBeVisible()
  await guard.a11y(page, "workspace queue, empty filter")
  await guard.storage(page, "S48 queue")
})

test("S48 New ticket (stub): raised from the queue, a double click creates one record, then the ticket opens; cancel keeps the filters", async ({ guard }) => {
  test.slow()
  const s = await begin(guard)
  const { page } = guard
  const creates = countCreates(page, "incident")
  await page.goto(s.url + "/workspace?states=resolved")
  await expect(page.getByTestId("account-menu")).toBeVisible({ timeout: 15_000 })
  await expect(page.getByTestId("queue-table")).toBeVisible({ timeout: 15_000 })
  await page.getByRole("link", { name: "New" }).click()
  await expect(page.getByTestId("raise-form")).toBeVisible()
  await guard.a11y(page, "new ticket form")
  await page.getByRole("button", { name: "Cancel" }).click()
  await expect(page).toHaveURL(/\/workspace\?states=resolved$/)
  await expect(page.getByLabel("resolved")).toBeChecked()
  await page.getByRole("link", { name: "New" }).click()
  await page.getByRole("button", { name: "Submit request" }).click()
  await expect(page.getByText("This field is required.").first()).toBeVisible()
  await page.getByLabel(/Short description/).fill("Raised from the queue")
  await page.getByLabel("Assignment group").selectOption(GROUP)
  await page.getByRole("button", { name: "Submit request" }).dblclick()
  await expect(page.getByTestId("ticket-view")).toBeVisible()
  expect(creates()).toBe(1)
  await guard.a11y(page, "new ticket opened")
})

test("S48 queue and New ticket: keyboard only", async ({ guard }) => {
  test.slow()
  const s = await begin(guard)
  const { page } = guard
  await page.goto(s.url + "/workspace")
  await expect(page.getByTestId("account-menu")).toBeVisible({ timeout: 15_000 })
  await expect(page.getByTestId("queue-table")).toBeVisible({ timeout: 15_000 })
  // Tab until the control has focus. WebKit leaves links out of the Tab order (Safari's default): focus the link
  // there; buttons and fields are tabbable everywhere, so the form itself stays keyboard-only.
  const reach = async (target: import("@playwright/test").Locator) => {
    for (let i = 0; i < 60; i++) {
      if (await target.evaluate((el) => el === document.activeElement)) return
      await page.keyboard.press("Tab")
    }
    if (page.context().browser()?.browserType().name() !== "webkit" || (await target.getAttribute("href")) === null) throw new Error("keyboard: the control never got focus")
    await target.focus()
  }
  await reach(page.getByRole("link", { name: "New" }))
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("raise-form")).toBeVisible()
  await reach(page.getByLabel(/Short description/))
  await page.keyboard.type("By keyboard")
  await reach(page.getByRole("button", { name: "Submit request" }))
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("ticket-view")).toBeVisible()
  await reach(page.getByRole("link", { name: "Back to the queue" }))
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("queue-table")).toBeVisible()
  await reach(page.getByRole("link", { name: "Open INC0001" }))
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("ticket-view")).toBeVisible()
})
