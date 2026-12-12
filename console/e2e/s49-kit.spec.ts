// S49 acceptance kit, browser part (TICK-1388; docs/acceptance/S49/README.md). Run by scripts/acceptance/s49.sh against a
// fresh stack as the seeded tenant admin of acme (admin@tenant-a.test) and the seeded requester.
// Screenshots go to S49_EVIDENCE (default docs/acceptance/S49/evidence).
import { readFileSync, mkdirSync } from "node:fs"
import { join } from "node:path"
import { fileURLToPath } from "node:url"
import type { Page } from "@playwright/test"

import { expect, test } from "./guards/fixture.ts"
import { env, signInRequester } from "./portal/stack.ts"

const EVIDENCE = process.env.S49_EVIDENCE ?? fileURLToPath(new URL("../../docs/acceptance/S49/evidence", import.meta.url))
mkdirSync(EVIDENCE, { recursive: true })
const shot = (page: Page, name: string) => page.screenshot({ path: join(EVIDENCE, `${name}.png`), fullPage: true })
const ADMIN = { username: env("NAVA_ADMIN_USER", "admin@tenant-a.test"), password: env("NAVA_ADMIN_PASSWORD", "dev-only-admin-a") }
const REQUESTER = { username: env("NAVA_REQUESTER_USER", "requester-emea@tenant-a.test"), password: env("NAVA_REQUESTER_PASSWORD", "dev-only-requester-emea") }

async function origins(guard: Parameters<Parameters<typeof test>[2]>[0]["guard"]) {
  const res = await guard.page.request.get("/console/config.json")
  const { issuer } = (await res.json()) as { issuer: string }
  guard.setOrigins(new URL(res.url()).origin, issuer)
}

test("AC1: the entity types list and the Incident page open", async ({ guard }) => {
  const { page } = guard
  await origins(guard)
  await signInRequester(page, ADMIN)
  await page.goto("/admin")
  await expect(page.getByRole("link", { name: "Incident" })).toBeVisible()
  await shot(page, "ac1-types")
  await guard.a11y(page, "AC1 types")
  await page.getByRole("link", { name: "Incident" }).click()
  await expect(page.getByRole("list", { name: "Fields" })).toBeVisible()
  await shot(page, "ac1-incident")
  await guard.a11y(page, "AC1 incident")
})

test("AC2: a rule saved after someone else saved first shows the conflict, not an overwrite", async ({ guard }) => {
  const { page } = guard
  await origins(guard)
  await signInRequester(page, ADMIN)
  await page.goto("/admin/types/incident/access")
  await expect(page.getByRole("button", { name: /^Edit rule / }).first()).toBeVisible()
  // Someone else saves first: the admin's own token (password grant, as the script does) puts the policy back as a new version.
  const { issuer } = (await (await page.request.get("/console/config.json")).json()) as { issuer: string }
  const tok = await page.request.post(issuer + "/protocol/openid-connect/token", { form: { grant_type: "password", client_id: "nava-test", scope: "openid", username: ADMIN.username, password: ADMIN.password } })
  const auth = { Authorization: "Bearer " + ((await tok.json()) as { access_token: string }).access_token }
  const got = await page.request.get("/api/v1/entity-types/incident/access", { headers: auth })
  const policy = (await got.json()) as { version: number; rules: unknown; masks?: unknown }
  const put = await page.request.put("/api/v1/entity-types/incident/access", {
    headers: { ...auth, "If-Match": 'W/"' + policy.version + '"', "Idempotency-Key": crypto.randomUUID() },
    data: { rules: policy.rules, masks: policy.masks ?? [] },
  })
  expect(put.status()).toBe(200)
  await page.getByRole("button", { name: /^Edit rule / }).first().click()
  await page.getByRole("button", { name: "Save access rules" }).click()
  await expect(page.getByTestId("conflict")).toBeVisible()
  await shot(page, "ac2-conflict")
  await guard.a11y(page, "AC2 conflict")
})

// TODO(TICK-1387 PR 2, "copy id"): the explainer check. It needs the "copy id" button beside names in a ticket's history,
// which is in the second PR of TICK-1387. When it lands, replace this placeholder with: copy a person's id from a ticket's
// history, paste it into the explainer with the ticket's id, expect "allow" and a rule name; repeat for a person who
// cannot see the ticket and expect "deny"; screenshots ac2-explain-yes.png and ac2-explain-no.png.
test.fixme("AC2 explainer: a yes and a no from an id copied out of a ticket's history (PLACEHOLDER, waits for TICK-1387 PR 2)", async () => {})

test("AC3: the audit log shows record and configuration entries, an entry expands, and 31 days download as a non-empty file with no token in a URL", async ({ guard }) => {
  const { page } = guard
  await origins(guard)
  await signInRequester(page, ADMIN)
  const urls: string[] = []
  page.on("request", (r) => urls.push(r.url()))
  await page.goto("/admin/audit")
  await expect(page.getByTestId("audit-table")).toBeVisible()
  const table = page.getByTestId("audit-table")
  await expect(table).toContainText("record.")
  await expect(table).toContainText("config.")
  await shot(page, "ac3-audit")
  await guard.a11y(page, "AC3 audit log")
  await page.getByRole("button", { name: /^Entry / }).first().click()
  await expect(page.getByTestId("audit-inspector")).toBeVisible()
  await shot(page, "ac3-entry")
  await guard.a11y(page, "AC3 entry expanded")

  await page.getByRole("button", { name: "Export", exact: true }).click()
  const to = new Date().toISOString().slice(0, 10)
  const from = new Date(Date.now() - 30 * 86_400_000).toISOString().slice(0, 10)
  const dialog = page.getByRole("dialog")
  for (const [name, v] of [["From", from], ["To", to]] as const) {
    await dialog.getByRole("textbox", { name }).focus()
    await page.keyboard.press("Control+A")
    await page.keyboard.type(v)
  }
  await expect(page.getByTestId("export-range-error")).toHaveText("")
  const download = page.waitForEvent("download")
  await page.getByRole("button", { name: "Download export" }).click()
  const file = await download
  expect(readFileSync((await file.path())!).byteLength, "the export file is not empty").toBeGreaterThan(0)
  await expect(page.getByTestId("export-done")).toBeVisible()
  await shot(page, "ac3-export-done")
  await guard.a11y(page, "AC3 export done")

  // A 32-day range is refused before any request.
  const exportsBefore = urls.filter((u) => u.includes("/audit/entries:export")).length
  await dialog.getByRole("textbox", { name: "From" }).focus()
  await page.keyboard.press("Control+A")
  await page.keyboard.type(new Date(Date.now() - 31 * 86_400_000).toISOString().slice(0, 10))
  await expect(page.getByRole("button", { name: "Download export" })).toBeDisabled()
  await shot(page, "ac3-export-refused")
  expect(urls.filter((u) => u.includes("/audit/entries:export")).length).toBe(exportsBefore)
  // The HAR check: no URL the browser requested carries a token.
  for (const u of urls) expect(u, "a token in a URL").not.toMatch(/[?&#](access_)?token=|access_token|Bearer/i)
})

test("AC5: someone who is not an administrator and opens an admin address sees the permission-denied page", async ({ guard }) => {
  const { page } = guard
  await origins(guard)
  await signInRequester(page, REQUESTER)
  for (const path of ["/admin", "/admin/audit"]) {
    await page.goto(path)
    await expect(page.getByText("You don't have access to the admin console")).toBeVisible()
  }
  await shot(page, "ac5-denied")
  await guard.a11y(page, "AC5 denied")
})
