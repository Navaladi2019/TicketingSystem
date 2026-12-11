// TICK-1532 (S76, ADR-013-A2): the No group view and the tenant admin's group picker on the built console against the stub,
// in Chromium, Firefox and WebKit. ADR tests 1, 2, 3 and 8. The same flows run against the real stack in the S76 kit.
import { fileURLToPath } from "node:url"

import { expect, test } from "./guards/fixture.ts"
import { startStub, TENANTS, type Stub } from "./stub-server.ts"
import { GROUP, GROUP2, ME, workspaceApi } from "./workspace/api.ts"

const dist = fileURLToPath(new URL("../dist", import.meta.url))

let stub: Stub | undefined
test.afterEach(() => void stub?.server.close())

type Api = ReturnType<typeof workspaceApi>
/** Three tickets with a group and two with none, and the stub honouring the group filters. */
function seed(w: Api, noGroup: number) {
  w.ctl.byGroup = true
  w.ctl.records = w.ctl.records.slice(0, 3)
  for (let i = 0; i < noGroup; i++) {
    const n = 100 + i
    w.ctl.records.push({ id: `00000000-0000-4000-8000-${String(n).padStart(12, "0")}`, number: `INC${String(n).padStart(4, "0")}`, version: 1, schema_version: 1, state: "new", data: { short_description: `Portal ticket ${i + 1}`, requester: ME }, created_at: "2026-12-01T10:00:00Z", updated_at: "2026-12-01T10:00:00Z" })
  }
}

async function begin(guard: import("./guards/fixture.ts").Guard, w: Api, me: { groups: string[]; group_paths: { id: string; path: string }[] }) {
  stub = await startStub({ dist, api: w.api, me })
  guard.setOrigins(stub.url, `${stub.url}/realms/nava`)
  guard.forbid(TENANTS.acme.tenant_display_name)
  return stub
}

const admin = { groups: [GROUP], group_paths: [{ id: GROUP, path: "admins" }] }

test("S76 (stub): the admin sees portal tickets under No group, counted and not under My groups, and hands one to a group", async ({ guard }) => {
  test.slow()
  const w = workspaceApi()
  seed(w, 2)
  w.ctl.admin = true
  w.ctl.groups = [{ id: GROUP, path: "/admins" }, { id: GROUP2, path: "/service-desk" }]
  const s = await begin(guard, w, admin)
  const { page } = guard
  await page.goto(s.url + "/workspace")
  const table = page.getByTestId("queue-table")
  await expect(table).toBeVisible({ timeout: 15_000 })
  await expect(table).not.toContainText("Portal ticket")
  await expect(page.getByRole("tab", { name: "No group (2)" })).toBeVisible()
  await guard.a11y(page, "workspace queue, My groups with the No group tab")
  await page.getByRole("tab", { name: "No group (2)" }).click()
  await expect(page).toHaveURL(/view=none/)
  await expect(table).toContainText("Portal ticket 1")
  await guard.a11y(page, "workspace queue, No group")
  await page.getByRole("link", { name: "Open INC0100" }).click()
  const group = page.getByLabel("Group", { exact: true })
  await expect(group).toBeVisible({ timeout: 15_000 })
  // The admin is in /admins only, yet the picker offers the service desk, from GET /groups.
  await group.selectOption(GROUP2)
  await expect.poll(() => w.ctl.patches.length).toBe(1)
  expect(w.ctl.patches[0]!.body).toEqual({ data: { assignment_group: GROUP2 } })
  await page.goto(s.url + "/workspace?view=none")
  await expect(page.getByRole("tab", { name: "No group (1)" })).toBeVisible({ timeout: 15_000 })
  await expect(page.getByTestId("queue-table")).not.toContainText("Portal ticket 1")
  await guard.storage(page, "S76 no group")
})

test("S76 (stub): a non-admin sends no /groups request; a user in no group still opens No group", async ({ guard }) => {
  test.slow()
  const w = workspaceApi()
  seed(w, 1)
  const s = await begin(guard, w, { groups: [], group_paths: [] })
  const { page } = guard
  const groups = [] as string[]
  page.on("request", (r) => void (new URL(r.url()).pathname === "/api/v1/groups" && groups.push(r.url())))
  await page.goto(s.url + "/workspace")
  await expect(page.getByTestId("queue-no-groups")).toBeVisible({ timeout: 15_000 })
  await page.getByRole("tab", { name: /^No group/ }).click()
  await expect(page.getByTestId("queue-table")).toContainText("Portal ticket 1")
  await expect(page.getByTestId("queue-no-groups")).toHaveCount(0)
  await page.getByRole("link", { name: "Open INC0100" }).click()
  await expect(page.getByTestId("ticket-view")).toBeVisible({ timeout: 15_000 })
  expect(groups).toEqual([])
})

test("S76 (stub): with the assignment group masked there is no tab, even with view=none", async ({ guard }) => {
  test.slow()
  const w = workspaceApi()
  seed(w, 1)
  w.ctl.masked = ["assignment_group"]
  const s = await begin(guard, w, { groups: [GROUP], group_paths: [{ id: GROUP, path: "service-desk" }] })
  const { page } = guard
  const counts = [] as string[]
  page.on("request", (r) => {
    if (r.url().includes("%5Bempty%5D") || r.url().includes("[empty]")) counts.push(r.url())
  })
  await page.goto(s.url + "/workspace?view=none")
  await expect(page.getByTestId("queue-unavailable")).toBeVisible({ timeout: 15_000 })
  await expect(page.getByRole("tab")).toHaveCount(0)
  expect(counts).toEqual([])
  await guard.a11y(page, "workspace queue, assignment group masked")
})
