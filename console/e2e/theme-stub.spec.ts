/* eslint-disable no-restricted-syntax -- tenant colour values are the data under test, not styling. */
// S52 (TICK-1411) on the built console under the real CSP, in three engines: the admin saves a theme, the portal
// applies it through a constructed style sheet (no inline style, no CSS text), and another tenant keeps the defaults.
import { fileURLToPath } from "node:url"

import { expect, test } from "./guards/fixture.ts"
import { startStub, TENANTS, type Stub } from "./stub-server.ts"

const dist = fileURLToPath(new URL("../dist", import.meta.url))

let stub: Stub | undefined
test.afterEach(() => void stub?.server.close())

/** One theme per tenant, read and written as the API does it. */
function themeApi() {
  const themes = new Map<string, unknown>()
  return (tenant: () => string): NonNullable<Parameters<typeof startStub>[0]["api"]> =>
    (path, _q, req) => {
      if (path !== "/api/v1/tenant/settings/theme") return undefined
      if (req.method === "PUT") themes.set(tenant(), req.body)
      return { status: 200, body: themes.get(tenant()) ?? { light: {} }, headers: { etag: `"${themes.size}"` } }
    }
}

test("a saved theme reaches the portal after sign-in, light and dark, and not the other tenant", async ({ guard }) => {
  const { page } = guard
  // The stub records the tenant of each call before it asks for the answer.
  const api = themeApi()(() => stub!.stats.calls.at(-1)!.tenant!)
  stub = await startStub({ dist, me: { group_paths: [{ id: "g0", path: "admins" }] }, api })
  guard.setOrigins(stub.url, `${stub.url}/realms/nava`)
  guard.forbid(TENANTS.acme.tenant_display_name)
  const rootVar = (name: string) => page.evaluate((n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim(), name)

  await page.goto(stub.url + "/admin/theme")
  await page.getByRole("textbox", { name: "color-accent", exact: true }).fill("#0f766e")
  await page.getByRole("tab", { name: "Dark" }).click()
  await page.getByRole("textbox", { name: "color-accent", exact: true }).fill("#2dd4bf")
  await expect.poll(() => page.locator("[data-theme-preview]").evaluate((el) => getComputedStyle(el).getPropertyValue("--nava-color-accent").trim())).toBe("#2dd4bf")
  await guard.a11y(page, "theme editor")
  await page.getByRole("button", { name: "Save theme" }).click()
  await page.getByRole("link", { name: "Open portal →" }).click()
  await expect.poll(() => rootVar("--nava-color-accent")).toBe("#0f766e")
  await page.emulateMedia({ colorScheme: "dark" })
  await expect.poll(() => rootVar("--nava-color-accent")).toBe("#2dd4bf")
  await page.emulateMedia({ colorScheme: "light" })
  await guard.storage(page, "branded portal")

  await page.getByTestId("account-menu").click()
  await page.getByRole("menuitem", { name: "Switch tenant" }).click()
  await expect(page.getByTestId("tenant-name")).toContainText(TENANTS.globex.tenant_display_name)
  await page.waitForLoadState("networkidle")
  expect(await rootVar("--nava-color-accent")).toBe("#1f5fbf")
})
