// S87 acceptance kit, browser part (TICK-1961; docs/acceptance/S87/README.md; ADR-024 D1 to D5, CI-2 and CI-10). Run by
// scripts/acceptance/s87.sh, one tag at a time, on a stack whose nava-core embeds this branch's console. The script makes
// one ticket type per check ("S87 <name> <run>") and passes the run id in S87_RUN; between the tags it creates tickets and
// reads the database. Every workflow is built and published on the screen; only check 4's colleague uses the API.
// The guard fails a test on any violation of the console's security policy and on any request that goes anywhere but
// to the console or the sign-in service (CI-10). Screenshots go to S87_EVIDENCE (default docs/acceptance/S87/evidence).
import { mkdirSync } from "node:fs"
import { join } from "node:path"
import { fileURLToPath } from "node:url"
import type { Browser, Page } from "@playwright/test"

import { call, token } from "./category/seed.ts"
import { expect, test, type Guard } from "./guards/fixture.ts"
import { env, signInRequester } from "./portal/stack.ts"
import * as b from "./workflows/builder.ts"

const EVIDENCE = process.env.S87_EVIDENCE ?? fileURLToPath(new URL("../../docs/acceptance/S87/evidence", import.meta.url))
mkdirSync(EVIDENCE, { recursive: true })
/** Never `fullPage`: it resizes the page for a moment, and the builder closes to the list in a window under 1024 pixels. */
const shot = (page: Page, name: string) => page.screenshot({ path: join(EVIDENCE, `${name}.png`) })

const RUN = process.env.S87_RUN ?? ""
const LIST = env("S87_LIST_PATH", "/admin/workflows")
const ADMIN = { username: "admin@tenant-a.test", password: "dev-only-admin-a" }
const COLLEAGUE = { username: "admin2@tenant-a.test", password: "dev-only-admin2" }
const ADMIN_B = { username: "admin@tenant-b.test", password: "dev-only-admin-b" }
/** The ticket type and the workflow of a check have the same name, as the script expects. */
const named = (check: string) => `S87 ${check} ${RUN}`
const LABELS: b.Labels = { teamField: "Assignment group", team: "Network", priorityField: "Priority", priority: "1" }
const STEP = b.ESCALATION

test.beforeAll(() => expect(RUN, "S87_RUN: run scripts/acceptance/s87.sh, not this file").not.toBe(""))

/**
 * Waits until every /api/ answer has arrived and its body has been read. Chromium drops the bodies of a page that is
 * left, and the guard rightly fails a test that forbids a value when it could not read one (s55-kit.spec.ts does the same).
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

async function openList(page: Page, user = ADMIN) {
  await signInRequester(page, user)
  await open(page, LIST)
  await expect(page.getByRole("heading", { level: 1, name: "Workflows" })).toBeVisible({ timeout: 30_000 })
  await expect(page.getByRole("status", { name: "Loading workflows" })).toHaveCount(0)
}

async function start(guard: Guard, user = ADMIN): Promise<Page> {
  const { page } = guard
  const res = await page.request.get("/console/config.json")
  const { issuer } = (await res.json()) as { issuer: string }
  guard.setOrigins(new URL(res.url()).origin, issuer)
  trackApi(page)
  await openList(page, user)
  return page
}

/** Another computer: its own browser context, signed in on its own. */
async function elsewhere(browser: Browser, user = ADMIN): Promise<Page> {
  const { baseURL, viewport } = test.info().project.use
  const page = await (await browser.newContext({ baseURL, viewport })).newPage()
  await openList(page, user)
  return page
}

const keyOf = (page: Page) => decodeURIComponent(new URL(page.url()).pathname.split("/").pop()!)
const definition = (key: string) => `/api/v1/workflow-definitions/${key}`

async function publishFromCheckPage(page: Page, workflow: string, version: number) {
  await page.getByRole("button", { name: `Publish version ${version}`, exact: true }).click()
  await expect(b.row(page, workflow)).toContainText(`Version ${version},`)
}

/** The smallest workflow there is, published on the screen. Ends on the list; returns its key. */
async function publishSimple(page: Page, name: string): Promise<string> {
  await b.create(page, name, name)
  const key = keyOf(page)
  await b.add(page, b.plus(page, null), "End", "Finish")
  await b.saved(page)
  await b.check(page)
  await publishFromCheckPage(page, name, 1)
  return key
}

/** Opens a workflow from the list and renames its End step, which makes a draft. */
async function editDraft(page: Page, workflow: string, from: string, to: string) {
  await b.row(page, workflow).getByRole("button", { name: workflow, exact: true }).click()
  await b.show(page, "Outline")
  await b.view(page, "Outline").getByRole("button", { name: new RegExp(`^${from}`) }).click()
  await b.panel(page, from).getByLabel("Name", { exact: true }).fill(to)
  await expect(b.panel(page, to)).toBeVisible()
}

async function rowMenu(page: Page, workflow: string, item: string) {
  await page.getByRole("button", { name: `Actions for ${workflow}` }).click()
  await page.getByRole("menuitem", { name: item, exact: true }).click()
}

test("check 1 @draw: the story's workflow drawn on the canvas, checked and published", async ({ guard }) => {
  const page = await start(guard)
  const name = named("draw")
  await guard.a11y(page, "the list")
  await b.axeFindsNothing(page, "the list")
  await b.create(page, name, name)
  await expect(b.view(page, "Canvas")).toBeVisible()
  await b.drawEscalation(page, LABELS)
  await b.saved(page)
  await guard.a11y(page, "the canvas")
  await b.axeFindsNothing(page, "the canvas")
  await shot(page, "1-canvas")
  await b.check(page)
  await expect(page.getByRole("heading", { name: "No problems found" })).toBeVisible()
  await guard.a11y(page, "the check page")
  await b.axeFindsNothing(page, "the check page")
  await shot(page, "1-check")
  await publishFromCheckPage(page, name, 1)
  await shot(page, "1-published")
  await guard.storage(page, "S87 check 1")
})

test("check 2 @keys: the same workflow by keyboard alone, and a step that two paths lead to", async ({ guard }) => {
  const page = await start(guard)
  const name = named("keys")
  // From the open list on, nothing here clicks. The count fails the test if something does, or if the page is loaded again.
  await b.watchPointer(page)

  const createByKeyboard = async (workflow: string) => {
    await b.press(page, page.getByRole("button", { name: "New workflow" }))
    const dialog = page.getByRole("dialog", { name: "New workflow" })
    await b.type(page, dialog.getByLabel("Name", { exact: true }), workflow)
    await b.choose(page, dialog.getByLabel("Record type"), name)
    await b.choose(page, dialog.getByLabel("Starts when"), "A record is created")
    await b.press(page, dialog.getByRole("button", { name: "Create draft" }))
    await expect(page.getByRole("heading", { level: 1, name: workflow })).toBeVisible()
    await b.tabTo(page, page.getByRole("radio", { name: "Canvas" }))
    await page.keyboard.press("ArrowRight")
    await expect(b.view(page, "Outline")).toBeVisible()
  }

  await createByKeyboard(name)
  await b.addByKeyboard(page, b.plus(page, null), "Update record", STEP.assign)
  await b.setFieldByKeyboard(page, STEP.assign, LABELS.teamField, LABELS.team)
  await b.addByKeyboard(page, b.plus(page, STEP.assign), "Timer", STEP.wait)
  const wait = b.panel(page, STEP.wait)
  await b.type(page, wait.getByRole("textbox", { name: "Wait for" }), "2")
  await b.choose(page, wait.getByLabel("Wait for, unit"), "days")
  await b.addByKeyboard(page, b.plus(page, STEP.wait, "When the time is up"), "Update record", STEP.escalate)
  await b.setFieldByKeyboard(page, STEP.escalate, LABELS.priorityField, LABELS.priority)
  await b.addByKeyboard(page, b.plus(page, STEP.escalate), "End", STEP.end)
  await b.saved(page)
  await shot(page, "2-outline")
  await b.press(page, page.getByRole("button", { name: "Check and publish" }))
  await expect(page.getByRole("heading", { name: "No problems found" })).toBeVisible()
  await b.press(page, page.getByRole("button", { name: "Publish version 1", exact: true }))
  await expect(b.row(page, name)).toContainText("Version 1,")

  // Not published: a branch whose two ways out lead to one step.
  const shared = `${name} shared`
  await createByKeyboard(shared)
  await b.addByKeyboard(page, b.plus(page, null), "Branch", "Which way")
  await b.addByKeyboard(page, b.plus(page, "Which way", "Case 1"), "Update record", "Both ways")
  await b.addByKeyboard(page, b.plus(page, "Both ways"), "End", "Finish")
  const outline = b.view(page, "Outline")
  const step = (text: string) => outline.getByRole("button", { name: new RegExp(`^${text}`) })
  await b.press(page, step("Which way"))
  await b.choose(page, b.panel(page, "Which way").getByLabel("Otherwise, go to"), "Both ways")
  await expect(step("Both ways"), "the shared step is listed once").toHaveCount(1)
  await expect(outline.getByRole("group", { name: "Case 1" }).getByRole("button", { name: /^Both ways/ })).toBeVisible()
  const link = outline.getByRole("group", { name: "Otherwise" }).getByRole("button", { name: "Continues at: Both ways" })
  await b.press(page, link)
  await expect(step("Both ways"), "the link goes to the step").toBeFocused()

  await page.keyboard.press("Enter")
  const next = b.panel(page, "Both ways").getByLabel("Next, go to", { exact: true })
  await b.tabTo(page, next)
  const offered = (await next.locator("option").allInnerTexts()).map((x) => x.trim())
  expect(offered, "a step further on is offered").toContain("Finish")
  expect(offered, "the step before would make a loop").not.toContain("Which way")
  expect(offered, "so would the step itself").not.toContain("Both ways")
  await b.saved(page)
  expect(await b.pointerCalls(page), "mouse, finger or pen").toBe(0)

  await guard.a11y(page, "the outline")
  await b.axeFindsNothing(page, "the outline")
  await shot(page, "2-shared-step")
})

test("check 3 @problems: a team left out is shown at its step, and nothing is published", async ({ guard }) => {
  const page = await start(guard)
  const name = named("problems")
  await b.create(page, name, name)
  const key = keyOf(page)
  await b.add(page, b.plus(page, null), "Update record", STEP.assign)
  await b.add(page, b.plus(page, STEP.assign), "End", "Finish")
  const admin = await token(ADMIN)

  const refused = async (what: string, field: string) => {
    await b.saved(page)
    await b.check(page)
    await expect.soft(b.problems(page), what).toHaveCount(1)
    await expect(b.problems(page).first(), `${what}: the problem names the step`).toContainText(STEP.assign)
    await expect(page.getByRole("button", { name: "Publish version 1", exact: true }), `${what}: Publish`).toBeDisabled()
    // The button is the screen's word for it; this is the server's.
    const draft = await call(admin, "GET", `${definition(key)}/draft`)
    const publish = await call(admin, "POST", `${definition(key)}/draft:publish`, {}, { "if-match": draft.etag! })
    expect(publish.status, `${what}: publishing it anyway: ${publish.text}`).toBe(422)
    await shot(page, `3-${what.replaceAll(" ", "-")}`)
    await page.getByRole("button", { name: `Go to step: ${STEP.assign}` }).click()
    await expect(b.panel(page, STEP.assign), `${what}: the step is open`).toBeVisible()
    // Soft, so that a wrong sentence in the first case does not keep the second from running.
    await expect.soft(page.getByRole("button", { name: new RegExp(`^${STEP.assign}.*Fill in "${field}"\\.`) }), `${what}: the step is marked`).toBeVisible()
  }

  await refused("no field", "Fields to set")
  await b.chooseField(page, STEP.assign, LABELS.teamField)
  // Needs PR 4 of TICK-1903: before it, the server finds no problem here.
  await refused("blank team", LABELS.teamField)
})

test("check 4 @shared: the draft is on another computer, a reload warns, and a colleague's publish wins", async ({ guard, browser }) => {
  const page = await start(guard)
  const name = named("shared")
  const key = await publishSimple(page, name)

  await editDraft(page, name, "Finish", "Finish later")
  await b.saved(page)
  const other = await elsewhere(browser)
  await other.goto(page.url())
  await b.show(other, "Outline")
  await expect(b.view(other, "Outline").getByRole("button", { name: /^Finish later/ })).toBeVisible()
  await shot(other, "4-other-computer")
  await other.context().close()

  // The save is held, so the change is certainly not on the server when the page is reloaded.
  let release = () => {}
  const held = new Promise<void>((done) => (release = done))
  let saves = 0
  await page.route(
    (url) => url.pathname === `${definition(key)}/draft`,
    async (route) => {
      if (route.request().method() !== "PUT") return route.fallback()
      saves++
      await held
      return route.fallback()
    },
  )
  await b.panel(page, "Finish later").getByLabel("Name", { exact: true }).fill("Finish last")
  await expect.poll(() => saves, "the save is under way").toBe(1)
  const asked = page.waitForEvent("dialog")
  const reload = page.evaluate(() => location.reload()).catch(() => {})
  const dialog = await asked
  expect(dialog.type(), "the browser's own warning").toBe("beforeunload")
  await dialog.dismiss()
  await reload
  await expect(b.panel(page, "Finish last"), "the change is still on the page").toBeVisible()
  release()
  await b.saved(page)

  await b.check(page)
  await expect(page.getByRole("heading", { name: "No problems found" })).toBeVisible()
  const before = await call(await token(ADMIN), "GET", `${definition(key)}/draft`)
  expect(before.status).toBe(200)
  const colleague = await token(COLLEAGUE)
  const live = (await call(colleague, "GET", definition(key))).body as { body: { steps: Array<Record<string, unknown>> } }
  const theirs = { ...live.body, steps: live.body.steps.map((s) => ({ ...s, result: "colleague" })) }
  const published = await call(colleague, "POST", `${definition(key)}/versions`, theirs)
  expect(published.status, published.text).toBe(201)

  const answer = page.waitForResponse((r) => r.request().method() === "POST" && decodeURIComponent(r.url()).endsWith("/draft:publish"))
  await page.getByRole("button", { name: "Publish version 2", exact: true }).click()
  expect((await answer).status()).toBe(409)
  await expect(page.getByRole("heading", { name: / published version 2 while you were editing$/ })).toBeVisible()
  await expect(page.getByText(/^Nothing was published\. Your draft is safe\./)).toBeVisible()
  await guard.a11y(page, "the refused publish")
  await b.axeFindsNothing(page, "the refused publish")
  await shot(page, "4-published-meanwhile")
  const after = await call(await token(ADMIN), "GET", `${definition(key)}/draft`)
  expect(after.text, "the draft is unchanged").toBe(before.text)
  expect(after.etag).toBe(before.etag)
})

test("check 5 @off: switched off in the list", async ({ guard }) => {
  const page = await start(guard)
  const name = named("switch")
  await publishSimple(page, name)
  await rowMenu(page, name, "Switch off")
  const dialog = page.getByRole("dialog", { name: `Switch off ${name}?` })
  await dialog.getByRole("button", { name: "Switch off" }).click()
  await expect(b.row(page, name)).toContainText("Switched off")
  await shot(page, "5-switched-off")
})

test("check 5 @discard: an edit makes a draft, and discarding it keeps the published version", async ({ guard }) => {
  const page = await start(guard)
  const name = named("switch")
  await editDraft(page, name, "Finish", "Finish later")
  await b.saved(page)
  await page.getByRole("navigation", { name: "Breadcrumb" }).getByRole("button", { name: "Workflows" }).click()
  await expect(b.row(page, name)).toContainText("Draft not published")
  await rowMenu(page, name, "Discard draft")
  await page.getByRole("dialog", { name: `Discard the draft of ${name}?` }).getByRole("button", { name: "Discard draft" }).click()
  await expect(b.row(page, name)).not.toContainText("Draft not published")
  await expect(b.row(page, name)).toContainText("Version 1,")
  await expect(b.row(page, name)).toContainText("Switched off")
  await shot(page, "5-discarded")
})

test("check 5 @on: switched on again", async ({ guard }) => {
  const page = await start(guard)
  const name = named("switch")
  await rowMenu(page, name, "Switch on")
  await expect(b.row(page, name)).not.toContainText("Switched off")
})

test("check 6 @phone: the list on a phone, without what needs a wide screen", async ({ guard, browser }) => {
  const name = named("phone")
  const wide = await elsewhere(browser)
  await publishSimple(wide, name)
  // The same row on a wide screen has both, so their absence below means something.
  await expect(wide.getByRole("button", { name: "New workflow" })).toBeVisible()
  await wide.getByRole("button", { name: `Actions for ${name}` }).click()
  await expect(wide.getByRole("menuitem", { name: "Edit draft" })).toBeVisible()
  await wide.context().close()

  await guard.page.setViewportSize({ width: 390, height: 844 })
  const page = await start(guard)
  await expect(b.row(page, name)).toBeVisible()
  await expect(page.getByRole("button", { name: "New workflow" })).toHaveCount(0)
  await guard.a11y(page, "the list on a phone")
  await shot(page, "6-phone-list")
  await page.getByRole("button", { name: `Actions for ${name}` }).click()
  await expect(page.getByRole("menuitem", { name: "Switch off" })).toBeVisible()
  await expect(page.getByRole("menuitem", { name: "Edit draft" })).toHaveCount(0)
  await shot(page, "6-phone-menu")
})

test("isolation @tenant-b: tenant B sees nothing of tenant A's workflow", async ({ guard, browser }) => {
  const name = named("isolation")
  const ours = await elsewhere(browser)
  const key = await publishSimple(ours, name)
  await editDraft(ours, name, "Finish", `Secret step ${RUN}`)
  await b.saved(ours)
  await ours.context().close()

  // In no API answer, on no page and in no request of tenant B's browser.
  guard.forbidValue(name, `Secret step ${RUN}`)
  const page = await start(guard, ADMIN_B)
  await expect(page.getByRole("button", { name: "New workflow" }), "tenant B's administrator may build").toBeVisible()
  await expect(b.row(page, name)).toHaveCount(0)
  await shot(page, "7-tenant-b-list")

  /** The builder page for a key, as text, once it has stopped changing. */
  const pageFor = async (wanted: string) => {
    const read = page.waitForResponse((r) => new URL(r.url()).pathname === `${definition(wanted)}/draft`)
    await open(page, `${LIST}/${wanted}`)
    expect((await read).status()).toBe(404)
    await page.waitForLoadState("networkidle")
    await expect(page.getByRole("status", { name: /^Loading/ })).toHaveCount(0)
    return (await page.locator("body").innerText()).replaceAll(wanted, "<key>")
  }
  const unknown = await pageFor(`s87_nobody_${RUN}`)
  const theirs = await pageFor(key)
  await shot(page, "7-tenant-b-builder")
  expect(unknown.trim(), "the page says something").not.toBe("")
  expect(theirs, "the same page as for a workflow that doesn't exist").toBe(unknown)
})
