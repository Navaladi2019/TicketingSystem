// TICK-1387 (S49): the admin console on the built console against the stub, in Chromium, Firefox and WebKit:
// the entity types list, Incident, a new field, a publish, the backfill banner, a rule changed with the keyboard
// alone, a save that still sends `masks`, the explainer, and axe at every state.
import { fileURLToPath } from "node:url"

import { adminApi, ADMINS } from "./admin/api.ts"
import { expect, test } from "./guards/fixture.ts"
import { startStub, TENANTS, type Stub } from "./stub-server.ts"

const dist = fileURLToPath(new URL("../dist", import.meta.url))
const GROUP = "11111111-1111-4111-8111-111111111111"

let stub: Stub | undefined
test.afterEach(() => void stub?.server.close())

test("S49 admin (stub): list, Incident, add a field, publish, backfill banner, change a rule by keyboard, explain", async ({ guard }) => {
  test.slow()
  const api = adminApi()
  stub = await startStub({ dist, api: api.api, me: { groups: [GROUP], group_paths: [{ id: GROUP, path: "service-desk" }, { id: ADMINS, path: "admins" }] } })
  guard.setOrigins(stub.url, `${stub.url}/realms/nava`)
  guard.forbid(TENANTS.acme.tenant_display_name)
  const { page } = guard
  await page.goto(stub.url + "/admin")
  await expect(page.getByRole("link", { name: "Incident" })).toBeVisible({ timeout: 15_000 })
  await guard.a11y(page, "admin types list")

  await page.getByRole("link", { name: "Incident" }).click()
  await expect(page.getByRole("list", { name: "Fields" })).toContainText("Short description")
  await guard.a11y(page, "admin entity type")

  await page.getByRole("link", { name: "Edit fields" }).click()
  await page.getByLabel("Field key").fill("site")
  await page.getByRole("button", { name: "Add field" }).click()
  await expect(page.getByTestId("compat")).toContainText("safe")
  await guard.a11y(page, "admin edit fields")
  await page.getByRole("button", { name: "Publish new version" }).click()
  await expect(page.getByTestId("backfill-banner")).toContainText("more than 1,000", { timeout: 10_000 })
  expect(api.ctl.publishes).toHaveLength(1)
  await guard.a11y(page, "admin entity type with backfill")

  await page.getByRole("link", { name: "Access rules" }).click()
  await expect(page.getByTestId("rule-requester_read")).toBeVisible()
  await guard.a11y(page, "admin access rules")
  // A rule edited with the keyboard alone.
  await page.getByRole("button", { name: "Edit rule requester_read" }).focus()
  await page.keyboard.press("Enter")
  const name = page.getByLabel("Rule name")
  await name.focus()
  await page.keyboard.press("Control+A")
  await page.keyboard.type("requester_view")
  // Condition values typed key by key keep their commas.
  await page.getByRole("button", { name: "Add a condition" }).focus()
  await page.keyboard.press("Enter")
  await page.getByLabel("Operator").selectOption("in")
  const values = page.getByLabel("Values, comma separated")
  await values.focus()
  await page.keyboard.type("new, closed")
  await expect(values).toHaveValue("new, closed")
  await page.getByRole("button", { name: "Publish access" }).focus()
  await page.keyboard.press("Enter")
  await expect(page.getByText("Saved as access version 2.")).toBeVisible()
  expect(api.ctl.puts).toHaveLength(1)
  expect(api.ctl.puts[0]!.ifMatch).toBe('W/"1"')
  expect(api.ctl.puts[0]!.body.masks).toEqual([])
  expect(api.ctl.puts[0]!.body.rules.policies[0].name).toBe("requester_view")
  expect(JSON.stringify(api.ctl.puts[0]!.body.rules.policies[0].when)).toContain('"values":["new","closed"]')

  await page.getByLabel("Record id").fill("00000000-0000-4000-8000-000000000001")
  await page.getByLabel("User id").fill(GROUP)
  await page.getByRole("button", { name: "Explain", exact: true }).click()
  await expect(page.getByTestId("explain-result")).toContainText("allow")
  await guard.a11y(page, "admin explainer result")
  await guard.storage(page, "S49 admin")
})

// TICK-1621: with the 16px root every rem size is larger; the narrow admin screens must still fit.
test("admin (stub): no sideways page scroll or cut-off theme token names at 390px", async ({ guard }) => {
  test.slow()
  stub = await startStub({ dist, api: adminApi().api, me: { groups: [GROUP], group_paths: [{ id: GROUP, path: "service-desk" }, { id: ADMINS, path: "admins" }] } })
  guard.setOrigins(stub.url, `${stub.url}/realms/nava`)
  guard.forbid(TENANTS.acme.tenant_display_name)
  const { page } = guard
  await page.setViewportSize({ width: 390, height: 844 })
  const overflow = () => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  await page.goto(stub.url + "/admin/types/incident")
  await expect(page.getByRole("tab", { name: "Versions" })).toBeVisible({ timeout: 15_000 })
  expect(await overflow(), "entity type").toBeLessThanOrEqual(0)
  await page.getByRole("link", { name: "Access rules" }).click()
  await expect(page.getByTestId("rule-requester_read")).toBeVisible()
  expect(await overflow(), "access rules").toBeLessThanOrEqual(0)
  await page.goto(stub.url + "/admin/theme")
  const name = page.locator("label", { hasText: "color-accent-hover" })
  await expect(name).toBeVisible({ timeout: 15_000 })
  expect(await name.evaluate((el) => el.scrollWidth - el.clientWidth), "token name").toBeLessThanOrEqual(0)
})
