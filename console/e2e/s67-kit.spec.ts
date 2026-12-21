// S67 acceptance kit, browser part (TICK-1622, ADR-016; docs/acceptance/S67/README.md): the "Organization suspended"
// notice and its Retry button against the real API. Run by scripts/acceptance/s67.sh on a fresh stack, which raises one
// incident as alice (tenant A) and one as bob (tenant B), waits until the kit's workflow has finished with both, and
// passes them in S67_*. The suspension and the reactivation are the real nava-operator's (S67_OPERATOR, with its
// NAVA_OPERATOR_* sign-in in the environment). suspended-stub.spec.ts covers the notice in three engines with a faked 403.
import { execFile } from "node:child_process"
import { mkdirSync } from "node:fs"
import { join } from "node:path"
import { fileURLToPath } from "node:url"
import { promisify } from "node:util"
import type { Page, Response } from "@playwright/test"

import { call, TENANT_B_USER, token } from "./category/seed.ts"
import { expect, test } from "./guards/fixture.ts"
import { signInRequester } from "./portal/stack.ts"

const run = promisify(execFile)
const EVIDENCE = process.env.S67_EVIDENCE ?? fileURLToPath(new URL("../../docs/acceptance/S67/evidence", import.meta.url))
const TOTP = fileURLToPath(new URL("../../scripts/acceptance/operator-totp.mjs", import.meta.url))
const ALICE = { username: "alice@tenant-a.test", password: "dev-only-alice" }
const DETAIL = "Your organization's access is suspended. Contact your administrator."

mkdirSync(EVIDENCE, { recursive: true })
const shot = (page: Page, name: string) => page.screenshot({ path: join(EVIDENCE, `${name}.png`), fullPage: true })

function need(name: string): string {
  const v = process.env[name]
  if (!v) throw new Error(`${name} is not set: run scripts/acceptance/s67.sh`)
  return v
}

/** Runs nava-operator with a fresh one-time code; a refusal fails the test with the command's own message. */
async function operator(...args: string[]) {
  const { stdout: code } = await run(process.execPath, [TOTP])
  await run(need("S67_OPERATOR"), args, { env: { ...process.env, NAVA_OPERATOR_TOTP: code } })
}

const isGet = (r: Response, path: string) => r.request().method() === "GET" && new URL(r.url()).pathname === path
const row = (page: Page, title: string) => page.getByTestId("my-requests").getByRole("row").filter({ hasText: title })

test("steps 2 and 4: suspended mid-session, the notice stays on Retry; reactivated, Retry brings the same session and data back", async ({ guard, browser, baseURL }) => {
  const { page } = guard
  const tenant = need("S67_TENANT_A")
  const title = need("S67_ALICE_TITLE")
  const bobTitle = need("S67_BOB_TITLE")
  const config = await page.request.get("/console/config.json")
  guard.setOrigins(new URL(config.url()).origin, ((await config.json()) as { issuer: string }).issuer)
  const me = (await call(await token(ALICE), "GET", "/api/v1/me")).body as { display_name?: string | null; tenant_display_name?: string | null }

  const other = await browser.newContext({ baseURL })
  try {
    const bob = await other.newPage()
    await signInRequester(bob, TENANT_B_USER)
    await expect(row(bob, bobTitle)).toBeVisible()

    // 1. Alice is signed in, on her list of requests.
    await signInRequester(page, ALICE)
    await expect(row(page, title)).toBeVisible()
    const before = await row(page, title).innerText()
    const number = (await row(page, title).getByRole("link").innerText()).trim()
    const shown = await page.content()
    const tenantData = [title, number, me.display_name, me.tenant_display_name].filter((v): v is string => !!v && shown.includes(v))
    expect(tenantData).toEqual(expect.arrayContaining([title, number]))
    // From here on, any page load is a sign-in: the session lives in memory only.
    const pageLoads: string[] = []
    page.on("request", (r) => {
      if (r.isNavigationRequest()) pageLoads.push(new URL(r.url()).pathname)
    })

    // 2. The operator suspends A; Alice's one click gets the notice. The list also refreshes itself every 30 s:
    // suspend right after a refresh, so it is the click that meets the suspension.
    await page.waitForResponse((r) => isGet(r, "/api/v1/records/incident"), { timeout: 45_000 })
    await operator("tenant", "suspend", tenant, "--reason", "nonpayment", "--reference", "S67-UI-1", "--confirm-domain", need("S67_DOMAIN_A"))
    await expect(row(page, title), "nothing has told the page yet").toBeVisible()
    const refused = page.waitForResponse((r) => new URL(r.url()).pathname.startsWith("/api/v1/") && r.status() === 403)
    await row(page, title).getByRole("link").click()
    expect(await (await refused).json()).toMatchObject({ code: "tenant_suspended", detail: DETAIL })
    const notice = page.getByRole("heading", { name: "Organization suspended" })
    await expect(notice).toBeVisible()
    await expect(page.getByRole("alert")).toHaveText(DETAIL)
    await expect(page.getByTestId("account-menu")).toHaveCount(0)
    const left = await page.content()
    expect(tenantData.filter((v) => left.includes(v)), "tenant data left on the page").toEqual([])
    await shot(page, "step2-suspended-notice")
    await guard.a11y(page, "suspended")
    await guard.storage(page, "suspended")

    // 3. Retry while A is still suspended: asked again, refused again, the notice stays.
    const retry = page.getByRole("button", { name: "Retry" })
    const asked: string[] = []
    page.on("request", (r) => {
      const { pathname } = new URL(r.url())
      if (pathname.startsWith("/api/")) asked.push(pathname)
    })
    const again = page.waitForResponse((r) => isGet(r, "/api/v1/me"))
    await retry.click()
    expect((await again).status()).toBe(403)
    await expect(retry).toBeVisible() // the answer has been handled: the button no longer says "Checking access…"
    await expect(notice).toBeVisible()
    await expect(page.getByRole("alert")).toHaveText(DETAIL)

    // 4. Bob's console meanwhile: the same click opens his request.
    const answered = bob.waitForResponse((r) => new URL(r.url()).pathname.startsWith("/api/v1/records/incident/"))
    await row(bob, bobTitle).getByRole("link").click()
    expect((await answered).status()).toBe(200)
    await expect(bob.getByTestId("request-view")).toContainText(bobTitle)
    await expect(bob.getByRole("heading", { name: "Organization suspended" })).toHaveCount(0)

    // 5. Reactivated: Retry opens the request she had clicked, and her list is as it was, with no page load in between.
    // First: since the notice appeared only Retry's one request went out. A console that left the notice, even for a moment, asks for more.
    expect(asked, "requests while suspended").toEqual(["/api/v1/me"])
    await operator("tenant", "reactivate", tenant, "--reason", "payment_received", "--reference", "S67-UI-2", "--yes")
    await expect(notice).toBeVisible()
    await retry.click()
    await expect(page.getByTestId("request-view")).toContainText(title)
    await expect(page.getByTestId("request-view").getByRole("heading", { level: 1 })).toHaveText(number)
    await expect(notice).toHaveCount(0)
    await shot(page, "step5-back-after-retry")
    await page.getByTestId("request-view").getByRole("link", { name: "My requests" }).click()
    await expect(row(page, title)).toBeVisible()
    expect(await row(page, title).innerText(), "the same data").toBe(before)
    expect(pageLoads, "page loads since the suspension: a sign-in page would be one").toEqual([])
  } finally {
    await other.close()
  }
})
