// S76 acceptance kit, browser part (TICK-1532; docs/acceptance/S76/README.md; ADR-013-A2 tests 1, 2, 3 and 8). Run by
// scripts/acceptance/s76.sh against a fresh stack with NO routing workflow. The script raises the tickets and passes the
// ids and names in S76_*. Screenshots go to S76_EVIDENCE (default docs/acceptance/S76/evidence).
import { mkdirSync } from "node:fs"
import { join } from "node:path"
import { fileURLToPath } from "node:url"
import type { Page } from "@playwright/test"

import { expect, test } from "./guards/fixture.ts"
import { env, signInRequester } from "./portal/stack.ts"

const EVIDENCE = process.env.S76_EVIDENCE ?? fileURLToPath(new URL("../../docs/acceptance/S76/evidence", import.meta.url))
mkdirSync(EVIDENCE, { recursive: true })
const shot = (page: Page, name: string) => page.screenshot({ path: join(EVIDENCE, `${name}.png`), fullPage: true })
const need = (k: string) => process.env[k] ?? ""
const ADMIN = { username: env("NAVA_FULFILLER_USER", "admin@tenant-a.test"), password: env("NAVA_FULFILLER_PASSWORD", "dev-only-admin-a") }
const ALICE = { username: "alice@tenant-a.test", password: "dev-only-alice" }
// agent-emea is only in the org unit /ou/EMEA, which is not a group: a tenant A user in no group.
const NOGROUP = { username: "agent-emea@tenant-a.test", password: "dev-only-agent-emea" }

async function origins(guard: Parameters<Parameters<typeof test>[2]>[0]["guard"]) {
  const res = await guard.page.request.get("/console/config.json")
  const { issuer } = (await res.json()) as { issuer: string }
  guard.setOrigins(new URL(res.url()).origin, issuer)
}
const rows = (page: Page) => page.getByTestId("queue-table").getByRole("link", { name: /^Open / }).allInnerTexts()

test("AC1 @ac1: a portal ticket is under No group, counted, and not under My groups", async ({ guard }) => {
  const { page } = guard
  await origins(guard)
  const number = need("S76_PORTAL_NUMBER")
  const noGroup = need("S76_NOGROUP_TOTAL")
  await signInRequester(page, ADMIN)
  await page.goto("/workspace?states=new,in_progress")
  await expect(page.getByRole("tab", { name: `No group (${noGroup})` })).toBeVisible({ timeout: 30_000 })
  await expect(page.getByTestId("queue-table")).toBeVisible()
  const mine = await rows(page)
  expect(mine, "the admins' own ticket is under My groups").toContain(need("S76_ADMIN_NUMBER"))
  expect(mine, "not under My groups").not.toContain(number)
  await shot(page, "ac1-my-groups")
  await guard.a11y(page, "AC1 My groups with the No group tab")
  await page.getByRole("tab", { name: /^No group/ }).click()
  await expect(page).toHaveURL(/view=none/)
  await expect(page.getByTestId("queue-table")).toContainText(number)
  await expect(page.getByTestId("queue-table")).toContainText(`${noGroup} tickets`)
  await shot(page, "ac1-no-group")
  await guard.a11y(page, "AC1 No group")
  await guard.storage(page, "S76 AC1")
})

test("AC2 @ac2: the admin gives it to a group they are not in: one save, out of No group, in a member's queue", async ({ guard }) => {
  const { page } = guard
  await origins(guard)
  const number = need("S76_PORTAL_NUMBER")
  const other = need("S76_OTHER_GROUP_PATH") // a group of the tenant the admin is not in
  await signInRequester(page, ADMIN)
  await page.goto("/workspace?view=none&states=new,in_progress")
  let saves = 0
  page.on("request", (r) => void (r.method() === "PATCH" && saves++))
  await page.getByRole("link", { name: `Open ${number}` }).click()
  await expect(page.getByTestId("ticket-view")).toBeVisible()
  await page.getByLabel("Group", { exact: true }).selectOption({ label: other })
  await expect(page.getByTestId("ticket-toast")).toContainText("Saved")
  expect(saves, "one PATCH").toBe(1)
  await page.getByRole("tab", { name: "History" }).click()
  await expect(page.getByTestId("ticket-history")).toContainText(other)
  await shot(page, "ac2-handed-over")
  await page.goto("/workspace?view=none&states=new,in_progress")
  await expect(page.getByTestId("queue-table")).toBeVisible()
  expect(await rows(page), "left No group").not.toContain(number)
})

test("AC2 @member: the handed-over ticket is in alice's My groups queue", async ({ guard }) => {
  const { page } = guard
  await origins(guard)
  await signInRequester(page, ALICE)
  await page.goto("/workspace?states=new,in_progress")
  await expect(page.getByTestId("queue-table")).toBeVisible({ timeout: 30_000 })
  expect(await rows(page), "in a member's queue").toContain(need("S76_PORTAL_NUMBER"))
  await shot(page, "ac2-member-queue")
})

test("AC3 @ac3: a service-desk member who is not an admin sees only what the policy lets them, and picks only their own groups", async ({ guard }) => {
  const { page } = guard
  await origins(guard)
  await signInRequester(page, ALICE)
  const groups: string[] = []
  page.on("request", (r) => void (new URL(r.url()).pathname === "/api/v1/groups" && groups.push(r.url())))
  await page.goto("/workspace?view=none&states=new,in_progress")
  await expect(page.getByTestId("queue-table")).toBeVisible({ timeout: 30_000 })
  expect(await rows(page), "only the ticket alice raised").toEqual([need("S76_ALICE_NUMBER")])
  await shot(page, "ac3-alice-no-group")
  await page.getByRole("link", { name: `Open ${need("S76_ALICE_NUMBER")}` }).click()
  await expect(page.getByTestId("ticket-view")).toBeVisible()
  const options = await page.locator("#ticket-group option:not([disabled])").allInnerTexts()
  expect(options, "her own groups only").toEqual(need("S76_ALICE_GROUPS").split(","))
  expect(groups, "no /groups request").toEqual([])
  await shot(page, "ac3-alice-picker")
})

test("AC4 @ac4: a user in no group opens No group; with the assignment group masked there is no tab", async ({ guard }) => {
  const { page } = guard
  await origins(guard)
  await signInRequester(page, NOGROUP)
  await page.goto("/workspace?states=new,in_progress")
  await expect(page.getByTestId("queue-no-groups")).toBeVisible({ timeout: 30_000 })
  await page.getByRole("tab", { name: /^No group/ }).click()
  await expect(page.getByTestId("queue-table")).toBeVisible()
  await shot(page, "ac4-no-group-user")
})

test("AC4 masked @masked: no tab and no count request, with or without view=none", async ({ guard }) => {
  const { page } = guard
  await origins(guard)
  await signInRequester(page, NOGROUP)
  const counts: string[] = []
  page.on("request", (r) => void (decodeURIComponent(r.url()).includes("[empty]") && counts.push(r.url())))
  for (const path of ["/workspace", "/workspace?view=none"]) {
    await page.goto(path)
    await expect(page.getByTestId("queue-unavailable")).toBeVisible({ timeout: 30_000 })
    await expect(page.getByRole("tab")).toHaveCount(0)
  }
  expect(counts).toEqual([])
  await shot(page, "ac4-masked-no-tab")
})
