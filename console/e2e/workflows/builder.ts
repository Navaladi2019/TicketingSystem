// Drives the workflow list and builder (ADR-024) as a person does: by role and visible name only, so it does not care
// where the screens' files live. Used by the S87 acceptance kit (e2e/s87-kit.spec.ts).
import { AxeBuilder } from "@axe-core/playwright"
import { expect, type Locator, type Page } from "@playwright/test"

import { settled, SPINNER_ANIMATION } from "../../../ui/e2e/settled.ts"

export type View = "Canvas" | "Outline"

/** The names on screen that depend on the record type's own schema. */
export interface Labels {
  teamField: string
  team: string
  priorityField: string
  priority: string
}

export const panel = (page: Page, step: string) => page.getByRole("complementary", { name: step, exact: true })
export const row = (page: Page, workflow: string) => page.getByRole("row").filter({ hasText: workflow })
export const view = (page: Page, which: View) => page.getByRole("region", { name: which === "Outline" ? "Workflow outline" : /^Workflow diagram/ })
const escaped = (text: string) => text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")
/** The accessible name of the "+" on one line. The outline puts "Add step here." or the like before it. */
const line = (from: string | null, way = "Next") => (from === null ? /Add a step at the start$/ : new RegExp(`Add a step: ${escaped(from)}, ${escaped(way)}$`))

/** The "+" on a line, in the open view: the side panel has one of its own for the same line. */
export const plus = (page: Page, from: string | null, way?: string) =>
  page.getByRole("region", { name: /^(Workflow outline|Workflow diagram)/ }).getByRole("button", { name: line(from, way) })

/**
 * Axe with every rule and every impact on the screen itself, what is inside the innermost `main`: the kit's criterion is "finds nothing".
 * The frame around it is the same on every console page (its nested `main` is a moderate finding of its own); guard.a11y checks the whole page for
 * serious and critical findings (CI-C7).
 */
export async function axeFindsNothing(page: Page, label: string) {
  await page.emulateMedia({ reducedMotion: "reduce" })
  await settled(page, [SPINNER_ANIMATION])
  const { violations } = await new AxeBuilder({ page }).include("main:not(:has(main)) > *").analyze()
  expect.soft(violations.map((v) => `${v.id} (${v.impact}): ${v.nodes.map((n) => n.target.join(" ")).join(", ")}`), `axe on ${label}`).toEqual([])
}

/** The draft is on the server: nothing is being saved, and the page says when it was saved. */
export const saved = (page: Page) => expect(page.getByRole("status").filter({ hasText: /^Saved \d/ })).toBeVisible({ timeout: 15_000 })

export async function show(page: Page, which: View) {
  await page.getByRole("group", { name: "View", exact: true }).getByText(which, { exact: true }).click()
  await expect(view(page, which)).toBeVisible()
}

/** New workflow, from the list: ends in the builder. */
export async function create(page: Page, name: string, recordType: string) {
  await page.getByRole("button", { name: "New workflow" }).click()
  const dialog = page.getByRole("dialog", { name: "New workflow" })
  await dialog.getByLabel("Name", { exact: true }).fill(name)
  await dialog.getByLabel("Record type").selectOption({ label: recordType })
  await dialog.getByLabel("Starts when").selectOption({ label: "A record is created" })
  await dialog.getByRole("button", { name: "Create draft" }).click()
  await expect(page.getByRole("heading", { level: 1, name })).toBeVisible()
}

/** Adds a step on a line and names it. */
export async function add(page: Page, on: Locator, type: string, name: string) {
  // The canvas doesn't scroll: a "+" below its edge is brought back with the button for that.
  if (await view(page, "Canvas").isVisible()) await page.getByRole("button", { name: "Fit to view" }).click()
  await on.click()
  await page.getByRole("menuitem", { name: new RegExp(`^${escaped(type)}`) }).click()
  const field = page.getByRole("complementary").getByLabel("Name", { exact: true })
  // The builder moves focus here by itself; typing sooner would lose the race with it.
  await expect(field).toBeFocused()
  await field.fill(name)
  await expect(panel(page, name)).toBeVisible()
}

/** Chooses the n-th field an "update record" step sets, in its open panel. */
export async function chooseField(page: Page, step: string, field: string, n = 1) {
  await panel(page, step).getByRole("group", { name: `Field ${n}`, exact: true }).getByLabel("Field", { exact: true }).selectOption({ label: field })
}

/** The label of the one option that is the wanted text, else a path that ends in it ("a/Network"), else one that starts with it ("1 - Highest"). */
export async function optionLabel(select: Locator, wanted: string): Promise<string> {
  const labels = (await select.locator("option").allInnerTexts()).map((x) => x.trim())
  const tries = [(x: string) => x === wanted, (x: string) => x.endsWith(`/${wanted}`), (x: string) => x.startsWith(`${wanted} `)]
  const found = tries.map((t) => labels.filter(t)).find((x) => x.length > 0) ?? []
  expect(found, `one option "${wanted}" among ${labels.join(" | ")}`).toHaveLength(1)
  return found[0]!
}

/** A value is a list or a text box, depending on the field. */
export const isSelect = (control: Locator) => control.evaluate((e) => e.tagName === "SELECT")

export async function setField(page: Page, step: string, field: string, value: string, n = 1) {
  await chooseField(page, step, field, n)
  const control = panel(page, step).getByRole("group", { name: `Field ${n}`, exact: true }).getByLabel("Value", { exact: true })
  if (await isSelect(control)) await control.selectOption({ label: await optionLabel(control, value) })
  else await control.fill(value)
}

/** Presses Check and publish, and waits for the answer. */
export async function check(page: Page) {
  await page.getByRole("button", { name: "Check and publish" }).click()
  await expect(page.getByRole("heading", { level: 1, name: "Check and publish" })).toBeVisible()
  await expect(page.getByText("Checking the draft")).toHaveCount(0)
}

export const problems = (page: Page) => page.getByRole("listitem").filter({ has: page.getByRole("button", { name: /^Go to step/ }) })

/** The steps of the story's example, on whichever view is open. */
export async function drawEscalation(page: Page, labels: Labels) {
  await add(page, plus(page, null), "Update record", ESCALATION.assign)
  await setField(page, ESCALATION.assign, labels.teamField, labels.team)
  await add(page, plus(page, ESCALATION.assign), "Timer", ESCALATION.wait)
  const wait = panel(page, ESCALATION.wait)
  await wait.getByRole("textbox", { name: "Wait for" }).fill("2")
  await wait.getByLabel("Wait for, unit").selectOption({ label: "days" })
  await add(page, plus(page, ESCALATION.wait, "When the time is up"), "Update record", ESCALATION.escalate)
  await setField(page, ESCALATION.escalate, labels.priorityField, labels.priority)
  await add(page, plus(page, ESCALATION.escalate), "End", ESCALATION.end)
}
export const ESCALATION = { assign: "Assign to the network team", wait: "Wait two days", escalate: "Escalate", end: "Escalated" }

// ---- The keyboard alone ----

const focused = (target: Locator) => target.evaluate((e) => e === document.activeElement).catch(() => false)

/** Moves focus with Tab (or Shift+Tab) until it is on the target. */
export async function tabTo(page: Page, target: Locator, key: "Tab" | "Shift+Tab" = "Tab") {
  await expect(target).toBeVisible()
  for (let i = 0; i < 150; i++) {
    if (await focused(target)) return
    await page.keyboard.press(key)
  }
  throw new Error(`${key} never reached ${String(target)}`)
}

export async function press(page: Page, target: Locator) {
  await tabTo(page, target)
  await page.keyboard.press("Enter")
}

/** Down the open menu to an item, then Enter. */
export async function pick(page: Page, item: RegExp) {
  const target = page.getByRole("menuitem", { name: item })
  await expect(target).toBeVisible()
  for (let i = 0; i < 20; i++) {
    if (await focused(target)) return page.keyboard.press("Enter")
    await page.keyboard.press("ArrowDown")
  }
  throw new Error(`the arrow keys never reached ${String(item)}`)
}

/** Chooses in a list with the arrow keys. */
export async function choose(page: Page, select: Locator, wanted: string) {
  const label = await optionLabel(select, wanted)
  await tabTo(page, select)
  const chosen = () => select.evaluate((e) => (e as HTMLSelectElement).selectedOptions[0]?.textContent?.trim())
  const order = (await select.locator("option").allInnerTexts()).map((x) => x.trim())
  for (let i = 0; i < 200; i++) {
    const now = await chosen()
    if (now === label) return
    await page.keyboard.press(order.indexOf(now ?? "") < order.indexOf(label) ? "ArrowDown" : "ArrowUp")
  }
  throw new Error(`the arrow keys never reached "${label}"`)
}

export async function type(page: Page, box: Locator, text: string) {
  await tabTo(page, box)
  await page.keyboard.press("ControlOrMeta+a")
  await page.keyboard.type(text)
  await expect(box).toHaveValue(text)
}

export async function addByKeyboard(page: Page, on: Locator, stepType: string, name: string) {
  await press(page, on)
  await pick(page, new RegExp(`^${escaped(stepType)}`))
  const field = page.getByRole("complementary").getByLabel("Name", { exact: true })
  await expect(field).toBeFocused()
  await type(page, field, name)
}

export async function setFieldByKeyboard(page: Page, step: string, field: string, value: string) {
  const group = panel(page, step).getByRole("group", { name: "Field 1", exact: true })
  await choose(page, group.getByLabel("Field", { exact: true }), field)
  const control = group.getByLabel("Value", { exact: true })
  if (await isSelect(control)) await choose(page, control, value)
  else await type(page, control, value)
}

/** Counts what a mouse, a finger or a pen would send. The page must stay loaded between the two calls. */
export async function watchPointer(page: Page) {
  await page.evaluate(() => {
    const w = window as unknown as { pointerCalls: number }
    w.pointerCalls = 0
    for (const kind of ["pointerdown", "mousedown", "touchstart"]) window.addEventListener(kind, () => w.pointerCalls++, true)
  })
}
/** Undefined when the page was loaded again, so a lost count can't pass for none. */
export const pointerCalls = (page: Page) => page.evaluate(() => (window as unknown as { pointerCalls?: number }).pointerCalls)
