// TICK-1382: the CI-C8 portal journey on the real stack (the console_e2e stack case), as the seeded requester,
// in Chromium, Firefox and WebKit. The stub run of the same journey is portal-stub.spec.ts.
import type { Page } from "@playwright/test"

import { expect, test } from "./guards/fixture.ts"
import { keyboardRaise, portalJourney } from "./portal/journey.ts"
import { env, signInRequester } from "./portal/stack.ts"
import { countPosts, incident, state } from "./portal/actions.ts"
import { TENANT_B_USER } from "./category/seed.ts"

async function guarded(guard: Parameters<Parameters<typeof test>[2]>[0]["guard"]) {
  const res = await guard.page.request.get("/console/config.json")
  const { issuer } = (await res.json()) as { issuer: string }
  guard.setOrigins(new URL(res.url()).origin, issuer)
  guard.forbid(env("S47_TENANT_A_NAME", "Acme Corp"))
}

// Both tests leave the portal home next. WebKit reports a request cut short by that navigation as a page error ("due to
// access control checks"), so wait for the home's own requests first, as category-stack.spec.ts does.
async function signInAndSettle(page: Page) {
  const list = page.waitForResponse((r) => new URL(r.url()).pathname === "/api/v1/records/incident")
  await signInRequester(page)
  await list
  await page.waitForLoadState("networkidle")
}

test("CI-C8 portal journey (stack): requester raises, lists, opens and comments; one record on a double click", async ({ guard }) => {
  test.slow()
  await guarded(guard)
  await portalJourney({ guard, title: `S47 journey ${Date.now()}`, signIn: signInAndSettle })
})

test("CI-C7 portal (stack): raise by keyboard alone", async ({ guard }) => {
  test.slow()
  await guarded(guard)
  await signInAndSettle(guard.page)
  await keyboardRaise(guard, "", `S47 keyboard ${Date.now()}`)
})

// TICK-1412: Reopen and Cancel as the seeded requester, through the real transitions routes.
test("S52 (stack): reopen with a comment, then cancel; a resolved request offers no cancel", async ({ guard }) => {
  test.slow()
  await guarded(guard)
  const { page } = guard
  const title = `S52 actions ${Date.now()}`
  const id = await incident(title, ["in_progress", "resolved"])
  await signInAndSettle(page)
  await page.goto(`/portal/requests/incident/${id}`)
  const actions = page.getByTestId("request-actions").getByRole("button")
  // A full load signs in again (the session is in memory): allow for the round trip.
  await expect(actions).toHaveText(["Reopen"], { timeout: 20_000 })

  await page.getByRole("button", { name: "Reopen" }).click()
  await page.getByLabel("Comment (optional)").fill("Still broken")
  await page.getByRole("dialog").getByRole("button", { name: "Reopen" }).click()
  await expect(page.getByTestId("request-view")).toContainText("State: in_progress")
  await expect(page.getByTestId("request-comments")).toContainText("Still broken")
  await expect(page.getByTestId("request-history")).toContainText("State")
  expect(await state(id)).toBe("in_progress")

  const posts = countPosts(page, id)
  await expect(actions).toHaveText(["Cancel request"])
  await page.getByRole("button", { name: "Cancel request" }).click()
  await page.getByRole("button", { name: "Keep request" }).click()
  await expect(page.getByRole("dialog")).toHaveCount(0)
  expect(posts()).toBe(0)
  await page.getByRole("button", { name: "Cancel request" }).click()
  await page.getByRole("dialog").getByRole("button", { name: "Cancel request" }).click()
  await expect(page.getByTestId("request-view")).toContainText("State: cancelled")
  await expect(page.getByTestId("request-actions")).toHaveCount(0)
  expect(posts()).toBe(1)
  expect(await state(id)).toBe("cancelled")
})

test("S52 (stack): another tenant's requester gets not-found and no actions", async ({ guard }) => {
  test.slow()
  await guarded(guard)
  const { page } = guard
  const title = `S52 isolation ${Date.now()}`
  const id = await incident(title, [])
  await signInRequester(page, TENANT_B_USER)
  await page.waitForLoadState("networkidle")
  await page.goto(`/portal/requests/incident/${id}`)
  await expect(page.getByTestId("state-not-found")).toBeVisible({ timeout: 20_000 })
  await expect(page.getByTestId("request-actions")).toHaveCount(0)
  expect(await page.locator("body").innerText()).not.toContain(title)
})
