// TICK-1903 (S87), PR 2: a refused secret and a change too large, the two refused saves, and where focus goes after a
// save that was lost gets through.
import { describe, expect, it } from "vitest"
import { page, userEvent } from "vitest/browser"

import { axeViolations, fakeApi, renderState } from "./harness"
import { BuilderPage } from "~/admin/workflows/BuilderPage"
import { WorkflowError, type WorkflowClient } from "~/admin/workflows/client"
import { readBody, writeBody } from "~/admin/workflows/model"
import { createMockWorkflowClient, type MockWorkflowClient } from "./workflows-fake/mock"
import { WorkflowsPage } from "~/admin/workflows/WorkflowsPage"

const KEY = "network_incident_escalation"
const SECRET = "hunter2-SECRET"
const FAST = { pause: 50, retries: [50] }
const text = (t: string | RegExp) => page.getByText(t)
const button = (name: string | RegExp) => page.getByRole("button", { name, exact: typeof name === "string" })
const title = (name: string) => page.getByRole("heading", { level: 1, name })

async function open(client: MockWorkflowClient = createMockWorkflowClient(), name = "Network incident escalation") {
  await renderState(fakeApi().api, <BuilderPage client={client} workflowKey={KEY} onBack={() => {}} timing={FAST} />)
  await expect.element(title(name)).toBeVisible()
  return client
}
async function rename(name: string) {
  await button("Rename workflow").click()
  await page.getByRole("textbox", { name: "Workflow name" }).fill(name)
  await userEvent.keyboard("{Enter}")
}
const check = () => button("Check and publish").click()
const refusal = (code: string, pointer?: string) => new WorkflowError(422, code, pointer === undefined ? {} : { pointer })

/** The sample client with the secret as the workflow's name, the second step's name and a result's name. */
async function withSecretNames() {
  const client = createMockWorkflowClient()
  const { draft, etag } = await client.draft(KEY)
  const body = readBody(draft.body)
  body.steps = body.steps.map((s) => (s.key === "step_5" ? { ...s, result: "done" } : s))
  await client.saveDraft(KEY, { ...draft, body: writeBody(body), name: SECRET, labels: { ...draft.labels, step_2: SECRET }, result_labels: { done: SECRET } }, etag)
  return client
}
/** Everything the page says, its accessible names included. */
const everything = () => [document.body.textContent, ...[...document.querySelectorAll("[aria-label]")].map((e) => e.getAttribute("aria-label")), ...[...document.querySelectorAll("input")].map((e) => e.value)].join(" ")

const SECRET_HEADING = "Remove a value that looks like a secret"
const LARGE_HEADING = "This change is too large to publish"

describe("draft: a refused check or publish", () => {
  it.each<[string, string, "checkDraft" | "publishDraft"]>([
    ["config_secret_in_content", SECRET_HEADING, "checkDraft"],
    ["config_secret_in_content", SECRET_HEADING, "publishDraft"],
    ["change_too_large", LARGE_HEADING, "checkDraft"],
    ["change_too_large", LARGE_HEADING, "publishDraft"],
  ])("%s shows its own state on %s", async (code, heading, method) => {
    const client = createMockWorkflowClient()
    client.fail(method, refusal(code, code === "change_too_large" ? undefined : "/steps/1/set/assignment_group"))
    await open(client)
    await check()
    if (method === "publishDraft") await button("Publish version 5").click()
    await expect.element(page.getByRole("heading", { name: heading })).toHaveFocus()
    await expect.element(button("Publish version 5")).toBeDisabled()
    await expect.element(button("Back to the draft")).toBeVisible()
    expect(text("No problems found").elements()).toHaveLength(0)
    expect(text("We couldn't check the draft").elements()).toHaveLength(0)
    if (code === "change_too_large") expect(button(/^Go to/).elements()).toHaveLength(0)
    expect(await axeViolations()).toEqual([])
  })

  it.each<[string, string, string, string | null]>([
    ["/steps/1/set/assignment_group", "Assign to the network team", 'Change the value of "Assignment team".', "Go to step: Assign to the network team"],
    ["/steps/1/set/nowhere", "Assign to the network team", "One of this step's settings holds the value. Change it.", "Go to step: Assign to the network team"],
    ["/trigger/when/value", "The workflow's start", "The value was added through the API, so you can't remove it here. Save the draft through the API without it, or discard the draft.", null],
    ["/name", "The workflow's name", "Choose another name.", "Go to name: The workflow's name"],
    ["/labels/step_2", "A step's name", "Choose another name for this step.", "Go to step: A step's name"],
    ["/result_labels/done", "A result's name", "Choose another name for this result.", "Go to step: A result's name"],
    ["/layout/nodes/0", "The workflow's layout", "The value was added through the API, so you can't remove it here. Save the draft through the API without it, or discard the draft.", null],
  ])("says where the value at %s is", async (pointer, row, sentence, link) => {
    const client = createMockWorkflowClient()
    if (pointer.startsWith("/result_labels")) {
      const { draft, etag } = await client.draft(KEY)
      const body = readBody(draft.body)
      body.steps = body.steps.map((s) => (s.key === "step_5" ? { ...s, result: "done" } : s))
      await client.saveDraft(KEY, { ...draft, body: writeBody(body) }, etag)
    }
    client.checkDraft = async () => Promise.reject(refusal("config_secret_in_content", pointer))
    await open(client)
    await check()
    await expect.element(page.getByText(row, { exact: true })).toBeVisible()
    await expect.element(text(sentence)).toBeVisible()
    if (link) await expect.element(button(link)).toBeVisible()
    else expect(button(/^Go to/).elements()).toHaveLength(0)
    expect(document.body.textContent).not.toContain(pointer)
  })

  it.each(["/name", "/labels/step_2", "/result_labels/done"])("never shows the value at %s", async (pointer) => {
    const client = await withSecretNames()
    client.checkDraft = async () => Promise.reject(refusal("config_secret_in_content", pointer))
    await open(client, SECRET)
    await check()
    await expect.element(page.getByRole("heading", { name: SECRET_HEADING })).toBeVisible()
    if (pointer === "/name") {
      await expect.element(text("Draft based on version 4")).toBeVisible()
      await expect.element(text("This workflow")).toBeVisible()
      expect(everything()).not.toContain(SECRET)
    } else {
      // The workflow's own name is another place, so it stays where it always is.
      expect(everything().split(SECRET).length - 1).toBe(2)
    }
  })

  it("opens the second step for /steps/1, marked with the row's words", async () => {
    const client = createMockWorkflowClient()
    client.checkDraft = async () => Promise.reject(refusal("config_secret_in_content", "/steps/1/set/assignment_group"))
    await open(client)
    await check()
    await button("Go to step: Assign to the network team").click()
    await expect.poll(() => document.activeElement?.getAttribute("data-step-key")).toBe("step_2")
    await expect.element(page.getByRole("button", { name: /Change the value of .Assignment team./ })).toBeInTheDocument()
  })

  it("marks the step on Back to the draft too", async () => {
    const client = createMockWorkflowClient()
    client.checkDraft = async () => Promise.reject(refusal("config_secret_in_content", "/steps/1/set/assignment_group"))
    await open(client)
    await check()
    await button("Back to the draft").click()
    await expect.element(page.getByRole("button", { name: /Change the value of .Assignment team./ })).toBeInTheDocument()
  })

  it("Go to name opens the name field with the focus in it", async () => {
    const client = createMockWorkflowClient()
    client.checkDraft = async () => Promise.reject(refusal("config_secret_in_content", "/name"))
    await open(client)
    await check()
    await button("Go to name: The workflow's name").click()
    await expect.element(page.getByRole("textbox", { name: "Workflow name" })).toHaveFocus()
  })
})

describe("draft: a refused save", () => {
  const TOO_MANY = "Your organisation already has 500 drafts. Discard one you don't need, then try again."
  const TOO_LARGE = "This draft is too large to save. Remove some steps or shorten long values."

  it.each([
    ["too_many_drafts", TOO_MANY],
    ["draft_too_large", TOO_LARGE],
  ])("%s says so at once, without retries", async (code, sentence) => {
    const client = createMockWorkflowClient()
    let calls = 0
    const real = client.saveDraft
    client.saveDraft = async () => {
      calls++
      throw refusal(code)
    }
    await open(client)
    await rename("Mine")
    await expect.element(text(sentence)).toBeVisible()
    await new Promise((r) => setTimeout(r, 400))
    expect(calls).toBe(1)
    expect(text("Not saved. Trying again.").elements()).toHaveLength(0)
    await expect.element(button("Check and publish")).toBeDisabled()
    if (code === "too_many_drafts") await expect.element(page.getByRole("link", { name: "Open workflows in a new tab" })).toBeVisible()
    else expect(button("Try again").elements()).toHaveLength(0)
    expect(await axeViolations()).toEqual([])
    // The next change is sent as usual, and clears the notice once it is saved.
    client.saveDraft = real
    await rename("Smaller")
    await expect.element(text(/^Saved /)).toBeVisible()
    expect(text(sentence).elements()).toHaveLength(0)
  })

  it("says the draft limit in the New workflow dialog too", async () => {
    const client = createMockWorkflowClient()
    client.fail("createDraft", refusal("too_many_drafts"))
    await renderState(fakeApi().api, <WorkflowsPage client={client} onOpen={() => {}} />)
    await button("New workflow").click()
    await page.getByRole("textbox", { name: "Name" }).fill("One more")
    await button("Create draft").click()
    await expect.element(text(TOO_MANY)).toBeVisible()
  })

  it("moves the focus to the workflow's name after Try again succeeds", async () => {
    const client = createMockWorkflowClient()
    client.fail("saveDraft", new Error("offline"), 2)
    await open(client)
    await rename("Mine")
    await button("Try again").click()
    await expect.element(title("Mine")).toHaveFocus()
  })

  it("moves the focus to the workflow's name after Keep as a new draft has saved", async () => {
    const client = createMockWorkflowClient()
    await open(client)
    await client.discardDraft(KEY)
    await rename("Mine")
    await button("Keep as a new draft").click()
    await expect.element(title("Mine")).toHaveFocus()
  })
})
