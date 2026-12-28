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
    await hand.choose(combo("Next, go to"), "done")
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
    await hand.choose(combo("Next, go to"), "done")
    await writes(client, key, updateRecord)
  })

  it("end, with a result and without", async () => {
    const { client, key } = await seed(end, {})
    await hand.open("done")
    await hand.write(textbox("Result (optional)"), "Approved")
    await expect.poll(() => stored(client, key).steps[0]).toEqual({ key: "done", type: "end", result: "approved" })
    expect(client.saved(key)!.result_labels).toEqual({ approved: "Approved" })
    await hand.write(textbox("Result (optional)"), "")
    await writes(client, key, end)
    expect(client.saved(key)!.result_labels).toEqual({})
  })
})

describe("draft: step forms", () => {
  it("shows a step with a policy test without a form, and keeps it as it is", async () => {
    await seed(condition, {})
    await mouse.open("can_edit")
    await expect.element(textbox("Name")).toHaveAttribute("readonly")
    expect(page.getByRole("complementary").getByRole("combobox").elements()).toHaveLength(0)
  })

  it("shows a control it does not know as a step it cannot change", async () => {
    const client = createMockWorkflowClient()
    const types = client.stepTypes
    client.stepTypes = async () => (await types()).map((s) => ({ ...s, form: [...s.form, { control: "slider", path: "/x", label: "X" }] }))
    await renderState(fakeApi().api, <BuilderPage client={client} workflowKey="network_incident_escalation" onBack={() => {}} />)
    await page.getByRole("button", { name: /^Wait two days Timer/ }).click()
    await expect.element(textbox("Name")).toHaveAttribute("readonly")
    expect(page.getByRole("complementary").getByRole("combobox").elements()).toHaveLength(0)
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
