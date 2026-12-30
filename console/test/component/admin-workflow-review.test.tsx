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

  it("shows once a row has a number", async () => {
    await list(createMockWorkflowClient())
    await expect.element(column()).toBeVisible()
  })

  it("is hidden while no row has one", async () => {
    const client = createMockWorkflowClient()
    const rows = client.list
    client.list = async () => (await rows()).map((r) => ({ ...r, failed_runs: null }))
    await list(client)
    expect(column().elements()).toHaveLength(0)
    expect(page.getByRole("row").nth(1).getByRole("cell").elements()).toHaveLength(5)
  })
})
