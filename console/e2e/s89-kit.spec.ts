// S89 acceptance kit, browser part (TICK-1959; docs/acceptance/S89/README.md; ADR-024 D7, D8, D11): checks 1 to 4 on
// the ticket's Workflows card and the run page. Run by scripts/acceptance/s89.sh, one tag at a time, on a stack whose
// nava-core embeds this branch's console. The Bruno folder S89-kit has published the workflows; the script passes the
// run id in S89_RUN and the ticket of the check in S89_TICKET.
// The guard fails a test on any violation of the console's security policy and on any request that goes anywhere but
// to the console or the sign-in service. Screenshots go to S89_EVIDENCE (default docs/acceptance/S89/evidence).
import { mkdirSync } from "node:fs"
import { join } from "node:path"
import { fileURLToPath } from "node:url"
import type { Browser, Locator, Page } from "@playwright/test"

import { call, token } from "./category/seed.ts"
import { expect, test, type Guard } from "./guards/fixture.ts"
import { signInRequester } from "./portal/stack.ts"
import { axeFindsNothing } from "./workflows/builder.ts"

const EVIDENCE = process.env.S89_EVIDENCE ?? fileURLToPath(new URL("../../docs/acceptance/S89/evidence", import.meta.url))
mkdirSync(EVIDENCE, { recursive: true })
const shot = (page: Page, name: string) => page.screenshot({ path: join(EVIDENCE, `${name}.png`) })

const RUN = process.env.S89_RUN ?? ""
const TICKET = process.env.S89_TICKET ?? ""
const TYPE = `s89k_ticket_${RUN}`
const TICKET_PAGE = `/workspace/tickets/${TYPE}/${TICKET}`
const ADMIN = { username: "admin@tenant-a.test", password: "dev-only-admin-a" }
/** The second administrator, who may not see the salary. */
const SECOND = { username: "admin2@tenant-a.test", password: "dev-only-admin2" }
const ALICE = { username: "alice@tenant-a.test", password: "dev-only-alice" }
/** A workflow without a name is shown by its key; only "approves" has one. */
const named = (flow: string) => (flow === "approves" ? "Approval" : `s89k_${flow}_${RUN}`)

test.beforeAll(() => expect(RUN && TICKET, "S89_RUN and S89_TICKET: run scripts/acceptance/s89.sh, not this file").not.toBe(""))

/**
 * Waits until every /api/ answer has arrived and its body has been read. Chromium drops the bodies of a page that is
 * left, and the guard rightly fails a test that forbids a value when it could not read one (s87-kit.spec.ts does the same).
 */
const settle = new WeakMap<Page, () => Promise<void>>()
function trackApi(page: Page) {
  const pending = new Set<unknown>()
  const reads: Promise<unknown>[] = []
  const isApi = (url: string) => new URL(url).pathname.startsWith("/api/")
  page.on("request", (r) => void (isApi(r.url()) && pending.add(r)))
  page.on("requestfinished", (r) => void pending.delete(r))
  page.on("requestfailed", (r) => void pending.delete(r))
  page.on("response", (r) => void (isApi(r.url()) && reads.push(r.text().catch(() => undefined))))
  settle.set(page, async () => {
    await page.waitForLoadState("networkidle")
    await expect.poll(() => pending.size, { message: "/api/ calls still open before leaving the page" }).toBe(0)
    await Promise.all(reads)
  })
}

/** page.goto, once the page that is left has settled. */
async function open(page: Page, path: string) {
  await settle.get(page)?.()
  await page.goto(path)
}

async function start(guard: Guard, user: typeof ADMIN): Promise<Page> {
  const { page } = guard
  const res = await page.request.get("/console/config.json")
  const { issuer } = (await res.json()) as { issuer: string }
  guard.setOrigins(new URL(res.url()).origin, issuer)
  trackApi(page)
  await signInRequester(page, user)
  return page
}

/** Another computer: its own browser context, signed in on its own. */
async function elsewhere(browser: Browser, user: typeof ADMIN): Promise<Page> {
  const { baseURL, viewport } = test.info().project.use
  const page = await (await browser.newContext({ baseURL, viewport })).newPage()
  await signInRequester(page, user)
  return page
}

const card = (page: Page) => page.getByRole("region", { name: "Workflows", exact: true })
const steps = (page: Page) => page.getByRole("region", { name: "Steps", exact: true }).getByRole("listitem")
const details = (page: Page) => page.getByRole("region", { name: "Details", exact: true })

/** Opens the ticket and brings its Workflows card into view. */
async function openTicket(page: Page): Promise<Locator> {
  await open(page, TICKET_PAGE)
  const found = card(page)
  await expect(found.getByRole("listitem").first()).toBeVisible({ timeout: 30_000 })
  await found.scrollIntoViewIfNeeded()
  return found
}

async function viewRun(page: Page, flow: string) {
  await settle.get(page)?.()
  await card(page).getByRole("link", { name: `View run: ${named(flow)}`, exact: true }).click()
  await onRunPage(page, flow)
}

async function onRunPage(page: Page, flow: string) {
  await expect(page).toHaveURL(/\/admin\/workflow-runs\/[0-9a-f-]{36}$/)
  await expect(page.getByRole("heading", { level: 1, name: named(flow), exact: true })).toBeVisible({ timeout: 30_000 })
}

test("check 1 @three: three workflows, newest first; the service desk sees no step, time or reason", async ({ guard, browser }) => {
  const page = await start(guard, ALICE)
  const list = await openTicket(page)
  // The whole text of each row, so anything more in one of them fails. The running workflow stands at a timer: "Waiting".
  await expect(list.getByRole("listitem")).toHaveText([`${named("runs")}Waiting`, `${named("fails")}FailedA tenant admin can see why.`, `${named("approves")}Finished: Approved`])
  await expect(list.getByRole("link")).toHaveCount(0)
  await guard.a11y(page, "the ticket, as Alice")
  await shot(page, "1-service-desk")

  const admin = await elsewhere(browser, ADMIN)
  const theirs = await openTicket(admin)
  await expect(theirs.getByRole("listitem")).toHaveText([`${named("runs")}WaitingView run`, `${named("fails")}FailedView run`, `${named("approves")}Finished: ApprovedView run`])
  await shot(admin, "1-administrator")
  await admin.context().close()
})

test("check 2 @failed: the administrator sees the steps, their times, the failed step and the reason", async ({ guard }) => {
  const page = await start(guard, ADMIN)
  await openTicket(page)
  await viewRun(page, "fails")
  await expect(page.getByText("Failed at: close", { exact: true })).toBeVisible()
  await expect(page.getByText("The change was refused because the record can't move to that state.", { exact: true })).toBeVisible()
  await expect(steps(page)).toHaveCount(2)
  await expect(steps(page).nth(0)).toContainText(/^pauseTimer/)
  await expect(steps(page).nth(1)).toContainText("closeUpdate record. Failed: the state can't be changed that way")
  const times = await steps(page).locator("time").evaluateAll((all) => all.map((x) => Date.parse((x as HTMLTimeElement).dateTime)))
  expect(times, "a time at each step").toHaveLength(2)
  expect(times[1]! - times[0]!, "the timer of one second lies between them").toBeGreaterThanOrEqual(900)
  await expect(steps(page).locator("time").first()).toHaveText(/\d{2}:\d{2}$/)
  await expect(page.getByRole("button", { name: "Stop run" }), "it has ended").toHaveCount(0)
  await guard.a11y(page, "the failed run")
  await axeFindsNothing(page, "the failed run")
  await shot(page, "2-failed-run")
  await guard.storage(page, "S89 check 2")
})

test("check 3 @stop: the administrator stops a run that waits two days; a colleague's stop finds it ended", async ({ guard, browser }) => {
  const page = await start(guard, ADMIN)
  await openTicket(page)
  await viewRun(page, "waits")
  await expect(steps(page)).toHaveCount(1)
  await expect(steps(page)).toContainText(/Waiting until .*\d{2}:\d{2}$/)
  await shot(page, "3-waiting")

  // The colleague has the page open from before the stop, so it still offers the button.
  const colleague = await elsewhere(browser, SECOND)
  await colleague.goto(page.url())
  await onRunPage(colleague, "waits")
  await expect(colleague.getByRole("button", { name: "Stop run" })).toBeVisible()

  const press = async (on: Page, picture?: string) => {
    await on.getByRole("button", { name: "Stop run" }).click()
    const dialog = on.getByRole("dialog", { name: "Stop this workflow run?" })
    await expect(dialog).toContainText(`${named("waits")} will make no more changes to`)
    if (picture) {
      await guard.a11y(on, "the stop dialog")
      await shot(on, picture)
    }
    const answer = on.waitForResponse((r) => r.request().method() === "POST" && decodeURIComponent(r.url()).endsWith(":stop"))
    await dialog.getByRole("button", { name: "Stop run" }).click()
    const status = (await answer).status()
    await expect(dialog).toHaveCount(0)
    return status
  }
  expect(await press(page, "3-stop-dialog")).toBe(200)
  await expect(page.getByText("Run stopped.", { exact: true })).toBeVisible()
  await expect(steps(page)).toContainText("Stopped here")
  await expect(details(page)).toContainText("StateStopped")
  await expect(page.getByRole("button", { name: "Stop run" })).toHaveCount(0)
  await axeFindsNothing(page, "the stopped run")
  await shot(page, "3-stopped")

  expect(await press(colleague)).toBe(409)
  await expect(colleague.getByText("This run had already ended. Nothing was changed.", { exact: true })).toBeVisible()
  await expect(details(colleague)).toContainText("StateStopped")
  await expect(colleague.getByRole("button", { name: "Stop run" })).toHaveCount(0)
  await shot(colleague, "3-already-ended")
  await colleague.context().close()

  await expect((await openTicket(page)).getByRole("listitem")).toHaveText([`${named("waits")}StoppedView run`])
})

test("check 3 @changed: after the change, the stopped run's ticket still shows it as stopped", async ({ guard }) => {
  const page = await start(guard, ADMIN)
  await expect((await openTicket(page)).getByRole("listitem")).toHaveText([`${named("waits")}StoppedView run`])
  await expect(page.locator("body"), "what the workflow would have written").not.toContainText("went on")
  await shot(page, "3-ticket-after-change")
})

test("check 4 @salary: who may not see the salary sees neither the steps after the branch nor the second workflow", async ({ guard, browser }) => {
  // What the administrator who sees the salary gets, so that its absence below means something.
  const admin = await elsewhere(browser, ADMIN)
  const all = await openTicket(admin)
  await expect(all.getByRole("listitem")).toHaveCount(2)
  await expect(all.getByRole("listitem").filter({ hasText: named("highpay") })).toHaveText(`${named("highpay")}Finished: informedView run`)
  await expect(all.getByRole("listitem").filter({ hasText: named("branches") })).toHaveText(`${named("branches")}Finished: board_reviewView run`)
  await shot(admin, "4-sees-salary-card")
  await viewRun(admin, "branches")
  await expect(steps(admin)).toHaveCount(3)
  await expect(steps(admin).nth(2)).toContainText("End. Result: board_review")
  await expect(details(admin)).toContainText("Resultboard_review")
  await expect(admin.getByText(/^Further steps hidden/)).toHaveCount(0)
  await shot(admin, "4-sees-salary-run")
  await admin.context().close()
  const listed = await call(await token(ADMIN), "GET", `/api/v1/records/${TYPE}/${TICKET}/runs`)
  const hidden = (listed.body as { items: Array<{ id: string; workflow: { key: string } }> }).items.find((i) => i.workflow.key === named("highpay"))!.id

  // On no page, in no API answer and in no request of the second administrator's browser.
  guard.forbidValue(named("highpay"), "board_review")
  const page = await start(guard, SECOND)
  const list = await openTicket(page)
  await expect(list.getByRole("listitem")).toHaveText([`${named("branches")}FinishedView run`])
  await guard.a11y(page, "the ticket, without the salary")
  await shot(page, "4-card")
  await viewRun(page, "branches")
  await expect(steps(page)).toHaveCount(2)
  await expect(steps(page).nth(0)).toContainText(/^lookBranch/)
  await expect(steps(page).nth(0), "the way it took is hidden too").not.toContainText("Went to")
  await expect(steps(page).nth(1)).toHaveText("Further steps hidden. They depend on information you can't see.")
  await expect(details(page).getByRole("term").filter({ hasText: /^(Result|Ended)$/ }), "no result and no end time").toHaveCount(0)
  await guard.a11y(page, "the run, without the salary")
  await axeFindsNothing(page, "the run, without the salary")
  await shot(page, "4-further-steps-hidden")

  /** The page for a run's address, as text. */
  const pageFor = async (id: string) => {
    await open(page, `/admin/workflow-runs/${id}`)
    await expect(page.getByRole("heading", { level: 1, name: "We can't find this run" })).toBeVisible({ timeout: 30_000 })
    await settle.get(page)!()
    return page.locator("body").innerText()
  }
  const unknown = await pageFor("00000000-0000-4000-8000-000000000000")
  expect(await pageFor(hidden), "the same page as for a run that doesn't exist").toBe(unknown)
  await shot(page, "4-other-workflow")
  await settle.get(page)!()
})
