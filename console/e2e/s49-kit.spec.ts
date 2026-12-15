// S49 acceptance kit, browser part (TICK-1388; docs/acceptance/S49/README.md). Run by scripts/acceptance/s49.sh against a
// fresh stack as the seeded tenant admin of acme (admin@tenant-a.test) and two seeded requesters.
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
// A second requester: not the requester of the first one's ticket, so the default rules give them nothing on it.
const OTHER_REQUESTER = { username: env("NAVA_OTHER_REQUESTER_USER", "requester-apac@tenant-a.test"), password: env("NAVA_OTHER_REQUESTER_PASSWORD", "dev-only-requester-apac") }

/** An API token by password grant, as the script gets one. */
async function bearer(page: Page, user: typeof ADMIN) {
  const { issuer } = (await (await page.request.get("/console/config.json")).json()) as { issuer: string }
  const tok = await page.request.post(issuer + "/protocol/openid-connect/token", { form: { grant_type: "password", client_id: "nava-test", scope: "openid", username: user.username, password: user.password } })
  return { Authorization: "Bearer " + ((await tok.json()) as { access_token: string }).access_token }
}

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
  await expect(page.getByRole("link", { name: "Incident", exact: true })).toBeVisible()
  await shot(page, "ac1-types")
  await guard.a11y(page, "AC1 types")
  await page.getByRole("link", { name: "Incident", exact: true }).click()
  await expect(page.getByRole("list", { name: "Fields" })).toBeVisible()
  await shot(page, "ac1-incident")
  await guard.a11y(page, "AC1 incident")
})

test("AC1: a field change publishes a new Incident version; a safe change needs no backfill, so no banner shows", async ({ guard }) => {
  const { page } = guard
  await origins(guard)
  await signInRequester(page, ADMIN)
  const auth = await bearer(page, ADMIN)
  const before = (await (await page.request.get("/api/v1/entity-types/incident", { headers: auth })).json()) as { version: number }
  await page.goto("/admin/types/incident")
  await page.getByRole("link", { name: "Edit fields" }).click()
  await page.getByLabel("Field key").fill(`s49_site_${Date.now()}`)
  await page.getByRole("button", { name: "Add field" }).click()
  await page.getByRole("button", { name: "Publish new version" }).click()
  await expect(page.getByText(`Version ${before.version + 1}`).first()).toBeVisible({ timeout: 15_000 })
  await shot(page, "ac1-published")
  // Adding an optional field is a safe change: no backfill starts (or one already ended), so no banner and no failure list.
  // The running and failed banners are in admin-stub.spec.ts; the status and failures API in
  // internal/server/entitytypes_backfill_status_integration_test.go.
  await expect.poll(async () => {
    const v = (await (await page.request.get("/api/v1/entity-types/incident", { headers: auth })).json()) as { backfill?: { state: string; failed?: number } | null }
    return v.backfill?.state ?? "none"
  }, { timeout: 60_000 }).toMatch(/^(done|none)$/)
  await page.reload()
  await expect(page.getByRole("list", { name: "Fields" })).toBeVisible()
  await expect(page.getByTestId("backfill-banner")).toHaveCount(0)
  await shot(page, "ac1-backfill-done")
  await guard.a11y(page, "AC1 after publish")
})

test("AC2: a rule saved after someone else saved first shows the conflict, not an overwrite", async ({ guard }) => {
  const { page } = guard
  await origins(guard)
  await signInRequester(page, ADMIN)
  await page.goto("/admin/types/incident/access")
  await expect(page.getByRole("button", { name: /^Edit rule / }).first()).toBeVisible()
  // Someone else saves first: the admin's own token (password grant, as the script does) puts the policy back as a new version.
  const auth = await bearer(page, ADMIN)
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

/** A ticket raised by `user` through the API: its id, and the requester the server stamped on it. */
async function raise(page: Page, user: typeof ADMIN) {
  const res = await page.request.post("/api/v1/records/incident", {
    headers: { ...(await bearer(page, user)), "Idempotency-Key": crypto.randomUUID() },
    // Only the fields a requester may write (default_requester_new): the server stamps state new.
    data: { data: { short_description: `S49 explainer ${user.username}` } },
  })
  expect(res.status(), `${user.username} raises a ticket`).toBe(201)
  const rec = (await res.json()) as { id: string; data: { requester: string } }
  return { id: rec.id, requester: rec.data.requester }
}

/** Presses "Copy id" beside the first person named in the ticket's history and returns what reached the clipboard. */
async function copyFromHistory(page: Page, ticketId: string) {
  await page.goto(`/workspace/tickets/incident/${ticketId}`)
  await page.getByRole("tab", { name: "History" }).click()
  const history = page.getByTestId("ticket-history")
  await page.evaluate(() => navigator.clipboard.writeText(""))
  await history.getByRole("button", { name: /^Copy id of / }).first().click()
  await expect(history.getByRole("status").filter({ hasText: "Copied" })).toBeVisible()
  return page.evaluate(() => navigator.clipboard.readText())
}

test("AC2 explainer: a yes and a no for ids copied out of a ticket's history", async ({ guard }) => {
  const { page } = guard
  // The real clipboard: this kit runs in Chromium only.
  await guard.context.grantPermissions(["clipboard-read", "clipboard-write"])
  await origins(guard)
  await signInRequester(page, ADMIN)
  const theirs = await raise(page, REQUESTER)
  const other = await raise(page, OTHER_REQUESTER)

  const canRead = await copyFromHistory(page, theirs.id)
  expect(canRead, "the copied id is the requester's").toBe(theirs.requester)
  const cannotRead = await copyFromHistory(page, other.id)
  expect(cannotRead, "the copied id is the other requester's").toBe(other.requester)

  await page.goto("/admin/types/incident/access")
  const result = page.getByTestId("explain-result")
  const line = (term: string) => result.locator(`dt:text-is("${term}") + dd`)
  const explain = async (user: string) => {
    await page.getByLabel("User id").fill(user)
    await page.getByRole("button", { name: "Explain", exact: true }).click()
  }
  await page.getByLabel("Record id").fill(theirs.id)
  await explain(canRead)
  await expect(line("Decision")).toHaveText("allow")
  await expect(line("Policy")).toHaveText("default_requester")
  await shot(page, "ac2-explain-yes")
  await guard.a11y(page, "AC2 explain allow")
  await explain(cannotRead)
  await expect(line("Decision")).toHaveText("deny")
  await expect(line("Policy")).toHaveText("-")
  await shot(page, "ac2-explain-no")
  await guard.a11y(page, "AC2 explain deny")
})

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

// Run by s49.sh only while it holds acme's export lease (S49_LEASE_HELD=1), as a running export holds it.
test("AC3: a second export while one runs says already running", async ({ guard }) => {
  test.skip(process.env.S49_LEASE_HELD !== "1", "s49.sh holds the export lease for this test")
  const { page } = guard
  await origins(guard)
  await signInRequester(page, ADMIN)
  await page.goto("/admin/audit")
  await expect(page.getByTestId("audit-table")).toBeVisible()
  await page.getByRole("button", { name: "Export", exact: true }).click()
  await page.getByRole("button", { name: "Download export" }).click()
  await expect(page.getByRole("dialog")).toContainText("An export is already running for this tenant. Try again when it finishes.")
  await shot(page, "ac3-export-already-running")
  await guard.a11y(page, "AC3 export already running")
})
