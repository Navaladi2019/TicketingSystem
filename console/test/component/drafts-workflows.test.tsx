// TICK-1880 (S87): the workflow list, the canvas and the outline, on the sample-data client.
import { describe, expect, it } from "vitest"
import { page, userEvent } from "vitest/browser"

import { BuilderPage } from "~/drafts/workflows/BuilderPage"
import { createMockWorkflowClient, type MockWorkflowClient, type MockWorkflowOptions } from "~/drafts/workflows/mock"
import { writeBody } from "~/drafts/workflows/model"
import { WorkflowsPage } from "~/drafts/workflows/WorkflowsPage"
import { axeViolations, fakeApi, renderState } from "./harness"

async function renderList(opts: MockWorkflowOptions = {}) {
  const client = createMockWorkflowClient(opts)
  const opened: string[] = []
  await renderState(fakeApi().api, <WorkflowsPage client={client} onOpen={(key) => opened.push(key)} />)
  await expect.element(page.getByRole("heading", { name: "Workflows" })).toBeVisible()
  return { client, opened }
}

async function renderBuilder(client: MockWorkflowClient, key: string, heading: string) {
  const screen = await renderState(fakeApi().api, <BuilderPage client={client} workflowKey={key} onBack={() => {}} />)
  await expect.element(page.getByRole("heading", { name: heading, level: 1 })).toBeVisible()
  return screen
}

// The pointer leaves the buttons and transitions finish before axe measures contrast.
const axe = async () => {
  await page.getByRole("heading", { level: 1 }).hover()
  await new Promise((r) => setTimeout(r, 500))
  return axeViolations()
}

const item = (name: RegExp) => page.getByRole("menuitem", { name })
// A pointer user pans to reach a "+" outside the view; here it is pressed where it is.
const tap = async (name: string) => {
  const plus = page.getByRole("button", { name, exact: true })
  await expect.element(plus).toBeInTheDocument()
  ;(plus.element() as HTMLElement).click()
}
const starter = async () => {
  const client = createMockWorkflowClient()
  await renderBuilder(client, "new_starter_checklist", "New starter checklist")
  return client
}
const savedBody = async (client: MockWorkflowClient, steps: number) => {
  await expect.poll(() => client.saved("new_starter_checklist")?.body.steps.length).toBe(steps)
  return writeBody(client.saved("new_starter_checklist")!.body)
}

// Condition, then "If yes": Update record and End; "If no": End.
const EXPECTED =
  '{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"request"},"start":"step_1","steps":[{"key":"step_1","type":"condition","then":"step_2","else":"step_4"},{"key":"step_2","type":"update_record","set":{},"next":"step_3"},{"key":"step_3","type":"end"},{"key":"step_4","type":"end"}]}'

describe("draft: workflow list", () => {
  it("lists each status, the failed runs and the last published version", async () => {
    await renderList()
    await expect.element(page.getByRole("row", { name: /Network incident escalation.*Incident created.*On.*Draft not published.*3.*Version 4, Dec 2/ })).toBeVisible()
    await expect.element(page.getByRole("row", { name: /Contract renewal reminder.*Contract end date is due.*Switched off/ })).toBeVisible()
    await expect.element(page.getByRole("row", { name: /New starter checklist.*Draft.*–.*Never/ })).toBeVisible()
    await expect.element(page.getByRole("row", { name: /Loan document check.*Not all counted/ })).toBeVisible()
    expect(document.querySelectorAll("[data-nava-draft]").length).toBe(1)
    expect(await axe()).toEqual([])
  })

  it("switching off asks first, with Cancel focused", async () => {
    await renderList()
    await page.getByRole("button", { name: "Actions for Purchase approval" }).click()
    await item(/Switch off/).click()
    await expect.element(page.getByRole("button", { name: "Cancel" })).toHaveFocus()
    await page.getByRole("button", { name: "Switch off" }).click()
    await expect.element(page.getByRole("row", { name: /Purchase approval.*Switched off/ })).toBeVisible()
  })

  it("discarding a draft keeps the published version", async () => {
    await renderList()
    await page.getByRole("button", { name: "Actions for Network incident escalation" }).click()
    await item(/Discard draft/).click()
    await expect.element(page.getByText("Version 4 keeps running.", { exact: false })).toBeVisible()
    await page.getByRole("button", { name: "Discard draft" }).click()
    await expect.poll(() => document.body.textContent).not.toContain("Draft not published")
  })

  it("a new workflow opens its draft", async () => {
    const { opened } = await renderList({ empty: true })
    await expect.element(page.getByText("No workflows yet")).toBeVisible()
    await page.getByRole("button", { name: "New workflow" }).click()
    await page.getByRole("textbox", { name: "Name" }).fill("Laptop return")
    await page.getByRole("button", { name: "Create draft" }).click()
    await expect.poll(() => opened).toEqual(["laptop_return"])
  })

  it("an auditor gets no way to change anything", async () => {
    await renderList({ admin: false })
    await expect.element(page.getByRole("row", { name: /Purchase approval/ })).toBeVisible()
    expect(page.getByRole("button", { name: "New workflow" }).elements()).toHaveLength(0)
    await page.getByRole("button", { name: "Actions for Purchase approval" }).click()
    await expect.element(item(/See runs/)).toBeVisible()
    expect(page.getByRole("menuitem", { name: /Edit draft|Switch off/ }).elements()).toHaveLength(0)
  })

  it("below 1024px no control opens the builder", async () => {
    await page.viewport(900, 800)
    try {
      await renderList()
      await expect.element(page.getByRole("row", { name: /Purchase approval/ })).toBeVisible()
      expect(page.getByRole("button", { name: /New workflow|Purchase approval$/ }).elements().filter((e) => !e.getAttribute("aria-label"))).toHaveLength(0)
    } finally {
      await page.viewport(1280, 800)
    }
  })
})

describe("draft: workflow builder", () => {
  it("builds a workflow on the canvas", async () => {
    const client = await starter()
    await tap("Add a step at the start")
    await item(/^Condition/).click()
    await tap("Add a step: step_1, If yes")
    await item(/^Update record/).click()
    await tap("Add a step: step_2, Next")
    await item(/^End/).click()
    await tap("Add a step: step_1, If no")
    await item(/^End/).click()
    expect(await savedBody(client, 4)).toBe(EXPECTED)
    expect(await axe()).toEqual([])
  })

  it("builds the same workflow by keyboard alone, in the outline", async () => {
    const client = await starter()
    const press = async (target: ReturnType<typeof page.getByRole>) => {
      await expect.element(target).toBeVisible()
      ;(target.element() as HTMLElement).focus()
      await userEvent.keyboard("{Enter}")
    }
    // Chooses from an open menu with the arrow keys.
    const choose = async (name: RegExp) => {
      await expect.element(item(name)).toBeVisible()
      await expect.poll(() => document.activeElement?.getAttribute("role")).toBe("menuitem")
      for (let i = 0; i < 10 && document.activeElement !== item(name).element(); i++) await userEvent.keyboard("{ArrowDown}")
      await userEvent.keyboard("{Enter}")
    }
    ;(page.getByRole("radio", { name: "Canvas" }).element() as HTMLElement).focus()
    await userEvent.keyboard("{ArrowRight}")
    await press(page.getByRole("button", { name: /Add the first step/ }))
    await choose(/^Condition/)
    await expect.element(page.getByRole("textbox", { name: "Name" })).toHaveFocus()
    await press(page.getByRole("button", { name: /^Add step here\. Add a step: step_1, If yes/ }))
    await choose(/^Update record/)
    await expect.poll(() => document.activeElement?.getAttribute("data-step-name")).toBe("step_2")
    await press(page.getByRole("button", { name: "Actions for step_2" }))
    await choose(/Add step after this/)
    await choose(/^End/)
    await expect.poll(() => document.activeElement?.getAttribute("data-step-name")).toBe("step_3")
    await press(page.getByRole("button", { name: /^Add step here\. Add a step: step_1, If no/ }))
    await choose(/^End/)
    expect(await savedBody(client, 4)).toBe(EXPECTED)
    expect(await axe()).toEqual([])
  })

  it("Go to offers no step that would make a loop, and another path shows as a link", async () => {
    const client = createMockWorkflowClient()
    await renderBuilder(client, "network_incident_escalation", "Network incident escalation")
    await page.getByText("Outline", { exact: true }).click()
    await page.getByRole("button", { name: /^Wait two days Timer/ }).click()
    const goTo = page.getByRole("combobox", { name: "When the time is up, go to" })
    const offered = [...goTo.element().querySelectorAll("option")].map((o) => o.textContent)
    expect(offered).toEqual(["No step", "Escalate to the duty manager", "Escalated", "No escalation needed"])
    await goTo.selectOptions("step_6")
    await expect.element(page.getByRole("button", { name: "Continues at: No escalation needed" })).toBeVisible()
    await expect.element(page.getByRole("heading", { name: "Not connected to the start" })).toBeVisible()
  })

  it("removing asks where the paths go, and Undo brings the step back", async () => {
    const client = createMockWorkflowClient()
    await renderBuilder(client, "network_incident_escalation", "Network incident escalation")
    await page.getByRole("button", { name: /^Wait two days Timer/ }).click()
    await page.getByRole("button", { name: "Remove step" }).click()
    await expect.element(page.getByText("One step leads here: Assign to the network team.", { exact: false })).toBeVisible()
    await expect.element(page.getByRole("button", { name: "Cancel" })).toHaveFocus()
    await page.getByRole("dialog").getByRole("button", { name: "Remove step" }).click()
    await expect.poll(() => client.saved("network_incident_escalation")?.body.steps.length).toBe(5)
    await page.getByRole("button", { name: "Undo" }).first().click()
    await expect.poll(() => client.saved("network_incident_escalation")?.body.steps.length).toBe(6)
  })

  it("draws 200 steps and allows no more, with React Flow's attribution kept", async () => {
    await renderBuilder(createMockWorkflowClient(), "sample_200_steps", "200 steps")
    await expect.element(page.getByText("This workflow has 200 steps", { exact: false })).toBeVisible()
    await expect.poll(() => document.querySelectorAll(".react-flow__node").length).toBeGreaterThanOrEqual(201)
    await expect.element(page.getByRole("button", { name: "Add a step at the start" })).toBeDisabled()
    await expect.element(page.getByRole("link", { name: /React Flow/ })).toBeInTheDocument()
  })
})
