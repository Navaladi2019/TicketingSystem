// TICK-1903 (S87): the step forms. Each of the six writes the body of the engine's own fixture, by mouse and by
// keyboard alone.
import { describe, expect, it } from "vitest"
import { page, userEvent } from "vitest/browser"

import branch from "../../../internal/configsurface/testdata/fixtures/workflow/branch.json?raw"
import condition from "../../../internal/configsurface/testdata/fixtures/workflow/condition.json?raw"
import end from "../../../internal/configsurface/testdata/fixtures/workflow/end.json?raw"
import timer from "../../../internal/configsurface/testdata/fixtures/workflow/timer.json?raw"
import updateRecord from "../../../internal/configsurface/testdata/fixtures/workflow/update_record.json?raw"
import waitSignal from "../../../internal/configsurface/testdata/fixtures/workflow/wait_signal.json?raw"
import { axeViolations, fakeApi, renderState } from "./harness"
import { BuilderPage } from "~/drafts/workflows/BuilderPage"
import { createMockWorkflowClient, type MockWorkflowClient } from "~/drafts/workflows/mock"
import { readBody, writeBody, type Step, type WorkflowBody } from "~/drafts/workflows/model"

const FAST = { pause: 50, retries: [50] }

/** A draft of the fixture in which the named steps are as a new step of their type is. */
async function seed(fixture: string, blank: Record<string, Record<string, unknown>>) {
  const client = createMockWorkflowClient()
  const whole = readBody(fixture)
  const { key } = await client.createDraft({ name: "Fixture", entity: whole.trigger.entity, on: whole.trigger.on })
  const steps = whole.steps.map((s) => (blank[s.key] ? ({ key: s.key, type: s.type, ...blank[s.key] } as Step) : s))
  const { draft, etag } = await client.draft(key)
  await client.saveDraft(key, { ...draft, body: writeBody({ ...whole, steps }) }, etag)
  await renderState(fakeApi().api, <BuilderPage client={client} workflowKey={key} onBack={() => {}} timing={FAST} />)
  await expect.element(page.getByRole("heading", { name: "Fixture", level: 1 })).toBeVisible()
  await page.getByText("Outline", { exact: true }).click()
  return { client, key }
}

const stored = (client: MockWorkflowClient, key: string): WorkflowBody => JSON.parse(client.saved(key)!.body) as WorkflowBody
const writes = (client: MockWorkflowClient, key: string, fixture: string) => expect.poll(() => stored(client, key)).toEqual(JSON.parse(fixture))

type Target = ReturnType<typeof page.getByRole>
/** How a person works the form: with a pointer, or with Tab, the arrows, Space and Enter. */
interface Hand {
  open(step: string): Promise<void>
  press(target: Target): Promise<void>
  choose(target: Target, option: string): Promise<void>
  write(target: Target, text: string): Promise<void>
}

async function tabTo(target: Target) {
  await expect.element(target).toBeInTheDocument()
  for (let i = 0; i < 120 && document.activeElement !== target.element(); i++) await userEvent.tab()
  expect(document.activeElement).toBe(target.element())
}
const card = (step: string) => page.getByRole("button", { name: new RegExp(`^${step} (Condition|Branch|Timer|Wait for an event|Update record|End)`) })

const mouse: Hand = {
  open: (step) => card(step).click(),
  press: (target) => target.click(),
  choose: async (target, option) => void (await target.selectOptions(option)),
  write: (target, text) => target.fill(text),
}
const keyboard: Hand = {
  async open(step) {
    await tabTo(card(step))
    await userEvent.keyboard("{Enter}")
  },
  async press(target) {
    await tabTo(target)
    await userEvent.keyboard(target.element() instanceof HTMLInputElement ? " " : "{Enter}")
  },
  async choose(target, option) {
    await tabTo(target)
    const select = target.element() as HTMLSelectElement
    await userEvent.keyboard("{Home}")
    for (let i = 0; i < 20 && select.selectedOptions[0]?.textContent !== option; i++) await userEvent.keyboard("{ArrowDown}")
    expect(select.selectedOptions[0]?.textContent).toBe(option)
  },
  async write(target, text) {
    await tabTo(target)
    await userEvent.keyboard("{Control>}a{/Control}{Backspace}")
    if (text) await userEvent.keyboard(text)
  },
}

const combo = (name: string, within: ReturnType<typeof page.getByRole> | typeof page = page) => within.getByRole("combobox", { name, exact: true })
const textbox = (name: string) => page.getByRole("textbox", { name, exact: true })
// The outline has groups named "Case 1" too.
const group = (name: string) => page.getByRole("complementary").getByRole("group", { name, exact: true })

describe.each([
  ["mouse", mouse],
  ["keyboard alone", keyboard],
])("draft: step forms by %s", (_, hand) => {
  it("condition", async () => {
    const { client, key } = await seed(condition, { is_high: { op: "eq" }, is_open: { op: "eq" } })
    await hand.open("is_high")
    await hand.choose(combo("Field"), "Priority")
    await hand.write(textbox("Value"), "1")
    await hand.choose(combo("If yes, go to"), "is_open")
    await hand.choose(combo("If no, go to"), "done")
    await hand.open("is_open")
    await hand.choose(combo("Field"), "State")
    await hand.choose(combo("Operator"), "does not equal")
    await hand.choose(combo("Value"), "closed")
    await hand.choose(combo("If yes, go to"), "can_edit")
    await hand.choose(combo("If no, go to"), "done")
    await writes(client, key, condition)
  })

  it("branch", async () => {
    const { client, key } = await seed(branch, { by_risk: { cases: [{ op: "eq" }] } })
    await hand.open("by_risk")
    const first = group("Case 1")
    await hand.choose(combo("Field", first), "Risk")
    await hand.choose(combo("Operator", first), "is one of")
    await hand.press(first.getByRole("checkbox", { name: "high" }))
    await hand.press(first.getByRole("checkbox", { name: "critical" }))
    await hand.choose(combo("Go to", first), "high")
    await hand.press(page.getByRole("button", { name: "Add case" }))
    const second = group("Case 2")
    await hand.choose(combo("Field", second), "Risk")
    await hand.choose(combo("Value", second), "low")
    await hand.choose(combo("Go to", second), "done")
    await hand.choose(combo("Otherwise, go to"), "done")
    await writes(client, key, branch)
  })

  it("timer", async () => {
    const { client, key } = await seed(timer, { cool_off: { duration: "P1D" } })
    await hand.open("cool_off")
    await hand.write(textbox("Wait for"), "5")
    await hand.choose(combo("Wait for, unit"), "minutes")
    await hand.choose(combo("When the time is up, go to"), "done")
    await writes(client, key, timer)
  })

  it("wait for an event", async () => {
    const { client, key } = await seed(waitSignal, { await_approval: { timeout: "P1D" } })
    await hand.open("await_approval")
    await hand.write(textbox("Event name"), "approve")
    await hand.choose(combo("When the event arrives, go to"), "approved")
    await hand.choose(combo("When the time is up, go to"), "expired")
    await writes(client, key, waitSignal)
  })

  it("update record", async () => {
    const { client, key } = await seed(updateRecord, { mark: { set: {} } })
    await hand.open("mark")
    await hand.choose(combo("Field", group("Field 1")), "State")
    await hand.choose(combo("Value", group("Field 1")), "in progress")
    await hand.press(page.getByRole("button", { name: "Add field" }))
    await hand.choose(combo("Field", group("Field 2")), "Priority")
    await hand.write(group("Field 2").getByRole("textbox", { name: "Value" }), "2")
    await hand.choose(combo("Next, go to"), "resolve")
    await writes(client, key, updateRecord)
  })

  it("end, with a result and without", async () => {
    const { client, key } = await seed(end, {})
    await hand.open("done")
    await hand.write(textbox("Result (optional)"), "Rejected")
    await expect.poll(() => stored(client, key).steps.find((s) => s.key === "done")).toEqual({ key: "done", type: "end", result: "rejected" })
    expect(client.saved(key)!.result_labels).toEqual({ rejected: "Rejected" })
    await hand.write(textbox("Result (optional)"), "")
    await writes(client, key, end)
    expect(client.saved(key)!.result_labels).toEqual({})
  })
})

describe("draft: step forms", () => {
  it("shows a control it does not know as a step it cannot change, and says why", async () => {
    const client = createMockWorkflowClient()
    const types = client.stepTypes
    client.stepTypes = async () => (await types()).map((s) => ({ ...s, form: [...s.form, { control: "slider", path: "/x", label: "X" }] }))
    await renderState(fakeApi().api, <BuilderPage client={client} workflowKey="network_incident_escalation" onBack={() => {}} />)
    await page.getByRole("button", { name: /^Wait two days Timer/ }).click()
    const panel = page.getByRole("complementary")
    await expect.element(panel.getByText("This step has settings this screen can't show, so it can't be changed here. You can still remove it.")).toBeVisible()
    await expect.element(panel.getByRole("definition")).toHaveTextContent("Wait two days")
    expect(panel.element().querySelectorAll("input, select")).toHaveLength(0)
  })

  it("moves focus to a new row, and after a removal to the row before", async () => {
    await seed(branch, { by_risk: { cases: [{ op: "eq" }] } })
    await mouse.open("by_risk")
    await page.getByRole("button", { name: "Add case" }).click()
    await expect.element(combo("Field", group("Case 2"))).toHaveFocus()
    await page.getByRole("button", { name: "Remove Case 2" }).click()
    await expect.element(combo("Field", group("Case 1"))).toHaveFocus()
    await combo("Field", group("Case 1")).selectOptions("Risk")
    await combo("Operator", group("Case 1")).selectOptions("is one of")
    expect(group("Case 1").getByRole("checkbox").elements()).toHaveLength(3)
  })

  it("does the same for fields to set, and keeps focus on a chosen field", async () => {
    await seed(updateRecord, { mark: { set: {} } })
    await mouse.open("mark")
    const first = combo("Field", group("Field 1"))
    await first.click()
    await first.selectOptions("State")
    await expect.element(first).toHaveFocus()
    await page.getByRole("button", { name: "Add field" }).click()
    await expect.element(combo("Field", group("Field 2"))).toHaveFocus()
    await page.getByRole("button", { name: "Remove Field 2" }).click()
    await expect.element(first).toHaveFocus()
  })

  it("does the same for values, and scrolls a long list of options", async () => {
    const client = createMockWorkflowClient()
    const types = client.recordTypes
    client.recordTypes = async () =>
      (await types()).map((r) => ({ ...r, fields: [...r.fields, { key: "site", label: "Site", kind: "choice" as const, options: Array.from({ length: 9 }, (_, i) => ({ value: `s${i}`, label: `Site ${i}` })) }] }))
    await renderState(fakeApi().api, <BuilderPage client={client} workflowKey="network_incident_escalation" onBack={() => {}} />)
    await page.getByRole("button", { name: /^Is it a network incident\? Condition/ }).click()
    await combo("Operator").selectOptions("is one of")
    await page.getByRole("button", { name: "Add value" }).click()
    await expect.element(textbox("Value 2")).toHaveFocus()
    await page.getByRole("button", { name: "Remove value 2" }).click()
    await expect.element(textbox("Value 1")).toHaveFocus()
    await combo("Field").selectOptions("Site")
    const box = page.getByRole("checkbox", { name: "Site 0" }).element().closest("label")!.parentElement!
    expect([box.clientHeight, getComputedStyle(box).overflowY]).toEqual([320, "auto"])
  })

  it("has no accessibility violations", async () => {
    await seed(branch, {})
    await mouse.open("by_risk")
    await expect.element(group("Case 2")).toBeInTheDocument()
    await page.getByRole("heading", { level: 1 }).hover()
    await new Promise((r) => setTimeout(r, 500))
    expect(await axeViolations()).toEqual([])
  })
})

// Part 5: Admin / Workflow builder / Step with a policy test, read-only (Stitch 5419d6c11c3d4a9eadf222421ca9a4e7).
const POLICY = `{"format":"nava.workflow/v1","trigger":{"on":"record.updated","entity":"incident"},"start":"can_edit","steps":[{"key":"can_edit","type":"condition","policy":{"entity_type":"incident","name":"assignee_edit"},"who":"assignee","op":"write","then":"yes","else":"wait"},{"key":"yes","type":"end"},{"key":"wait","type":"timer","duration":"P1D","next":"no"},{"key":"no","type":"end"}]}`
const TEST = { key: "can_edit", type: "condition", policy: { entity_type: "incident", name: "assignee_edit" }, who: "assignee", op: "write" }

describe("draft: a step with a policy test", () => {
  const panel = () => page.getByRole("complementary")
  const addButtons = (way: string) => page.getByRole("button", { name: new RegExp(`Add a step: can_edit, ${way}`) })
  const policyStep = (client: MockWorkflowClient, key: string) => stored(client, key).steps.find((s) => s.key === "can_edit")!
  const rows = () => [...panel().element().querySelectorAll("dl > div")].map((row) => [row.querySelector("dt")!.textContent, ...[...row.querySelectorAll("dd")].map((d) => d.textContent)])
  const toCanvas = () => page.getByText("Canvas", { exact: true }).click()
  const canDrag = (way: string) => document.querySelector(`.react-flow__node[data-id="step:can_edit"] [data-handleid="${way}"]`)!.classList.contains("connectable")
  const dot = (way: string) => getComputedStyle(document.querySelector(`.react-flow__node[data-id="step:can_edit"] [data-handleid="${way}"]`)!).opacity
  async function remove(step: string) {
    await mouse.open(step)
    await panel().getByRole("button", { name: "Remove step" }).click()
  }
  const confirm = () => page.getByRole("dialog").getByRole("button", { name: "Remove step" }).click()

  it("shows what it tests as text, with nothing to change", async () => {
    await seed(POLICY, {})
    await mouse.open("can_edit")
    await expect.element(panel().getByText("This step tests an access policy, so it can't be changed on this screen. You can still remove it.")).toBeVisible()
    expect(rows()).toEqual([
      ["Name", "can_edit"],
      ["Who", "Assignee"],
      ["Access tested", "Change the record"],
      ["Access policy", "assignee_edit", "Record type: Incident"],
      ["If yes, go to", "yes"],
      ["If no, go to", "wait"],
    ])
    expect(panel().element().querySelectorAll("input, select, textarea")).toHaveLength(0)
    expect(panel().getByRole("button", { name: /Add a new step|Add step/ }).elements()).toHaveLength(0)
  })

  it("has no way to add a step on its lines, on the canvas or in the outline", async () => {
    await seed(POLICY, {})
    // The timer behind "If no" still offers its own line.
    await expect.element(page.getByRole("button", { name: /Add a step: wait, / })).toBeInTheDocument()
    expect(addButtons("If").elements()).toHaveLength(0)
    await toCanvas()
    await expect.element(page.getByRole("button", { name: "Add a step at the start" })).toBeInTheDocument()
    expect(addButtons("If").elements()).toHaveLength(0)
    expect([canDrag("then"), canDrag("else")]).toEqual([false, false])
    expect([dot("then"), dot("else")]).toEqual(["0", "0"])
  })

  it("is sent back as it was read after another step is changed", async () => {
    const { client, key } = await seed(POLICY, {})
    await mouse.open("wait")
    await mouse.write(textbox("Wait for"), "3")
    await expect.poll(() => stored(client, key).steps.find((s) => s.key === "wait")!.duration).toBe("P3D")
    expect(policyStep(client, key)).toEqual({ ...TEST, then: "yes", else: "wait" })
  })

  it("comes back unchanged after Remove and Undo", async () => {
    const { client, key } = await seed(POLICY, {})
    await remove("can_edit")
    await confirm()
    await expect.poll(() => stored(client, key).steps.some((s) => s.key === "can_edit")).toBe(false)
    await page.getByRole("button", { name: "Undo" }).last().click()
    await writes(client, key, POLICY)
  })

  it.each(["canvas", "outline"])("takes a new step where an End was removed, on the %s, and locks the line again", async (view) => {
    const { client, key } = await seed(POLICY, {})
    await remove("yes")
    await expect.element(page.getByRole("dialog").getByRole("combobox", { name: "Go to" })).toHaveValue("")
    await confirm()
    await expect.poll(() => policyStep(client, key)).toEqual({ ...TEST, else: "wait" })
    const add = addButtons("If yes")
    if (view === "canvas") {
      await toCanvas()
      await expect.element(add).toBeInTheDocument()
      expect([canDrag("then"), canDrag("else")]).toEqual([true, false])
      expect([dot("then"), dot("else")]).toEqual(["1", "0"])
      await add.click()
      await page.getByRole("menuitem", { name: /^End/ }).click()
    } else {
      await tabTo(add)
      await userEvent.keyboard("{Enter}")
      const item = page.getByRole("menuitem", { name: /^End/ })
      await expect.element(item).toBeVisible()
      for (let i = 0; i < 10 && document.activeElement !== item.element(); i++) await userEvent.keyboard("{ArrowDown}")
      await userEvent.keyboard("{Enter}")
    }
    await expect.poll(() => policyStep(client, key).then).toBeDefined()
    expect(policyStep(client, key)).toEqual({ ...TEST, then: expect.any(String), else: "wait" })
    await expect.poll(() => addButtons("If").elements().length).toBe(0)
    if (view === "canvas") expect(canDrag("then")).toBe(false)
  })

  it("has no accessibility violations, and Close and Remove step work by keyboard", async () => {
    await seed(POLICY, {})
    await keyboard.open("can_edit")
    await expect.element(panel().getByText("Access tested")).toBeVisible()
    await page.getByRole("heading", { level: 1 }).hover()
    await new Promise((r) => setTimeout(r, 500))
    expect(await axeViolations()).toEqual([])
    const close = panel().getByRole("button", { name: "Close" })
    await tabTo(close)
    await userEvent.tab()
    expect(document.activeElement).toBe(panel().getByRole("button", { name: "Remove step" }).element())
    await userEvent.keyboard("{Enter}")
    await expect.element(page.getByRole("dialog")).toBeVisible()
    await userEvent.keyboard("{Escape}")
    await expect.element(page.getByRole("dialog")).not.toBeInTheDocument()
    await keyboard.press(close)
    await expect.element(panel()).not.toBeInTheDocument()
  })
})
