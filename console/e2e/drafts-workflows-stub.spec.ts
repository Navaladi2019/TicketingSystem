// TICK-1880 (S87): the workflow screens of the drafts build under the console's real CSP, in three engines. The guard
// fails the test on any CSP violation or page error; React Flow draws the 200 steps a workflow may have (SP-1).
import { fileURLToPath } from "node:url"

import { expect, test } from "./guards/fixture.ts"
import { startStub, type Stub } from "./stub-server.ts"

const dist = fileURLToPath(new URL("../dist-drafts", import.meta.url))

let stub: Stub | undefined
test.afterEach(() => void stub?.server.close())

test("the list, the canvas with 200 steps and the outline", async ({ guard }) => {
  // Two full loads (each signs in again) and three axe runs, one over a large canvas.
  test.setTimeout(180_000)
  const { page } = guard
  stub = await startStub({ dist, me: { group_paths: [{ id: "g0", path: "admins" }] } })
  guard.setOrigins(stub.url, `${stub.url}/realms/nava`)

  await page.goto(stub.url + "/drafts/workflows")
  await expect(page.getByRole("row", { name: /Network incident escalation/ })).toBeVisible({ timeout: 30_000 })
  await guard.a11y(page, "workflow list")

  await page.getByRole("button", { name: "Network incident escalation", exact: true }).click()
  await expect(page.locator(".react-flow__node").first()).toBeVisible()
  await guard.a11y(page, "canvas")
  await page.getByText("Outline", { exact: true }).click()
  await expect(page.getByRole("region", { name: "Workflow outline" })).toBeVisible()
  await guard.a11y(page, "outline")

  await page.goto(stub.url + "/drafts/workflows/sample_200_steps")
  await expect(page.getByText("This workflow has 200 steps")).toBeVisible({ timeout: 30_000 })
  await expect.poll(() => page.locator(".react-flow__node").count(), { timeout: 60_000 }).toBeGreaterThanOrEqual(201)
  await expect(page.getByRole("link", { name: /React Flow/ })).toBeAttached()
})
