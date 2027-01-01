// TICK-1903 (S87), PR 2, the design review: a person who is already set, a secret in the start, the draft limit,
// the check page's subtitle and the Failed runs column.
import { afterEach, describe, expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"

import { axeViolations, fakeApi, renderState } from "./harness"
import { BuilderPage } from "~/admin/workflows/BuilderPage"
import { WorkflowError } from "~/admin/workflows/client"
import { readBody, writeBody, type Step } from "~/admin/workflows/model"
import { WorkflowsPage } from "~/admin/workflows/WorkflowsPage"
import { createMockWorkflowClient, type MockWorkflowClient } from "./workflows-fake/mock"

const KEY = "network_incident_escalation"
const LEAD = "4b1f0a52-7c1d-4c55-9a51-2f1f6f0c1111"
const OTHER = "4b1f0a52-7c1d-4c55-9a51-2f1f6f0c2222"
const FAST = { pause: 50, retries: [50] }
const button = (name: string | RegExp) => page.getByRole("button", { name, exact: typeof name === "string" })
const card = (name: string) => page.getByRole("button", { name: new RegExp(`^${name.replace("?", "\\?")} (Condition|Update record)`) })
const select = (name: string) => page.getByRole("combobox", { name, exact: true })

/** The sample client, whose incident also has the two person fields, with `steps` changed in the draft. */
async function withPeople(steps: Record<string, Record<string, unknown>>) {
  const client = createMockWorkflowClient()
  const types = client.recordTypes
  client.recordTypes = async () =>
    (await types()).map((r) => (r.key === "incident" ? { ...r, fields: [...r.fields, { key: "assignee", label: "Assignee", kind: "person" as const }, { key: "requester", label: "Requester", kind: "person" as const }] } : r))
  const { draft, etag } = await client.draft(KEY)
  const body = readBody(draft.body)
  body.steps = body.steps.map((s) => (steps[s.key] ? ({ ...s, ...steps[s.key] } as Step) : s))
  await client.saveDraft(KEY, { ...draft, body: writeBody(body) }, etag)
  return client
}
async function open(client: MockWorkflowClient) {
  await renderState(fakeApi().api, <BuilderPage client={client} workflowKey={KEY} onBack={() => {}} timing={FAST} />)
  await expect.element(page.getByRole("heading", { level: 1, name: "Network incident escalation" })).toBeVisible()
  await page.getByText("Outline", { exact: true }).click()
}
const step = (client: MockWorkflowClient, key: string) => readBody(client.saved(KEY)!.body).steps.find((s) => s.key === key) as unknown as Record<string, unknown>
const offered = (name: string) => [...(select(name).element() as HTMLSelectElement).options].map((o) => o.textContent)
async function readOnly(label: string, value: string) {
  const box = page.getByRole("textbox", { name: label, exact: true })
  await expect.element(box).toHaveValue(value)
  await expect.element(box).toHaveAttribute("readonly")
  ;(box.element() as HTMLInputElement).focus()
  await expect.element(box).toHaveFocus()
}
/** Another change, so the draft is saved again. */
async function rename(client: MockWorkflowClient) {
  await button("Rename workflow").click()
  await page.getByRole("textbox", { name: "Workflow name" }).fill("Renamed")
  await userEvent.keyboard("{Enter}")
  await expect.poll(() => client.saved(KEY)!.name).toBe("Renamed")
}

const UPDATE_HELP = "This person was set through the API and can't be changed here. You can remove the field."
const CONDITION_HELP = "This person was set through the API and can't be changed here. You can choose another field."

describe("a person who is already set", () => {
  it.each([
    ["assignee", "Assignee"],
    ["requester", "Requester"],
  ])("%s in Update record: the label, a read-only box, and the value kept", async (key, label) => {
    const client = await withPeople({ step_2: { set: { [key]: LEAD } } })
    await open(client)
    await card("Assign to the network team").click()
    await expect.element(select("Field")).toHaveValue(key)
    expect(offered("Field")).toContain(label)
    await readOnly("Value", LEAD)
    await expect.element(page.getByText(UPDATE_HELP)).toBeVisible()
    // Not offered for a new choice.
    await button("Add field").click()
    const added = page.getByRole("group", { name: "Field 2" }).getByRole("combobox").element() as HTMLSelectElement
    expect([...added.options].map((o) => o.textContent)).not.toContain("Assignee")
    expect([...added.options].map((o) => o.textContent)).not.toContain("Requester")
    expect(await axeViolations()).toEqual([])
    await rename(client)
    expect(step(client, "step_2").set).toEqual({ [key]: LEAD })
  })

  it("in a Condition: the label, a read-only box, and the value kept", async () => {
    const client = await withPeople({ step_1: { field: "/assignee", op: "eq", value: LEAD } })
    await open(client)
    await card("Is it a network incident?").click()
    await expect.element(select("Field")).toHaveValue("/assignee")
    expect(offered("Field")).not.toContain("Requester")
    await readOnly("Value", LEAD)
    await expect.element(page.getByText(CONDITION_HELP)).toBeVisible()
    await rename(client)
    expect(step(client, "step_1").value).toBe(LEAD)
  })

  it("with several people in is one of: every id read-only, none added or removed", async () => {
    const client = await withPeople({ step_1: { field: "/requester", op: "in", value: [LEAD, OTHER] } })
    await open(client)
    await card("Is it a network incident?").click()
    await readOnly("Value 1", LEAD)
    await readOnly("Value 2", OTHER)
    await expect.element(page.getByText(CONDITION_HELP)).toBeVisible()
    expect(button("Add value").elements()).toHaveLength(0)
    expect(button(/^Remove value/).elements()).toHaveLength(0)
    await rename(client)
    expect(step(client, "step_1").value).toEqual([LEAD, OTHER])
  })

  it("is not offered where none is set", async () => {
    const client = await withPeople({})
    await open(client)
    await card("Is it a network incident?").click()
    expect(offered("Field")).not.toContain("Assignee")
    expect(offered("Field")).not.toContain("Requester")
  })
})

describe("the check page", () => {
  const check = async (pointer: string) => {
    const client = createMockWorkflowClient()
    client.checkDraft = async () => Promise.reject(new WorkflowError(422, "config_secret_in_content", { pointer }))
    await renderState(fakeApi().api, <BuilderPage client={client} workflowKey={KEY} onBack={() => {}} timing={FAST} />)
    await button("Check and publish").click()
    await expect.element(page.getByRole("heading", { name: "Remove a value that looks like a secret" })).toBeVisible()
  }

  it("says a secret in the start can't be removed here, with no link", async () => {
    await check("/trigger/when/value")
    await expect.element(page.getByText("The workflow's start", { exact: true })).toBeVisible()
    await expect.element(page.getByText(/^The value was added through the API/)).toBeVisible()
    expect(button(/^Go to/).elements()).toHaveLength(0)
  })

  it("says Draft based on version when the name is hidden", async () => {
    await check("/name")
    await expect.element(page.getByText("Draft based on version 4", { exact: true })).toBeVisible()
  })
})

describe("the draft limit", () => {
  afterEach(() => vi.restoreAllMocks())

  it("opens the list in a new tab, asks nothing and keeps the edits", async () => {
    const client = createMockWorkflowClient()
    client.saveDraft = async () => Promise.reject(new WorkflowError(422, "too_many_drafts"))
    const onBack = vi.fn()
    await renderState(fakeApi().api, <BuilderPage client={client} workflowKey={KEY} onBack={onBack} timing={FAST} />)
    await button("Rename workflow").click()
    await page.getByRole("textbox", { name: "Workflow name" }).fill("Mine")
    await userEvent.keyboard("{Enter}")
    const link = page.getByRole("link", { name: "Open workflows in a new tab" })
    await expect.element(link).toHaveAttribute("href", "/admin/workflows")
    await expect.element(link).toHaveAttribute("target", "_blank")
    expect(button("Go to workflows").elements()).toHaveLength(0)
    // The new tab itself is the browser's; the click must leave this page as it is.
    link.element().addEventListener("click", (e) => e.preventDefault())
    await link.click()
    expect(page.getByRole("dialog").elements()).toHaveLength(0)
    expect(onBack).not.toHaveBeenCalled()
    await expect.element(page.getByRole("heading", { level: 1, name: "Mine" })).toBeVisible()
    await expect.element(button("Try again")).toBeVisible()
  })
})

describe("the Failed runs column", () => {
  const column = () => page.getByText("Failed runs", { exact: true })
  const list = async (client: MockWorkflowClient) => {
    await renderState(fakeApi().api, <WorkflowsPage client={client} onOpen={() => {}} />)
    await expect.element(page.getByText("Runs when", { exact: true })).toBeVisible()
  }

  it("shows the number of a row", async () => {
    await list(createMockWorkflowClient())
    await expect.element(column()).toBeVisible()
  })

  it("stays when no row has a number: the list counts them now (S88), and a dash says there is none", async () => {
    const client = createMockWorkflowClient()
    const rows = client.list
    client.list = async () => (await rows()).map((r) => ({ ...r, failed_runs: null }))
    await list(client)
    await expect.element(column()).toBeVisible()
    expect(page.getByRole("row").nth(1).getByRole("cell").elements()).toHaveLength(6)
  })
})

describe("a refused publish", () => {
  const refuse = (status: number, code: string) => new WorkflowError(status, code)
  const open = async (client: MockWorkflowClient, onBack = () => {}) => {
    await renderState(fakeApi().api, <BuilderPage client={client} workflowKey={KEY} onBack={onBack} timing={FAST} />)
    await button("Check and publish").click()
  }
  const forbidden = async (onBack: () => void) => {
    await expect.element(page.getByRole("heading", { name: "You can't publish this workflow" })).toHaveFocus()
    await expect.element(page.getByText(/your account no longer has that role/)).toBeVisible()
    expect(button("Try again").elements()).toHaveLength(0)
    expect(button(/^Publish version/).elements()).toHaveLength(0)
    expect(await axeViolations()).toEqual([])
    await button("Go to workflows").click()
    expect(onBack).toHaveBeenCalled()
  }

  it("403 on publish says so, and leads to the list", async () => {
    const client = createMockWorkflowClient()
    client.fail("publishDraft", refuse(403, "forbidden"))
    const onBack = vi.fn()
    await open(client, onBack)
    await button("Publish version 5").click()
    await forbidden(onBack)
  })

  it("403 on the check shows the same", async () => {
    const client = createMockWorkflowClient()
    client.fail("checkDraft", refuse(403, "forbidden"))
    const onBack = vi.fn()
    await open(client, onBack)
    await forbidden(onBack)
  })

  it.each([
    [400, "invalid_request"],
    [428, "precondition_required"],
    [422, "something_else"],
  ])("%i ends the attempt, and the next publish has a new key", async (status, code) => {
    const client = createMockWorkflowClient()
    const publish = client.publishDraft
    const keys: string[] = []
    client.publishDraft = async (key, req) => {
      keys.push(req.idempotencyKey)
      if (keys.length === 1) throw refuse(status, code)
      return publish(key, req)
    }
    await open(client)
    await button("Publish version 5").click()
    await expect.element(page.getByRole("heading", { name: "Version 5 wasn't published" })).toHaveFocus()
    await expect.element(page.getByText("Nothing was published, and your draft is safe. Check the draft again, then publish it.")).toBeVisible()
    await expect.element(button("Back to the draft")).toBeVisible()
    expect(button(/^Publish version/).elements()).toHaveLength(0)
    await button("Check again").click()
    await button("Publish version 5").click()
    await expect.poll(() => keys.length).toBe(2)
    expect(keys[1]).not.toBe(keys[0])
  })
})

const PARENT = "9c2e7d10-5b3a-4f7e-8a61-0d4c5e6f2222"
const DOOR = "4711-SECRET"
const EXTRA = [
  { key: "parent", label: "Parent record", kind: "value" as const },
  { key: "sites", label: "Affected sites", kind: "value" as const },
  { key: "door", label: "Door code", kind: "hidden" as const },
]
async function withFixed(steps: Record<string, Record<string, unknown>>) {
  const client = await withPeople(steps)
  const types = client.recordTypes
  client.recordTypes = async () => (await types()).map((r) => (r.key === "incident" ? { ...r, fields: [...r.fields, ...EXTRA] } : r))
  return client
}
/** The page's text, attributes and boxes. */
const everywhere = () => document.body.innerHTML + [...document.querySelectorAll("input, textarea, select")].map((e) => (e as HTMLInputElement).value).join(" ")

describe("a field that is set and can't be edited", () => {
  const plainHelp = "This value was set through the API and can't be changed here."
  const hiddenHelp = "This value is hidden. It was set through the API and can't be changed here."

  it.each([
    ["parent", "Parent record", PARENT, PARENT, plainHelp],
    ["sites", "Affected sites", ["Berlin", "Chennai"], "Berlin, Chennai", plainHelp],
    ["door", "Door code", DOOR, "Hidden value", hiddenHelp],
  ])("%s in Update record", async (key, label, value, shown, help) => {
    const client = await withFixed({ step_2: { set: { [key]: value } } })
    await open(client)
    await card("Assign to the network team").click()
    await expect.element(select("Field")).toHaveValue(key)
    expect(offered("Field")).toContain(label)
    await readOnly("Value", shown)
    await expect.element(page.getByText(`${help} You can remove the field.`)).toBeVisible()
    if (key === "door") expect(everywhere()).not.toContain(DOOR)
    await rename(client)
    expect(step(client, "step_2").set).toEqual({ [key]: value })
  })

  it.each([
    ["parent", PARENT, PARENT, plainHelp],
    ["sites", ["Berlin", "Chennai"], "Berlin, Chennai", plainHelp],
    ["door", DOOR, "Hidden value", hiddenHelp],
  ])("%s in Condition", async (key, value, shown, help) => {
    const client = await withFixed({ step_1: { field: `/${key}`, op: "eq", value } })
    await open(client)
    await card("Is it a network incident?").click()
    await readOnly("Value", shown)
    await expect.element(page.getByText(`${help} You can choose another field.`)).toBeVisible()
    if (key === "door") expect(everywhere()).not.toContain(DOOR)
    await select("Operator").selectOptions("ne")
    await rename(client)
    expect(step(client, "step_1").value).toEqual(value)
  })

  it("shows one box for a secret in is one of", async () => {
    const client = await withFixed({ step_1: { field: "/door", op: "in", value: [DOOR, "0000-SECRET"] } })
    await open(client)
    await card("Is it a network incident?").click()
    await readOnly("Value", "Hidden value")
    expect(everywhere()).not.toContain("SECRET")
  })

  it.each([
    ["a person with is one of", "/assignee", "in", [LEAD, OTHER], ["is one of"]],
    ["a list with equals", "/sites", "eq", ["Berlin"], ["equals", "does not equal"]],
    ["a secret with is one of", "/door", "in", [DOOR], ["is one of"]],
  ])("offers only the operators that keep the value's shape: %s", async (_, field, op, value, operators) => {
    const client = await withFixed({ step_1: { field, op, value } })
    await open(client)
    await card("Is it a network incident?").click()
    expect(offered("Operator")).toEqual(operators)
    if (operators.length > 1) await select("Operator").selectOptions("does not equal")
    await rename(client)
    expect(step(client, "step_1").value).toEqual(value)
    // A field that can be edited has all three back.
    await select("Field").selectOptions("Category")
    expect(offered("Operator").slice(-3)).toEqual(["equals", "does not equal", "is one of"])
  })

  it("says to remove the field where the check finds a problem in it", async () => {
    const client = await withFixed({ step_2: { set: { parent: "" } } })
    client.checkDraft = async () => ({ problems: [{ step: "step_2", pointer: "/steps/step_2/set/parent", code: "required" }], warnings: [], date_trigger: null, base_version: 4, current_version: 4, open_runs: [], open_runs_capped: false })
    await open(client)
    await button("Check and publish").click()
    await expect.element(page.getByText('Remove the field "Parent record". Its value can\'t be changed here.')).toBeVisible()
    await expect.element(button("Go to step: Assign to the network team")).toBeVisible()
  })
})

describe("a refused secret: no name from the draft on the check page", () => {
  const TOKEN = "ghp_SECRET"
  const INSIDE = `Log in with ${TOKEN} first`
  const NAMED = `Rotate ${TOKEN}`
  const UNTOUCHED = "Network incident escalation"
  const STEP = "Assign to the network team"

  /** The check refuses `pointer` in a draft with `set` in the second step, under these names. */
  async function refused(pointer: string, { set = {}, name = UNTOUCHED, stepName = STEP }: { set?: Record<string, unknown>; name?: string; stepName?: string }, at = "step_2") {
    const client = createMockWorkflowClient()
    const { draft, etag } = await client.draft(KEY)
    const body = readBody(draft.body)
    body.steps = body.steps.map((s) => (s.key === at ? ({ ...s, set } as Step) : s))
    await client.saveDraft(KEY, { ...draft, body: writeBody(body), name, labels: { ...draft.labels, step_2: stepName } }, etag)
    client.checkDraft = async () => Promise.reject(new WorkflowError(422, "config_secret_in_content", { pointer }))
    await renderState(fakeApi().api, <BuilderPage client={client} workflowKey={KEY} onBack={() => {}} timing={FAST} />)
    await button("Check and publish").click()
    await expect.element(page.getByRole("heading", { name: "Remove a value that looks like a secret" })).toBeVisible()
    return client
  }
  const noNames = async (...names: string[]) => {
    await expect.element(button("This workflow")).toBeVisible()
    await expect.element(page.getByText("Draft based on version 4", { exact: true })).toBeVisible()
    for (const gone of [TOKEN, ...names]) expect(everywhere() + document.title).not.toContain(gone)
  }

  it.each([
    ["inside a longer text in a setting, under the workflow's name", "/steps/1/set/assignment_group", { set: { assignment_group: INSIDE }, name: NAMED }],
    ["inside a longer text in a setting, under the step's name", "/steps/1/set/assignment_group", { set: { assignment_group: INSIDE }, stepName: NAMED }],
    ["inside a longer step name, under the workflow's name", "/labels/step_2", { stepName: INSIDE, name: NAMED }],
    ["a key, under the workflow's name", "/steps/1/set", { set: { [TOKEN]: "x" }, name: NAMED }],
    ["a key, under the step's name", "/steps/1/set", { set: { [TOKEN]: "x" }, stepName: NAMED }],
  ])("%s", async (_, pointer, draft) => {
    await refused(pointer, draft)
    await noNames(UNTOUCHED, STEP)
  })

  it("titles a setting's row with the step's type", async () => {
    await refused("/steps/1/set/assignment_group", { set: { assignment_group: TOKEN } })
    await expect.element(page.getByText("Update record", { exact: true })).toBeVisible()
    await expect.element(button("Go to step: Update record")).toBeVisible()
  })

  it("Go to step opens the right one of two steps of the same type", async () => {
    await refused("/steps/3/set/priority", { set: { priority: TOKEN } }, "step_4")
    await button("Go to step: Update record").click()
    await expect.poll(() => document.activeElement?.getAttribute("data-step-key")).toBe("step_4")
  })

  it("keeps the names for a change that is too large", async () => {
    const client = createMockWorkflowClient()
    client.fail("checkDraft", new WorkflowError(422, "change_too_large"))
    await renderState(fakeApi().api, <BuilderPage client={client} workflowKey={KEY} onBack={() => {}} timing={FAST} />)
    await button("Check and publish").click()
    await expect.element(page.getByRole("heading", { name: "This change is too large to publish" })).toBeVisible()
    await expect.element(button(UNTOUCHED)).toBeVisible()
  })
})

describe("a workflow that doesn't exist", () => {
  const open = async (client: MockWorkflowClient, onBack = () => {}) => renderState(fakeApi().api, <BuilderPage client={client} workflowKey="no_such_key" onBack={onBack} timing={FAST} />)

  it("says so, with the focus on the heading and no key, and leads to the list", async () => {
    const onBack = vi.fn()
    await open(createMockWorkflowClient(), onBack)
    await expect.element(page.getByRole("heading", { level: 1, name: "We can't find this workflow" })).toHaveFocus()
    await expect.element(page.getByText("There's no workflow at this address. The address may be wrong, or the workflow was discarded.")).toBeVisible()
    expect(button("Try again").elements()).toHaveLength(0)
    expect(everywhere()).not.toContain("no_such_key")
    expect(await axeViolations()).toEqual([])
    await button("Go to workflows").click()
    expect(onBack).toHaveBeenCalled()
  })

  it.each([new WorkflowError(500, "internal"), new TypeError("connection lost")])("keeps Could not load after %s", async (error) => {
    const client = createMockWorkflowClient()
    client.fail("draft", error)
    await open(client)
    await expect.element(page.getByRole("heading", { name: "We couldn't load this draft" })).toBeVisible()
    await expect.element(button("Try again")).toBeVisible()
  })
})

describe("invalid at a setting", () => {
  const found = async (set: Record<string, unknown>) => {
    const client = await withPeople({ step_2: { set } })
    client.checkDraft = async () => ({ problems: [{ step: "step_2", pointer: "/steps/step_2/set", code: "invalid" }], warnings: [], date_trigger: null, base_version: 4, current_version: 4, open_runs: [], open_runs_capped: false })
    await open(client)
    await button("Check and publish").click()
  }

  it("asks for an empty setting to be filled in", async () => {
    await found({})
    await expect.element(page.getByText('Fill in "Fields to set".')).toBeVisible()
  })

  it("keeps the general sentence for a filled one", async () => {
    await found({ priority: 1 })
    await expect.element(page.getByText("Something here isn't valid. Check it and try again.")).toBeVisible()
  })
})

describe("Try again after a lost publish", () => {
  it("stays unconfirmed on a 403: the first send may have gone through", async () => {
    const client = createMockWorkflowClient()
    let sends = 0
    client.publishDraft = async () => {
      if (++sends === 1) throw new TypeError("connection lost")
      throw new WorkflowError(403, "forbidden")
    }
    await renderState(fakeApi().api, <BuilderPage client={client} workflowKey={KEY} onBack={() => {}} timing={FAST} />)
    await button("Check and publish").click()
    await button("Publish version 5").click()
    await button("Try again").click()
    await expect.poll(() => sends).toBe(2)
    await expect.element(page.getByRole("heading", { name: "We couldn't confirm that version 5 was published" })).toBeVisible()
    await expect.element(button("Try again")).toBeEnabled()
    expect(page.getByText(/Nothing was published/).elements()).toHaveLength(0)
  })
})
