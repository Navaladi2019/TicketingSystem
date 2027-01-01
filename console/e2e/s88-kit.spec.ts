// S88 acceptance kit, browser part (TICK-1971; docs/acceptance/S88/README.md; ADR-024 D8, D9, ADR-024-E4): checks 1 to 7
// on the workflow's board, the ticket's Workflows card and the run page. Run by scripts/acceptance/s88.sh, one tag at a time, on a stack whose
// nava-core embeds this branch's console. The Bruno folder S88-kit has published the workflows; the script passes the
// run id in S88_RUN, the ticket of the check in S88_TICKET and the runs it opens directly in S88_RUNS.
// The guard fails a test on any violation of the console's security policy and on any request that goes anywhere but
// to the console or the sign-in service. Screenshots go to S88_EVIDENCE (default docs/acceptance/S88/evidence).
import { mkdirSync } from "node:fs"
import { join } from "node:path"
import { fileURLToPath } from "node:url"
import type { Browser, Locator, Page } from "@playwright/test"

import { call, token } from "./category/seed.ts"
import { expect, test, type Guard } from "./guards/fixture.ts"
import { signInRequester } from "./portal/stack.ts"
import { axeFindsNothing, row } from "./workflows/builder.ts"

const EVIDENCE = process.env.S88_EVIDENCE ?? fileURLToPath(new URL("../../docs/acceptance/S88/evidence", import.meta.url))
mkdirSync(EVIDENCE, { recursive: true })
const shot = (page: Page, name: string) => page.screenshot({ path: join(EVIDENCE, `${name}.png`), animations: "disabled" })

const RUN = process.env.S88_RUN ?? ""
const TICKET = process.env.S88_TICKET ?? ""
const RUNS = (process.env.S88_RUNS ?? "").split(",")
const TYPE = `s88k_ticket_${RUN}`
const RECORD = `/api/v1/records/${TYPE}/${TICKET}`
const TICKET_PAGE = `/workspace/tickets/${TYPE}/${TICKET}`
const ADMIN = { username: "admin@tenant-a.test", password: "dev-only-admin-a" }
/** The second administrator, who may not see the salary. */
const SECOND = { username: "admin2@tenant-a.test", password: "dev-only-admin2" }
/** Reads the tickets assigned to the auditors only, and no salary. */
const AUDITOR = { username: "auditor@tenant-a.test", password: "dev-only-auditor-a" }
/** The kit's workflows have no names, so the screens show their keys. */
const named = (flow: string) => `s88k_${flow}_${RUN}`

test.beforeAll(() => expect(RUN && TICKET, "S88_RUN and S88_TICKET: run scripts/acceptance/s88.sh, not this file").not.toBe(""))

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

const retryButton = (page: Page) => page.getByRole("button", { name: "Retry", exact: true })

async function openRun(page: Page, id: string, flow: string) {
  await open(page, `/admin/workflow-runs/${id}`)
  await onRunPage(page, flow)
}

/** Presses Retry and confirms; the dialog must say where the new run starts. */
async function retry(page: Page, where: string, picture?: string) {
  await retryButton(page).click()
  const dialog = page.getByRole("dialog", { name: "Retry this workflow run?" })
  await expect(dialog).toContainText(where)
  if (picture) await shot(page, picture)
  await settle.get(page)?.()
  const answer = page.waitForResponse((r) => r.request().method() === "POST" && decodeURIComponent(r.url()).endsWith(":retry"))
  await dialog.getByRole("button", { name: "Retry run", exact: true }).click()
  return (await answer).status()
}

/** The page of the new run, once it has finished. */
async function landedOnRetry(page: Page, old: string): Promise<string> {
  await expect(page).toHaveURL((url) => /\/admin\/workflow-runs\/[0-9a-f-]{36}$/.test(url.pathname) && !url.pathname.endsWith(old), { timeout: 20_000 })
  const id = new URL(page.url()).pathname.split("/").pop()!
  const admin = await token(ADMIN)
  await expect
    .poll(async () => ((await call(admin, "GET", `/api/v1/workflow-runs/${id}`)).body as { state?: string }).state, { message: "the new run finishes", timeout: 60_000 })
    .toBe("finished")
  await settle.get(page)?.()
  await page.reload()
  await expect(details(page)).toContainText("StateFinished", { timeout: 30_000 })
  await expect(details(page)).toContainText("Started byRetry")
  return id
}

const entries = (page: Page) => page.getByRole("tablist", { name: "Failed runs and open runs by step" }).getByRole("tab")
const panel = (page: Page) => page.getByRole("tabpanel")
/** The tickets kits_s88.py makes for the board, as their cards show them. */
const tickets = (word: string, from: number, to: number) => Array.from({ length: to - from + 1 }, (_, i) => new RegExp(`S88 ${RUN} ${word} ${String(from + i).padStart(2, "0")}(?!\\d)`))

async function choose(page: Page, step: string) {
  const entry = entries(page).filter({ hasText: step })
  await entry.click()
  await expect(entry).toHaveAttribute("aria-selected", "true")
  await expect(panel(page).getByRole("heading", { level: 2, name: step, exact: true })).toBeVisible()
}

test("check 1 @board: Failed comes first with 3, each step has its count, and a step lists its tickets, oldest first", async ({ guard }) => {
  const page = await start(guard, ADMIN)
  await open(page, "/admin/workflows")
  const line = row(page, named("board"))
  await expect(line.getByRole("cell", { name: "3", exact: true })).toBeVisible({ timeout: 30_000 })
  await line.scrollIntoViewIfNeeded()
  await shot(page, "1-list")
  await page.getByRole("button", { name: `Actions for ${named("board")}` }).click()
  await settle.get(page)!()
  await page.getByRole("menuitem", { name: "See runs", exact: true }).click()
  await expect(page).toHaveURL(new RegExp(`/admin/workflows/${named("board")}/board`))
  await expect(entries(page)).toHaveText(["Failed3", "sort0", "at_desk20", "at_lab10", "place_order0", "done0"], { timeout: 30_000 })
  await expect(entries(page).first()).toHaveAttribute("aria-selected", "true")
  await expect(panel(page).getByRole("listitem")).toHaveText([...tickets("board", 1, 1), ...tickets("private", 2, 3)])
  for (const card of await panel(page).getByRole("listitem").all()) await expect(card).toContainText(/Failed .*\d:\d{2} at place_order/)
  await axeFindsNothing(page, "the board, failed runs")
  await shot(page, "1-failed")

  await choose(page, "at_desk")
  await expect(panel(page).getByRole("listitem")).toHaveText([...tickets("board", 4, 8), ...tickets("private", 9, 23)])
  await choose(page, "at_lab")
  await expect(panel(page)).toContainText("Oldest first")
  await expect(panel(page).getByRole("listitem")).toHaveText([...tickets("board", 24, 25), ...tickets("private", 26, 33)])
  await expect(panel(page).getByRole("listitem").first()).toContainText(/Waiting since .*\d:\d{2}/)
  await axeFindsNothing(page, "the board, one step")
  await shot(page, "1-step")

  await settle.get(page)!()
  await panel(page).getByRole("link", { name: /^View run/ }).first().click()
  await onRunPage(page, "board")
  await guard.storage(page, "S88 check 1")
})

test("check 2 @auditor: only the tickets the auditor may read are counted, and too many runs are called so", async ({ guard }) => {
  // On no page, in no API answer and in no request of the auditor's browser: the tickets the auditor may not read,
  // and the steps behind the choice on the salary.
  guard.forbidValue(`S88 ${RUN} private`, "peek", "by_hand")
  const page = await start(guard, AUDITOR)
  await open(page, `/admin/workflows/${named("board")}/board`)
  await expect(entries(page)).toHaveText(["Failed1", "sort0", "at_desk5", "at_lab2", "place_order0", "done0"], { timeout: 30_000 })
  await expect(panel(page).getByRole("listitem")).toHaveText(tickets("board", 1, 1))
  await choose(page, "at_desk")
  await expect(panel(page).getByRole("listitem")).toHaveText(tickets("board", 4, 8))
  await expect(page.getByText("Not all counted")).toHaveCount(0)
  await guard.a11y(page, "the auditor's board")
  await shot(page, "2-auditor")

  await open(page, `/admin/workflows/${named("crowd")}/board`)
  await expect(entries(page).filter({ hasText: "in_line" })).toHaveText("in_lineNot all counted", { timeout: 30_000 })
  await expect(entries(page).filter({ hasText: "Hidden step" })).toHaveText("Hidden stepNot all counted")
  await choose(page, "in_line")
  await expect(panel(page)).toContainText("Not all runs on this step were counted, because there are too many. Load more to see the rest.")
  await guard.a11y(page, "a step with too many runs")
  await shot(page, "2-too-many")
  await choose(page, "Hidden step")
  await expect(panel(page)).toContainText("These runs are on steps that depend on information you can't see.")
  await expect(panel(page)).toContainText("Not all runs on these steps were counted, because there are too many.")
  await expect(panel(page).getByRole("listitem")).toHaveText([new RegExp(`S88 ${RUN} past the salary`)])
  await shot(page, "2-hidden-step")
  await settle.get(page)!()
})

test("checks 3 and 4 @retry: correct the ticket and retry; the ticket shows both runs; a colleague's retry comes too late", async ({ guard, browser }) => {
  const page = await start(guard, ADMIN)
  await openTicket(page)
  await viewRun(page, "orders")
  const old = new URL(page.url()).pathname.split("/").pop()!
  await expect(page.getByText("Failed at: place_order", { exact: true })).toBeVisible()
  await expect(page.locator("[data-failure]")).toContainText("a value on the record isn't valid. Correct the record, then retry.")
  await axeFindsNothing(page, "the failed run")
  await shot(page, "3-failed")

  // The colleague has the page open from before the retry, so it still offers the button.
  const colleague = await elsewhere(browser, SECOND)
  await colleague.goto(page.url())
  await onRunPage(colleague, "orders")
  await expect(retryButton(colleague)).toBeVisible()

  const admin = await token(ADMIN)
  const filled = await call(admin, "PATCH", RECORD, { data: { cost_center: "CC-1" } }, { "if-match": `W/"1"` })
  expect(filled.status, filled.text).toBe(200)

  expect(await retry(page, 'It starts again at "place_order", not from the beginning.', "3-dialog")).toBe(200)
  const next = await landedOnRetry(page, old)
  await expect(steps(page)).toHaveCount(2)
  await expect(steps(page).first()).toContainText("Started here after a retry")
  await expect(details(page)).toContainText("Retry ofRun of ")
  await axeFindsNothing(page, "the retried run")
  await shot(page, "3-retried")

  const list = await openTicket(page)
  await expect(list.getByRole("link", { name: `View run: ${named("orders")}`, exact: true })).toHaveAttribute("href", new RegExp(`${next}$`))
  await expect(list.getByRole("link", { name: new RegExp(`^View run: ${named("orders")}, earlier attempt, `) })).toHaveAttribute("href", new RegExp(`${old}$`))
  await expect(list).toContainText("Finished: ordered")
  await expect(list).toContainText("Failed")
  await guard.a11y(page, "the ticket with both runs")
  await shot(page, "3-ticket")

  expect(await retry(colleague, 'It starts again at "place_order"')).toBe(409)
  await expect(colleague.getByText("The retry didn't start. This run had already been retried.", { exact: true })).toBeVisible()
  await expect(retryButton(colleague)).toHaveCount(0)
  await expect(colleague.getByRole("link", { name: "View the retry" })).toHaveAttribute("href", new RegExp(`${next}$`))
  await shot(colleague, "4-already-retried")
  await colleague.context().close()
  await guard.storage(page, "S88 check 3")
})

test("check 5 @saved: who may not see the choice is told no step; the other administrator retries", async ({ guard, browser }) => {
  const run = RUNS[0]!
  // On no page, in no API answer and in no request of the second administrator's browser.
  guard.forbidValue("set_budget", "cool_off")
  const page = await start(guard, SECOND)
  await openRun(page, run, "budget")
  await expect(page.locator("[data-failure]")).toHaveText("This run failedIt failed at a step you can't see.")
  await expect(steps(page)).toHaveText(["Further steps hidden. They depend on information you can't see."])
  await guard.a11y(page, "the failed run, without the salary")
  await shot(page, "5-hidden-failed")
  await retryButton(page).click()
  const dialog = page.getByRole("dialog", { name: "Retry this workflow run?" })
  await expect(dialog).toContainText("It starts again at the step that failed, not from the beginning.")
  await expect(dialog).toContainText("Conditions before that step aren't checked again.")
  await shot(page, "5-hidden-dialog")
  await dialog.getByRole("button", { name: "Cancel" }).click()
  await expect(dialog).toHaveCount(0)
  await settle.get(page)!()

  const admin = await elsewhere(browser, ADMIN)
  await admin.goto(`/admin/workflow-runs/${run}`)
  await onRunPage(admin, "budget")
  await expect(admin.getByText("Failed at: set_budget", { exact: true })).toBeVisible()
  await shot(admin, "5-failed")
  expect(await retry(admin, 'It starts again at "set_budget", not from the beginning.')).toBe(200)
  const next = await landedOnRetry(admin, run)
  await expect(steps(admin)).toHaveCount(2)
  await expect(steps(admin).first()).toContainText("Started here after a retry")
  await shot(admin, "5-retried")
  await admin.context().close()

  await openRun(page, next, "budget")
  await expect(steps(page)).toHaveText(["Further steps hidden. They depend on information you can't see."])
  await expect(details(page)).toContainText("StateFinished")
  await shot(page, "5-hidden-retried")
  await settle.get(page)!()
})

test("check 6 @loop: a run that was ended because workflows kept starting each other has no Retry", async ({ guard }) => {
  const page = await start(guard, ADMIN)
  await openRun(page, RUNS[0]!, "hop9")
  await expect(page.locator("[data-failure]")).toContainText("It ended because workflows kept triggering each other. Check what starts this workflow. It can't be retried.")
  await expect(retryButton(page)).toHaveCount(0)
  await guard.a11y(page, "the loop stop")
  await shot(page, "6-loop-stop")
})

test("check 7 @diagram: the workflow as in the builder, read-only, each reached step marked; hidden progress stays unmarked", async ({ guard, browser }) => {
  const [waiting, failed, stopped, hidden] = RUNS as [string, string, string, string]
  const canvas = (on: Page) => on.getByRole("region", { name: "Workflow diagram. The list view shows the same run as text." })
  const names = (on: Page) => canvas(on).locator("[data-step-key]:not([data-step-key=''])").evaluateAll((all) => Object.fromEntries(all.map((x) => [x.getAttribute("data-step-key")!, x.getAttribute("aria-label")!])))
  /** No line's label is under another label or a step (found in this kit's first run, fixed in TICK-1970). */
  const nothingCovers = async (on: Page) => {
    const boxes = await canvas(on).locator("[data-line], [data-step-key]").evaluateAll((all) =>
      all.map((x) => {
        const { left, right, top, bottom } = x.getBoundingClientRect()
        return { label: x.hasAttribute("data-line"), text: x.textContent ?? "", left, right, top, bottom }
      }),
    )
    const covered = boxes.flatMap((a, i) => boxes.slice(i + 1).filter((b) => (a.label || b.label) && a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom).map((b) => `${a.text} / ${b.text}`))
    expect(covered, "labels that cover each other or a step").toEqual([])
  }
  /** From List to Diagram, as a person does. Times are cut off: "Timer, done 31 Dec, 14:05" reads "Timer, done". */
  const diagram = async (on: Page, want: Record<string, string>) => {
    await on.getByRole("group", { name: "View", exact: true }).getByText("Diagram", { exact: true }).click()
    await expect(canvas(on).locator("[data-step-key]").first()).toBeVisible({ timeout: 30_000 })
    const got = await names(on)
    expect(Object.keys(got).sort()).toEqual(Object.keys(want).sort())
    for (const [key, name] of Object.entries(want)) {
      if (/, (done|waiting until|failed|stopped|finished: \S+)$/.test(name)) expect(got[key], key).toMatch(new RegExp(`^${name} .*\\d:\\d{2}`))
      else expect(got[key], `${key} is not marked`).toBe(name)
    }
    await nothingCovers(on)
    await expect(canvas(on).getByRole("button", { name: /Add a step|Delete|Remove/ }), "read-only").toHaveCount(0)
  }

  const page = await start(guard, ADMIN)
  await openRun(page, waiting, "waits")
  await diagram(page, { hold: "hold, Wait for an event, waiting until", done: "done, End" })
  for (const label of ["When the event arrives", "When the time is up"]) await expect(canvas(page).getByText(label, { exact: true })).toBeInViewport({ ratio: 0.99 })
  await axeFindsNothing(page, "the diagram")
  await shot(page, "7-waiting")
  await openRun(page, failed, "orders")
  await diagram(page, { pause: "pause, Timer, done", place_order: "place_order, Update record, failed", done: "done, End" })
  await shot(page, "7-failed")
  await openRun(page, stopped, "waits")
  await diagram(page, { hold: "hold, Wait for an event, stopped", done: "done, End" })
  await shot(page, "7-stopped")
  await openRun(page, hidden, "budget")
  await diagram(page, { look: "look, Branch, done", cool_off: "cool_off, Timer, done", set_budget: "set_budget, Update record, done", granted: "granted, End, finished: granted", small: "small, End" })
  await expect(page.getByText(/^Further progress hidden/)).toHaveCount(0)
  await shot(page, "7-every-step")
  await settle.get(page)!()

  // The same run, for the administrator who may not see the salary.
  const second = await elsewhere(browser, SECOND)
  await second.goto(`/admin/workflow-runs/${hidden}`)
  await onRunPage(second, "budget")
  await diagram(second, { look: "look, Branch, done", cool_off: "cool_off, Timer", set_budget: "set_budget, Update record", granted: "granted, End", small: "small, End" })
  await expect(second.getByText("Further progress hidden. It depends on information you can't see.", { exact: true })).toBeVisible()
  await shot(second, "7-hidden")
  await second.context().close()
})
