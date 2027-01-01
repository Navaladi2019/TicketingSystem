// TICK-1616 (Epic 26 AC1, ADR-013 D8 CI-C8): the cross-role journey on the real stack (the console_e2e stack case), in
// Chromium, Firefox and WebKit. The seeded requester raises an incident in the portal (e2e/portal/journey.ts), the
// seeded fulfiller opens that same record from the workspace queue, takes it, adds a work note and resolves it
// (e2e/workspace/journey.ts), and the requester then sees it resolved, with the public reply and never the work note.
// One guarded context for all three parts, so the HAR contract (CI-C1), storage (CI-C3) and axe (CI-C7) cover each.
//
// Between the two roles, the API does what the stack's missing routing workflow and the incident model need: the CI
// stack publishes no routing workflow (the S48 kit publishes its own), so a portal ticket has no group and is not in
// the fulfiller's My groups queue; and the model has no way from `new` straight to `resolved`. As tenant A's admin the
// test gives the ticket to the admins group and starts it (new -> in_progress), as the stub run sets `in_progress`.
import type { Page } from "@playwright/test"

import { call, token, USERS } from "./category/seed.ts"
import { expect, test } from "./guards/fixture.ts"
import { portalJourney, requestViewA11y } from "./portal/journey.ts"
import { env, signInRequester, signOut } from "./portal/stack.ts"
import { incident, state } from "./portal/actions.ts"
import { fulfillerJourney } from "./workspace/journey.ts"

const FULFILLER = { username: env("NAVA_FULFILLER_USER", "admin@tenant-a.test"), password: env("NAVA_FULFILLER_PASSWORD", "dev-only-admin-a") }

/** Signs in and waits for the landing page's own requests, so the next goto cannot cut one short (WebKit, see portal-stack.spec.ts). */
async function settle(page: Page, user?: { username: string; password: string }) {
  await signInRequester(page, user)
  await page.waitForLoadState("networkidle")
}

/** Routes the ticket to the fulfiller's admins group and starts it, as tenant A's admin through the public API. */
async function routeAndStart(id: string) {
  const admin = await token(USERS.fulfiller)
  const me = await call(admin, "GET", "/api/v1/me")
  expect(me.status, me.text).toBe(200)
  const admins = (me.body as { group_paths: { id: string; path: string }[] }).group_paths.find((g) => g.path.endsWith("/admins"))
  expect(admins, "the fulfiller is in tenant A's admins group").toBeTruthy()
  const got = await call(admin, "GET", `/api/v1/records/incident/${id}`)
  expect(got.status, got.text).toBe(200)
  const routed = await call(admin, "PATCH", `/api/v1/records/incident/${id}`, { data: { assignment_group: admins!.id } }, { "if-match": `W/"${(got.body as { version: number }).version}"` })
  expect(routed.status, routed.text).toBe(200)
  const started = await call(admin, "POST", `/api/v1/records/incident/${id}/transitions`, { to: "in_progress" }, { "if-match": `W/"${(routed.body as { version: number }).version}"` })
  expect(started.status, started.text).toBe(200)
}

test("CI-C8 cross-role journey (stack): the requester raises in the portal, the fulfiller resolves it in the workspace, the requester sees it resolved", async ({ guard }) => {
  test.slow()
  const { page } = guard
  const res = await page.request.get("/console/config.json")
  const { issuer } = (await res.json()) as { issuer: string }
  guard.setOrigins(new URL(res.url()).origin, issuer)
  guard.forbid(env("S47_TENANT_A_NAME", "Acme Corp"))
  const run = `${Date.now()}-${test.info().project.name}`
  const note = `CI-C8 work note ${run}`
  const reply = `CI-C8 public reply ${run}`

  // 1. The requester raises a fresh incident in the portal.
  const { number } = await portalJourney({ guard, title: `CI-C8 cross-role ${run}`, signIn: (p) => settle(p) })
  const id = new URL(page.url()).pathname.match(/^\/portal\/requests\/incident\/([^/]+)$/)?.[1] ?? ""
  expect(id, "the portal journey ends on the request's page").toBeTruthy()
  expect(await state(id)).toBe("new")
  await signOut(page)

  // 2. The fulfiller works the same record from the queue to resolved. A second open ticket stays in the queue: a queue
  // with nothing left shows an empty state, not the table in which the journey checks that the resolved ticket is gone.
  await routeAndStart(await incident(`CI-C8 stays open ${run}`, []))
  await routeAndStart(id)
  await fulfillerJourney({ guard, number, note, reply, signIn: (p) => settle(p, FULFILLER) })
  expect(await state(id), "the API holds the fulfiller's resolve").toBe("resolved")
  await signOut(page)

  // 3. The requester sees it resolved, with the public reply and the resolve message, never the work note.
  await settle(page)
  await page.goto(`/portal/requests/incident/${id}`)
  // A full load signs in again (the session is in memory): allow for the round trip.
  await expect(page.getByTestId("request-view")).toContainText("State: resolved", { timeout: 20_000 })
  await expect(page.getByTestId("request-comments")).toContainText(reply)
  await expect(page.getByTestId("request-comments")).toContainText("Fixed, please confirm.")
  expect(await page.locator("body").innerText()).not.toContain(note)
  await requestViewA11y(guard, page, "portal: the request, resolved")
  await guard.storage(page, "cross-role journey end")
})
