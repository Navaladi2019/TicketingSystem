// TICK-1903 (S87): check and publish, the draft's saving states and the refusals (412, 409, 422), on sample data.
import { describe, expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"

import { axeViolations, fakeApi, renderState } from "./harness"
import { BuilderPage } from "~/admin/workflows/BuilderPage"
import { WorkflowError, type CheckResult, type Problem } from "~/admin/workflows/client"
import { createMockWorkflowClient, type MockWorkflowClient } from "./workflows-fake/mock"
import { readBody, writeBody } from "~/admin/workflows/model"
import { WorkflowsPage } from "~/admin/workflows/WorkflowsPage"

const KEY = "network_incident_escalation"
const OMAR = { id: "u2", display_name: "Omar Haddad" }
const FAST = { pause: 50, retries: [200, 50] }

async function open(client: MockWorkflowClient = createMockWorkflowClient(), key = KEY, title = "Network incident escalation", timing: typeof FAST | undefined = FAST) {
  const published: number[] = []
  await renderState(fakeApi().api, <BuilderPage client={client} workflowKey={key} onBack={() => {}} onPublished={(v) => published.push(v)} {...(timing ? { timing } : {})} />)
  await expect.element(page.getByRole("heading", { name: title, level: 1 })).toBeVisible()
  return { client, published }
}
const text = (t: string | RegExp) => page.getByText(t)
const button = (name: string | RegExp) => page.getByRole("button", { name, exact: typeof name === "string" })
async function rename(name: string) {
  await button("Rename workflow").click()
  await page.getByRole("textbox", { name: "Workflow name" }).fill(name)
  await userEvent.keyboard("{Enter}")
}
const check = () => button("Check and publish").click()
const answer = (over: Partial<CheckResult>): CheckResult => ({ problems: [], warnings: [], date_trigger: null, base_version: 4, current_version: 4, open_runs: [], open_runs_capped: false, ...over })
const leaveWarns = () => !window.dispatchEvent(new Event("beforeunload", { cancelable: true }))
const axe = async () => {
  await page.getByRole("heading", { level: 1 }).hover()
  await new Promise((r) => setTimeout(r, 500))
  return axeViolations()
}

describe("draft: check", () => {
  it.each<[string, Problem, string]>([
    ["loop", { step: "step_4", pointer: "/steps/3/next", code: "loop" }, "This step leads back to Escalated, so the workflow would never end."],
    ["unreachable", { step: "step_4", pointer: "/steps/3", code: "unreachable" }, "No step leads here. Connect it or remove it."],
    ["missing_target", { step: "step_1", pointer: "/steps/0/else", code: "missing_target" }, 'Choose where "If no" goes.'],
    ["duration_out_of_range", { step: "step_3", pointer: "/steps/2/duration", code: "duration_out_of_range" }, "Choose a time between 1 second and 30 days."],
    ["duplicate_key", { step: "step_4", pointer: "/steps/6/key", code: "duplicate_key" }, "Another step uses the same key. Remove one of them."],
    ["required", { step: "step_1", pointer: "/steps/0/value", code: "required" }, 'Fill in "Value".'],
    ["unknown_field", { step: "step_2", pointer: "/steps/1/set/site", code: "unknown_field" }, 'The field "site" no longer exists. Choose another field.'],
    ["unknown_entity", { step: "step_1", pointer: "/trigger/entity", code: "unknown_entity" }, "This record type no longer exists. Create a new workflow for another record type."],
    ["entity_change", { step: "step_1", pointer: "/trigger/entity", code: "entity_change" }, "The record type can't change after the first publish. Create a new workflow instead."],
    ["entity_type_mismatch", { step: "step_1", pointer: "/steps/0/policy", code: "entity_type_mismatch" }, "This step tests an access policy of another record type. Remove the step."],
    ["date_field_required", { step: "step_1", pointer: "/trigger/field", code: "date_field_required" }, "This workflow can't start on the date field it names. You can't change the start here, so create a new workflow with another date field."],
    ["not_available", { step: "step_5", pointer: "/steps/4/result", code: "not_available" }, "This can't be published yet. Remove it and check again."],
    ["key", { step: "step_5", pointer: "/steps/4/key", code: "key" }, "This step's key isn't valid. Remove the step and add it again."],
    ["invalid", { step: "step_5", pointer: "/steps/4", code: "invalid" }, "Something here isn't valid. Check it and try again."],
  ])("shows %s at its step, and choosing it goes there", async (_, problem, sentence) => {
    const client = createMockWorkflowClient()
    client.checkDraft = async () => answer({ problems: [problem] })
    await open(client)
    await check()
    await expect.element(page.getByRole("heading", { name: "Fix 1 problem before you publish" })).toHaveFocus()
    await expect.element(text(sentence)).toBeVisible()
    await expect.element(button("Publish version 5")).toBeDisabled()
    await page.getByRole("button", { name: /^Go to step: / }).click()
    await expect.element(page.getByRole("heading", { level: 1, name: "Network incident escalation" })).toBeVisible()
    await expect.poll(() => document.activeElement?.getAttribute("data-step-key")).toBe(problem.step)
    // The step is marked, in words.
    await expect.element(page.getByRole("button", { name: new RegExp(`${sentence.replace(/[.?"']/g, ".")}`) })).toBeInTheDocument()
  })

  it("shows what a ready draft does, with the open runs, and publishes it", async () => {
    const { published } = await open()
    await check()
    await expect.element(page.getByRole("heading", { name: "No problems found" })).toHaveFocus()
    await expect.element(text("Version 5 starts for new incident records as soon as you publish.")).toBeVisible()
    await expect.element(text("16 open")).toBeVisible()
    expect(await axe()).toEqual([])
    await button("Publish version 5").click()
    await expect.poll(() => published).toEqual([5])
  })

  it("has no accessibility violations on problems", async () => {
    const client = createMockWorkflowClient()
    client.checkDraft = async () => answer({ problems: [{ step: null, pointer: "/start", code: "missing_target" }] })
    await open(client)
    await check()
    await expect.element(text("Choose the first step.")).toBeVisible()
    expect(await axe()).toEqual([])
  })

  it("warns that some people won't see the result, and still publishes", async () => {
    const client = createMockWorkflowClient()
    client.checkDraft = async () => answer({ warnings: [{ step: "step_5", pointer: "/steps/4/result", code: "result_hidden_for_some" }] })
    await open(client)
    await check()
    await expect.element(text("Some people who can open this record won't see the result.")).toBeVisible()
    await expect.element(button("Go to step: Escalated")).toBeVisible()
    await expect.element(button("Publish version 5")).toBeEnabled()
  })

  it("asks about records already due, and sends the choice", async () => {
    const client = createMockWorkflowClient()
    const publish = vi.spyOn(client, "publishDraft")
    // Switched on, with a draft that starts on another day than the live version: only then does the choice count.
    const key = "contract_renewal_reminder"
    await client.setEnabled(key, true)
    client.touch(key, { id: "u2", display_name: "Sam" })
    const { draft, etag } = await client.draft(key)
    const body = readBody(draft.body)
    await client.saveDraft(key, { ...draft, base_version: 1, body: writeBody({ ...body, trigger: { ...body.trigger, offset: "-P7D" } }) }, etag)
    await open(client, key, "Contract renewal reminder")
    await check()
    await expect.element(page.getByRole("radio", { name: "Start only for records that become due after you publish" })).toBeChecked()
    await page.getByRole("radio", { name: "Also start for the 12 records already due" }).click()
    await button("Publish version 2").click()
    await expect.poll(() => publish.mock.calls[0]?.[1].include_already_due).toBe(true)
  })

  it("says when the check did not finish, and checks again", async () => {
    const { client } = await open()
    client.fail("checkDraft", new Error("offline"))
    await check()
    await expect.element(page.getByRole("heading", { name: "We couldn't check the draft" })).toBeVisible()
    await button("Check again").click()
    await expect.element(page.getByRole("heading", { name: "No problems found" })).toBeVisible()
  })

  it("tries an unanswered publish again with the same key", async () => {
    const client = createMockWorkflowClient()
    const publish = vi.spyOn(client, "publishDraft")
    const { published } = await open(client)
    await check()
    client.fail("publishDraft", new Error("offline"))
    await button("Publish version 5").click()
    await expect.element(page.getByRole("heading", { name: "We couldn't confirm that version 5 was published" })).toBeVisible()
    await button("Try again").click()
    await expect.poll(() => published).toEqual([5])
    expect(publish.mock.calls[1]![1].idempotencyKey).toBe(publish.mock.calls[0]![1].idempotencyKey)
  })

  it("409: keeps the draft, says who published, and can then publish over it", async () => {
    const { client, published } = await open()
    await check()
    client.publishElsewhere(KEY, OMAR)
    await button("Publish version 5").click()
    await expect.element(page.getByRole("heading", { name: "Omar Haddad published version 5 while you were editing" })).toBeVisible()
    await expect.element(text("Nothing was published. Your draft is safe. If you publish it now, it replaces version 5.")).toBeVisible()
    expect(button(/View version/).elements()).toHaveLength(0)
    expect((await client.draft(KEY)).etag).not.toBeNull()
    expect(published).toEqual([])
    expect(await axe()).toEqual([])
    await button("Check again").click()
    await button("Publish version 6").click()
    await expect.poll(() => published).toEqual([6])
  })

  it("422 on publish shows the problems", async () => {
    const { client } = await open()
    await check()
    client.fail("publishDraft", new WorkflowError(422, "validation_failed", { problems: [{ step: "step_4", pointer: "/steps/3", code: "unreachable" }] }))
    await button("Publish version 5").click()
    await expect.element(page.getByRole("heading", { name: "Fix 1 problem before you publish" })).toBeVisible()
  })

  it("412 on publish goes back to the draft and says who changed it", async () => {
    const { client } = await open()
    await check()
    client.touch(KEY, OMAR)
    await button("Publish version 5").click()
    await expect.element(text(/^Omar Haddad changed this draft at /)).toBeVisible()
  })
})

describe("draft: saving", () => {
  it("saves once typing pauses, and warns before leaving until then", async () => {
    const client = createMockWorkflowClient()
    const save = vi.spyOn(client, "saveDraft")
    // The console's own pause, of about a second.
    await renderState(fakeApi().api, <BuilderPage client={client} workflowKey={KEY} onBack={() => {}} />)
    await expect.element(page.getByRole("heading", { level: 1 })).toBeVisible()
    expect(leaveWarns()).toBe(false)
    await page.getByRole("button", { name: /^Wait two days Timer/ }).click()
    await page.getByRole("textbox", { name: "Name" }).fill("")
    await userEvent.keyboard("Wait")
    await expect.element(text("Saving")).toBeVisible()
    expect(leaveWarns()).toBe(true)
    await expect.element(text(/^Saved /), { timeout: 5000 }).toBeVisible()
    expect(save.mock.calls.length).toBe(1)
    expect(leaveWarns()).toBe(false)
  })

  it("retries, then stops and offers Try again", async () => {
    const { client } = await open()
    client.fail("saveDraft", new Error("offline"), 3)
    await rename("Escalation")
    await expect.element(text("Not saved. Trying again.")).toBeVisible()
    await expect.element(text("Your last change isn't saved")).toBeVisible()
    await button("Try again").click()
    await expect.element(text(/^Saved /)).toBeVisible()
    expect(client.saved(KEY)!.name).toBe("Escalation")
  })

  it("says the last change isn't saved, not that the draft is safe, when the save before the check fails", async () => {
    const { client } = await open()
    client.fail("saveDraft", new Error("offline"), 9)
    await rename("Mine")
    await check()
    await expect.element(page.getByRole("heading", { name: "Your last change isn't saved" })).toBeVisible()
    await expect.element(text("Keep this page open and try again.")).toBeVisible()
    await expect.element(button("Check again")).toBeVisible()
    expect(text(/Your draft is safe/).elements()).toHaveLength(0)
  })

  it.each(["Back to the draft", "Network incident escalation"])("marks the problem steps after “%s”", async (name) => {
    const client = createMockWorkflowClient()
    client.checkDraft = async () => answer({ problems: [{ step: "step_4", pointer: "/steps/3", code: "unreachable" }] })
    await open(client)
    await check()
    await button(name).click()
    await expect.element(page.getByRole("button", { name: /^Escalate to the duty manager Update record No step leads here/ })).toBeInTheDocument()
  })

  it("412 keeps the change on screen, overwrites nothing, and loads their draft when asked", async () => {
    const { client } = await open()
    client.touch(KEY, OMAR)
    await rename("Mine")
    await expect.element(text(/^Omar Haddad changed this draft at \d\d:\d\d/)).toBeVisible()
    await expect.element(page.getByRole("heading", { level: 1, name: "Mine" })).toBeVisible()
    await expect.element(button("Check and publish")).toBeDisabled()
    expect(client.saved(KEY)).toBeUndefined()
    expect(leaveWarns()).toBe(true)
    await button("Load their draft").click()
    await expect.element(page.getByRole("heading", { level: 1, name: "Network incident escalation" })).toBeVisible()
    await expect.element(button("Check and publish")).toBeEnabled()
  })

  it("creates the draft of a published workflow that has none before checking it", async () => {
    const client = createMockWorkflowClient()
    await open(client, "purchase_approval", "Purchase approval")
    await check()
    await expect.element(page.getByRole("heading", { name: "No problems found" })).toBeVisible()
    expect(client.saved("purchase_approval")).toBeDefined()
  })

  it("the list says which version was published, for eight seconds", async () => {
    await renderState(fakeApi().api, <WorkflowsPage client={createMockWorkflowClient()} onOpen={() => {}} published={5} />)
    await expect.element(text("Version 5 published.")).toBeVisible()
    await expect.element(text("Version 5 published."), { timeout: 12000 }).not.toBeInTheDocument()
  })
})

describe("draft: the draft while it is being checked", () => {
  it("is not changed by Ctrl+Z", async () => {
    const { client } = await open()
    await rename("Escalation")
    await check()
    await expect.element(page.getByRole("heading", { name: "No problems found" })).toBeVisible()
    await userEvent.keyboard("{Control>}z{/Control}")
    await button("Back to the draft").click()
    await expect.element(page.getByRole("heading", { level: 1, name: "Escalation" })).toBeVisible()
    expect(client.saved(KEY)!.name).toBe("Escalation")
  })

  it("keeps the newer version as its base through Undo", async () => {
    const { client } = await open()
    await rename("Escalation")
    await check()
    client.publishElsewhere(KEY, OMAR)
    await button("Publish version 5").click()
    await button("Check again").click()
    await button("Back to the draft").click()
    await button("Undo").click()
    await expect.element(page.getByRole("heading", { level: 1, name: "Network incident escalation" })).toBeVisible()
    await expect.element(text("Based on version 5")).toBeVisible()
  })
})
