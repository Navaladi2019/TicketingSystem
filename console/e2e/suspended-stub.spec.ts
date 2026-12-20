// TICK-1496 (CI-15): a suspended organization on the built console in three engines. The suspend API is
// TICK-1495, so the stub fakes the 403 `tenant_suspended` and then the 200 after reactivation.
import { fileURLToPath } from "node:url"

import { expect, test } from "./guards/fixture.ts"
import { startStub, TENANTS, type Stub } from "./stub-server.ts"

const dist = fileURLToPath(new URL("../dist", import.meta.url))
const DETAIL = "Your organization's access is suspended. Contact your administrator."

let stub: Stub | undefined
test.afterEach(() => void stub?.server.close())

for (const path of ["/portal", "/workspace", "/admin"]) {
  test(`mid-session on ${path}: the notice replaces the shell, Retry works after reactivation`, async ({ guard }) => {
    const { page } = guard
    let suspended = false
    stub = await startStub({ dist, me: { group_paths: [{ id: "g0", path: "admins" }] }, suspended: () => suspended })
    guard.setOrigins(stub.url, `${stub.url}/realms/nava`)
    guard.forbid(TENANTS.acme.tenant_display_name)
    await page.goto(stub.url + path)
    await expect(page.getByTestId("account-menu")).toBeVisible()
    await page.waitForLoadState("networkidle") // the screen has loaded: the next requests are the new area's
    // Open another area: its first requests answer 403 tenant_suspended. Suspend only once the menu is open.
    await page.getByTestId("account-menu").click()
    suspended = true
    await page.getByRole("menuitem", { name: path === "/portal" ? "Admin" : "Portal" }).click()
    await expect(page.getByRole("heading", { name: "Organization suspended" })).toBeVisible()
    await expect(page.getByRole("alert")).toHaveText(DETAIL)
    await expect(page.getByRole("heading", { name: "Organization suspended" })).toBeFocused()
    await expect(page.getByTestId("tenant-name")).toHaveCount(0)
    for (const name of ["Retry", "Sign in with another account"]) expect((await page.getByRole("button", { name }).boundingBox())!.height).toBe(44)
    await guard.a11y(page, "organization suspended")
    const calls = stub.stats.calls.length
    await page.getByRole("button", { name: "Retry" }).click()
    await expect(page.getByRole("heading", { name: "Organization suspended" })).toBeVisible()
    expect(stub.stats.calls.slice(calls).map((c) => c.path)).toEqual(["/api/v1/me"]) // Retry's request only
    suspended = false
    await page.getByRole("button", { name: "Retry" }).click()
    await expect(page.getByTestId("account-menu")).toBeVisible()
    await expect(page.getByRole("heading", { name: "Organization suspended" })).toHaveCount(0)
  })
}

test("at sign-in: the notice shows in place of the shell, with no redirect loop", async ({ guard }) => {
  const { page } = guard
  stub = await startStub({ dist, suspended: () => true })
  guard.setOrigins(stub.url, `${stub.url}/realms/nava`)
  await page.goto(stub.url + "/portal")
  await expect(page.getByRole("heading", { name: "Organization suspended" })).toBeVisible()
  await expect(page.getByRole("alert")).toHaveText(DETAIL)
  expect(stub.stats.authorizes).toBe(1)
  await guard.a11y(page, "organization suspended at sign-in")
})
