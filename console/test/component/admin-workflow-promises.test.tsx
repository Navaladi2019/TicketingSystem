// TICK-1903 (S87), PR 7: the screen promises only what the server does (Stitch "Switched off"
// ff6bbd132c76426b8bba8b1f45e48bb5, "Step forms, values" d266b364fb2047ee84f845982abb1c72, "Problems, values and
// secret fields" 1d2a5111aa9648c689906eb32477d3da).
import { describe, expect, it } from "vitest"
import { page, userEvent } from "vitest/browser"

import { axeViolations, fakeApi, renderState } from "./harness"
import { BuilderPage } from "~/admin/workflows/BuilderPage"
import { WorkflowError, type RecordField } from "~/admin/workflows/client"
import { literalNumber, readBody, writeBody, type Step, type Trigger } from "~/admin/workflows/model"
import { WorkflowsPage } from "~/admin/workflows/WorkflowsPage"
import { createMockWorkflowClient, type MockWorkflowClient } from "./workflows-fake/mock"
import { checkBody } from "./workflows-fake/mockCheck"

const FAST = { pause: 50, retries: [50] }
const button = (name: string | RegExp) => page.getByRole("button", { name, exact: typeof name === "string" })
const text = (t: string | RegExp) => page.getByText(t, { exact: typeof t === "string" })
const select = (name: string) => page.getByRole("combobox", { name, exact: true })
const box = (name: string) => page.getByRole("textbox", { name, exact: true })
const heading = (name: string) => page.getByRole("heading", { name, exact: true })
const everywhere = () => document.body.innerHTML + [...document.querySelectorAll("input, textarea, select")].map((e) => (e as HTMLInputElement).value).join(" ")

const EXTRA: RecordField[] = [
  { key: "note", label: "Site note", kind: "text", clears: true },
  { key: "opened", label: "Opened on", kind: "text" },
  { key: "bank", label: "Bank account", kind: "hidden" },
]

/** A new draft on the request type with these steps, and the client that holds it. */
async function drafted(steps: Step[], { trigger = {}, client = createMockWorkflowClient() }: { trigger?: Partial<Trigger>; client?: MockWorkflowClient } = {}) {
  const types = client.recordTypes
  client.recordTypes = async () => (await types()).map((r) => (r.key === "request" ? { ...r, fields: [...r.fields, ...EXTRA] } : r))
  const { key } = await client.createDraft({ name: "Promises", entity: "request", on: "record.created" })
  const { draft, etag } = await client.draft(key)
  const body = readBody(draft.body)
  await client.saveDraft(key, { ...draft, body: writeBody({ ...body, trigger: { ...body.trigger, ...trigger }, start: steps[0]?.key ?? "", steps }) }, etag)
  return { client, key }
}
async function open(client: MockWorkflowClient, key: string) {
  await renderState(fakeApi().api, <BuilderPage client={client} workflowKey={key} onBack={() => {}} timing={FAST} />)
  await expect.element(page.getByRole("heading", { level: 1 })).toBeVisible()
}
const card = async (step: string) => {
  await expect.poll(() => document.querySelector(`[data-step-key="${step}"]`)).not.toBeNull()
  document.querySelector<HTMLElement>(`[data-step-key="${step}"]`)!.click()
}
const check = () => button("Check and publish").click()
const stored = (client: MockWorkflowClient, key: string, step = "step_1") => readBody(client.saved(key)!.body).steps.find((s) => s.key === step) as unknown as Record<string, unknown>

const END: Step = { key: "end", type: "end" }
const update = (set: Record<string, unknown>): Step => ({ key: "step_1", type: "update_record", set, next: "end" })
const condition = (field: string, op: string, value?: unknown): Step => ({ key: "step_1", type: "condition", field, op, ...(value === undefined ? {} : { value }), then: "end", else: "end" })

describe("records already due", () => {
  const RENEWAL = "contract_renewal_reminder"
  const also = () => page.getByRole("radio", { name: "Also start for the 12 records already due" })
  async function republish(offset: string) {
    const client = createMockWorkflowClient()
    await client.setEnabled(RENEWAL, true)
    client.touch(RENEWAL, { id: "u2", display_name: "Sam" })
    const { draft, etag } = await client.draft(RENEWAL)
    const body = readBody(draft.body)
    await client.saveDraft(RENEWAL, { ...draft, base_version: 1, body: writeBody({ ...body, trigger: { ...body.trigger, offset } }) }, etag)
    await open(client, RENEWAL)
    await check()
    await expect.element(heading("No problems found")).toBeVisible()
  }

  it("offers no choice where the live version starts the same way", async () => {
    await republish("-P30D")
    expect(also().elements()).toHaveLength(0)
    expect(text("Records already due").elements()).toHaveLength(0)
  })

  it("offers it where the offset differs", async () => {
    await republish("-P7D")
    await expect.element(also()).toBeVisible()
    await expect.element(page.getByRole("radio", { name: "Start only for records that become due after you publish" })).toBeVisible()
  })
})

describe("a workflow that is switched off", () => {
  const OFF = "This workflow is switched off"
  const escalation = async (enabled: boolean, client = createMockWorkflowClient()) => {
    await client.setEnabled("network_incident_escalation", enabled)
    await open(client, "network_incident_escalation")
    await check()
    return client
  }

  it("says that it starts nothing, and keeps the focus on the first box", async () => {
    await escalation(false)
    await expect.element(heading(OFF)).toBeVisible()
    await expect.element(text("Version 5 starts nothing until you switch it on. You can do that in the list of workflows.")).toBeVisible()
    await expect.element(heading("No problems found")).toHaveFocus()
    expect(text(/^Publishing makes version|starts? version/).elements()).toHaveLength(0)
    await expect.element(button("Publish version 5")).toBeEnabled()
    expect(await axeViolations()).toEqual([])
  })

  it("says it under the warnings too", async () => {
    const client = createMockWorkflowClient()
    const found = client.checkDraft
    client.checkDraft = async (key) => ({ ...(await found(key)), warnings: [{ step: null, pointer: "", code: "result_hidden_for_some" }] })
    await escalation(false, client)
    await expect.element(heading(OFF)).toBeVisible()
    await expect.element(page.getByRole("heading", { level: 2 }).first()).toHaveFocus()
    expect(document.activeElement!.textContent).not.toBe(OFF)
  })

  it("offers the records already due from the day it is switched on", async () => {
    const client = createMockWorkflowClient()
    // Switched off, and a draft that starts on another day than the live version.
    const key = "contract_renewal_reminder"
    client.touch(key, { id: "u2", display_name: "Sam" })
    const { draft, etag } = await client.draft(key)
    const body = readBody(draft.body)
    await client.saveDraft(key, { ...draft, base_version: 1, body: writeBody({ ...body, trigger: { ...body.trigger, offset: "-P7D" } }) }, etag)
    await open(client, key)
    await check()
    await expect.element(page.getByRole("radio", { name: "Start only for records that become due after you switch it on" })).toBeChecked()
    await expect.element(page.getByRole("radio", { name: "Also start for the 12 records already due" })).toBeVisible()
  })

  it("says nothing for one that is on", async () => {
    await escalation(true)
    await expect.element(heading("No problems found")).toBeVisible()
    expect(text(OFF).elements()).toHaveLength(0)
  })

  it("can't be checked while the list can't be read", async () => {
    const client = createMockWorkflowClient()
    client.fail("list", new TypeError("connection lost"))
    await escalation(true, client)
    await expect.element(heading("We couldn't check the draft")).toBeVisible()
    await button("Check again").click()
    await expect.element(heading("No problems found")).toBeVisible()
  })
})

describe('"is one of" with nothing chosen', () => {
  it("removes the value when the last box is unticked, so the check asks for it", async () => {
    const { client, key } = await drafted([condition("/assignment_group", "in", ["network-operations"]), END])
    await open(client, key)
    await card("step_1")
    await page.getByRole("checkbox", { name: "network-operations" }).or(page.getByRole("checkbox").first()).first().click()
    await expect.poll(() => "value" in stored(client, key)).toBe(false)
    await check()
    await expect.element(text('Fill in "Value".')).toBeVisible()
  })

  it("stores no blank row, and removes the value of an emptied box", async () => {
    const { client, key } = await drafted([condition("/note", "in", ["a"]), END])
    await open(client, key)
    await card("step_1")
    await button("Add value").click()
    await expect.element(box("Value 2")).toHaveFocus()
    await box("Value 1").fill("b")
    await expect.poll(() => stored(client, key).value).toEqual(["b"])
    await box("Value 1").fill("")
    await expect.poll(() => "value" in stored(client, key)).toBe(false)
    await expect.element(box("Value 2")).toBeVisible()
    await box("Value 2").fill("c")
    await expect.poll(() => stored(client, key).value).toEqual(["c"])
  })
})

describe("a value that is no longer an option", () => {
  const GONE = "9c2e7d10-5b3a-4f7e-8a61-0d4c5e6f2222"

  it("is a ticked box above the options, which can be unticked and ticked again", async () => {
    const { client, key } = await drafted([condition("/assignment_group", "in", [GONE]), END])
    await open(client, key)
    await card("step_1")
    const old = page.getByRole("checkbox", { name: `${GONE} (no longer an option)` })
    await expect.element(old).toBeChecked()
    expect(page.getByRole("checkbox").elements()[0]).toBe(old.element())
    await old.click()
    await expect.poll(() => "value" in stored(client, key)).toBe(false)
    await expect.element(old).not.toBeChecked()
    await old.click()
    await expect.poll(() => stored(client, key).value).toEqual([GONE])
    expect(await axeViolations()).toEqual([])
  })

  it('reads the same under "equals"', async () => {
    const { client, key } = await drafted([condition("/assignment_group", "eq", GONE), END])
    await open(client, key)
    await card("step_1")
    await expect.element(select("Value")).toBeVisible()
    expect((select("Value").element() as HTMLSelectElement).selectedOptions[0]!.textContent).toBe(`${GONE} (no longer an option)`)
  })
})

// TICK-1966: `null` in a condition, written through the API.
describe("an empty value in a condition", () => {
  const options: RecordField = { key: "tier", label: "Tier", kind: "choice", options: [{ value: "gold", label: "Gold" }, { value: "basic", label: "Basic" }] }
  const boss: RecordField = { key: "boss", label: "Boss", kind: "person" }
  const opened = async (step: Step) => {
    const client = createMockWorkflowClient()
    const types = client.recordTypes
    client.recordTypes = async () => (await types()).map((r) => (r.key === "request" ? { ...r, fields: [...r.fields, options, boss] } : r))
    const made = await drafted([step, END], { client })
    await open(client, made.key)
    await card("step_1")
    return made
  }
  const empty = () => page.getByRole("checkbox", { name: "Empty value", exact: true })

  it('reads "Choose…" under one option, and an option replaces it', async () => {
    const { client, key } = await opened(condition("/tier", "eq", null))
    await expect.element(select("Value")).toBeVisible()
    const box = select("Value").element() as HTMLSelectElement
    expect([...box.options].map((o) => o.textContent)).toEqual(["Choose…", "Gold", "Basic"])
    expect(box.selectedOptions[0]!.textContent).toBe("Choose…")
    await select("Value").selectOptions("Gold")
    await expect.poll(() => stored(client, key).value).toBe("gold")
  })

  it("is one ticked box in a list, stays while another is ticked, and goes away once unticked", async () => {
    const { client, key } = await opened(condition("/tier", "in", [null, "gold", null]))
    await expect.element(empty()).toBeChecked()
    expect(empty().elements()).toHaveLength(1)
    expect(await axeViolations()).toEqual([])
    await page.getByRole("checkbox", { name: "Basic" }).click()
    await expect.poll(() => stored(client, key).value).toEqual([null, "gold", "basic"])
    await empty().click()
    await expect.poll(() => stored(client, key).value).toEqual(["gold", "basic"])
    expect(empty().elements()).toHaveLength(0)
    await expect.element(page.getByRole("checkbox", { name: "Gold" })).toHaveFocus()
  })

  it("leaves no value when it was the only one", async () => {
    const { client, key } = await opened(condition("/tier", "in", [null]))
    await empty().click()
    await expect.poll(() => "value" in stored(client, key)).toBe(false)
  })

  it.each<[string, unknown, string]>([["eq", null, "Value"], ["in", ["u1", null], "Value 2"]])('is "Empty value" for a person under %s', async (op, value, label) => {
    await opened(condition("/boss", op, value))
    await expect.element(box(label)).toHaveValue("Empty value")
    await expect.element(box(label)).toHaveAttribute("readonly")
  })

  it("is an empty box for a text", async () => {
    await opened(condition("/note", "eq", null))
    await expect.element(box("Value")).toHaveValue("")
  })

  it("has one row for each problem on the check page, and marks the step", async () => {
    const { client, key } = await drafted([condition("/note", "in", [null, "a", null]), END])
    const at = (n: number) => ({ step: "step_1", pointer: `/steps/step_1/value/${n}`, code: "null_comparison" })
    client.checkDraft = async () => ({ problems: [at(0), at(2)], warnings: [], date_trigger: null, base_version: 0, current_version: 0, open_runs: [], open_runs_capped: false })
    await open(client, key)
    await check()
    await expect.element(heading("Fix 2 problems before you publish")).toBeVisible()
    expect(text('The values for "Site note" include an empty one, which a condition can\'t check for. Change or remove it, or choose another field.').elements()).toHaveLength(2)
    await expect.element(button("Publish version 1")).toBeDisabled()
  })
})

describe("a blank value in Fields to set", () => {
  const CLEARS = "If you leave this empty, the step clears the field."

  it("says under a plain text that the step clears the field, only while it is empty", async () => {
    const { client, key } = await drafted([update({ note: "" }), END])
    await open(client, key)
    await card("step_1")
    await expect.element(box("Value")).toHaveAccessibleDescription(CLEARS)
    await box("Value").fill("Gate B")
    await expect.poll(() => text(CLEARS).elements().length).toBe(0)
  })

  it("says nothing under a date", async () => {
    const { client, key } = await drafted([update({ opened: "" }), END])
    await open(client, key)
    await card("step_1")
    await expect.element(box("Value")).toBeVisible()
    expect(text(CLEARS).elements()).toHaveLength(0)
  })
})

describe("a number box with other text", () => {
  const AT_BOX = "Enter only a number, such as 5."
  const PROBLEM = 'Enter only a number for "Amount".'
  const bad: Array<[string, Step, string]> = [
    ["a field to set", update({ amount: "5 days" }), "Value"],
    ["a condition", condition("/amount", "eq", "5 days"), "Value"],
    ["a branch case", { key: "step_1", type: "branch", cases: [{ field: "/amount", op: "eq", value: "5 days", next: "end" }], default: "end" }, "Value"],
    ["a row of is one of", condition("/amount", "in", ["5 days"]), "Value 1"],
  ]

  it.each(bad)("blocks publishing in %s, and 5 clears it", async (_, step, label) => {
    const { client, key } = await drafted([step, END])
    await open(client, key)
    await check()
    await expect.element(heading("Fix 1 problem before you publish")).toBeVisible()
    await expect.element(text(PROBLEM)).toBeVisible()
    await expect.element(button("Publish version 1")).toBeDisabled()
    await button(/^Go to step/).click()
    await expect.element(box(label)).toHaveAttribute("aria-invalid", "true")
    await expect.element(box(label)).toHaveAccessibleDescription(AT_BOX)
    // The red border: not the colour of an ordinary box.
    expect(getComputedStyle(box(label).element()).borderTopColor).not.toBe(getComputedStyle(box("Name").element()).borderTopColor)
    expect(await axeViolations()).toEqual([])
    await box(label).fill("5")
    await expect.poll(() => text(AT_BOX).elements().length).toBe(0)
    await expect.poll(() => writeBody(readBody(client.saved(key)!.body))).toContain("5")
    await check()
    await expect.element(heading("No problems found")).toBeVisible()
  })

  it("says so only once the person leaves the box", async () => {
    const { client, key } = await drafted([update({ amount: "" }), END])
    await open(client, key)
    await card("step_1")
    await box("Value").fill("5 days")
    expect(text(AT_BOX).elements()).toHaveLength(0)
    await userEvent.tab()
    await expect.element(text(AT_BOX)).toBeVisible()
    await expect.poll(() => stored(client, key).set).toEqual({ amount: "5 days" })
  })

  it("takes a long number as a number", async () => {
    const { client, key } = await drafted([update({ amount: literalNumber("9007199254740993") }), END])
    await open(client, key)
    await card("step_1")
    await expect.element(box("Value")).toHaveValue("9007199254740993")
    expect(text(AT_BOX).elements()).toHaveLength(0)
    await check()
    await expect.element(heading("No problems found")).toBeVisible()
  })

  it("shows one problem where the server reports the place too", async () => {
    const { client, key } = await drafted([update({ amount: "5 days" }), END])
    client.checkDraft = async () => ({ problems: [{ step: "step_1", pointer: "/steps/step_1/set/amount", code: "invalid" }], warnings: [], date_trigger: null, base_version: 0, current_version: 0, open_runs: [], open_runs_capped: false })
    await open(client, key)
    await check()
    await expect.element(heading("Fix 1 problem before you publish")).toBeVisible()
  })
})

describe("problems the builder can't fix or must explain", () => {
  const SECRET = "4711-SECRET"
  const sentence = 'The field "Bank account" is secret, so a workflow can\'t use it. Remove it or choose another field.'
  const answer = (client: MockWorkflowClient, step: string | null, pointer: string, code: string) => {
    client.checkDraft = async () => ({ problems: [{ step, pointer, code }], warnings: [], date_trigger: null, base_version: 0, current_version: 0, open_runs: [], open_runs_capped: false })
  }

  it.each<[string, Step, string]>([
    ["a field to set", update({ bank: SECRET }), "/steps/step_1/set/bank"],
    ["a condition", condition("/bank", "eq", SECRET), "/steps/step_1/field"],
    ["a branch case", { key: "step_1", type: "branch", cases: [{ field: "/bank", op: "eq", value: SECRET, next: "end" }], default: "end" }, "/steps/step_1/cases/0/field"],
  ])("names the secret field used by %s, never its value", async (_, step, pointer) => {
    const { client, key } = await drafted([step, END])
    answer(client, "step_1", pointer, "secret_field")
    await open(client, key)
    await check()
    await expect.element(text(sentence)).toBeVisible()
    expect(everywhere()).not.toContain(SECRET)
  })

  it("names a secret field in the start condition, and how to get out", async () => {
    const when = { any: [{ not: { field: { path: "/bank", op: "eq", value: SECRET } } }] }
    const { client, key } = await drafted([END], { trigger: { when } })
    // The sample check points where the server does (PR 8).
    const fields = { key: "request", label: "Request", fields: EXTRA }
    const [problem] = checkBody(readBody((await client.draft(key)).draft.body), fields)
    expect(problem).toEqual({ step: null, pointer: "/trigger/when/any/0/not/field/path", code: "secret_field" })
    answer(client, null, problem!.pointer, "secret_field")
    await open(client, key)
    await check()
    await expect.element(text('The start condition uses the field "Bank account", which is secret. You can\'t change this here. Save the draft through the API without it, or create a new workflow.')).toBeVisible()
    await expect.element(button("Go to step: Request created")).toBeVisible()
    expect(everywhere()).not.toContain(SECRET)
  })

  it("answers secret_field from the sample check too", async () => {
    const body = { format: "nava.workflow/v1", trigger: { on: "record.created", entity: "request" }, start: "step_1", steps: [update({ bank: "x" }), END] }
    expect(checkBody(body, { key: "request", label: "Request", fields: EXTRA })).toEqual([{ step: "step_1", pointer: "/steps/0/set/bank", code: "secret_field" }])
  })

  it("says to create a new workflow for a date field that can't start one", async () => {
    const { client, key } = await drafted([END])
    answer(client, null, "/trigger/field", "date_field_required")
    await open(client, key)
    await check()
    await expect.element(text("This workflow can't start on the date field it names. You can't change the start here, so create a new workflow with another date field.")).toBeVisible()
  })
})

describe("smaller points", () => {
  it('shows "Choose…" for an operator the API does not know on a read-only field', async () => {
    const { client, key } = await drafted([condition("/bank", "gt", "x"), END])
    await open(client, key)
    await card("step_1")
    await expect.element(select("Operator")).toHaveValue("")
    expect([...(select("Operator").element() as HTMLSelectElement).options].map((o) => o.textContent)).toEqual(["Choose…", "equals", "does not equal"])
  })

  it('focuses the heading again when Try again ends in "unconfirmed" again', async () => {
    const client = createMockWorkflowClient()
    client.fail("publishDraft", new WorkflowError(500, "internal"), 2)
    await open(client, "network_incident_escalation")
    await check()
    await button("Publish version 5").click()
    const unconfirmed = heading("We couldn't confirm that version 5 was published")
    await expect.element(unconfirmed).toHaveFocus()
    await button("Try again").click()
    await expect.element(button("Try again")).toBeEnabled()
    await expect.element(unconfirmed).toHaveFocus()
  })

  it('wraps a long "Runs when" in the list', async () => {
    await renderState(fakeApi().api, <WorkflowsPage client={createMockWorkflowClient()} onOpen={() => {}} />)
    const cell = page.getByRole("cell", { name: "Incident created" })
    await expect.element(cell).toBeVisible()
    expect(getComputedStyle(cell.element()).whiteSpace).toBe("normal")
  })
})
