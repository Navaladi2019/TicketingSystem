// TICK-1880 (S87): the workflow list, the canvas and the outline, on the sample-data client.
import { describe, expect, it } from "vitest"
import { page, userEvent } from "vitest/browser"

import { BuilderPage } from "~/admin/workflows/BuilderPage"
import { createMockWorkflowClient, type MockWorkflowClient, type MockWorkflowOptions } from "./workflows-fake/mock"
import { readBody } from "~/admin/workflows/model"
import { WorkflowsPage } from "~/admin/workflows/WorkflowsPage"
import { axeViolations, fakeApi, renderState, tokenColour } from "./harness"

async function renderList(opts: MockWorkflowOptions = {}) {
  const client = createMockWorkflowClient(opts)
  const opened: string[] = []
  await renderState(fakeApi().api, <WorkflowsPage client={client} onOpen={(key) => opened.push(key)} />)
  await expect.element(page.getByRole("heading", { name: "Workflows" })).toBeVisible()
  return { client, opened }
}

async function renderBuilder(client: MockWorkflowClient, key: string, heading: string) {
  // A short pause before saving: these tests wait for the save, and the console's own pause has its own test.
  const screen = await renderState(fakeApi().api, <BuilderPage client={client} workflowKey={key} onBack={() => {}} timing={{ pause: 50, retries: [50] }} />)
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
const stepCount = (client: MockWorkflowClient, key: string) => {
  const saved = client.saved(key)
  return saved && readBody(saved.body).steps.length
}
const savedBody = async (client: MockWorkflowClient, steps: number) => {
  await expect.poll(() => stepCount(client, "new_starter_checklist")).toBe(steps)
  return client.saved("new_starter_checklist")!.body
}

// Condition, then "If yes": Update record and End; "If no": End.
const EXPECTED =
  '{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"request"},"start":"step_1","steps":[{"key":"step_1","type":"condition","op":"eq","then":"step_2","else":"step_4"},{"key":"step_2","type":"update_record","set":{},"next":"step_3"},{"key":"step_3","type":"end"},{"key":"step_4","type":"end"}]}'

describe("draft: workflow list", () => {
  it("lists each status, the failed runs and the last published version", async () => {
    await renderList()
    await expect.element(page.getByRole("row", { name: /Network incident escalation.*Incident created.*On.*Draft not published.*3.*Version 4, Dec 2/ })).toBeVisible()
    await expect.element(page.getByRole("row", { name: /Contract renewal reminder.*30 days before Contract end date.*Switched off/ })).toBeVisible()
    await expect.element(page.getByRole("row", { name: /New starter checklist.*Draft.*–.*Never/ })).toBeVisible()
    await expect.element(page.getByRole("row", { name: /Loan document check.*Not all counted/ })).toBeVisible()
    expect(document.querySelectorAll("[data-nava-draft]").length).toBe(0)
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
    const confirm = page.getByRole("button", { name: "Discard draft" })
    // Solid red, as every dialog that confirms a loss.
    await expect.poll(() => getComputedStyle(confirm.element()).backgroundColor).toBe(tokenColour("danger"))
    expect(await axeViolations()).toEqual([])
    await confirm.click()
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

  it("an auditor sees no draft and gets no way to change anything", async () => {
    const { client } = await renderList({ admin: false })
    await expect.element(page.getByRole("row", { name: /Purchase approval.*See runs/ })).toBeVisible()
    expect(page.getByRole("row", { name: /New starter checklist/ }).elements()).toHaveLength(0)
    expect(document.body.textContent).not.toContain("Draft not published")
    expect((await client.list()).some((row) => row.has_draft || !row.published)).toBe(false)
    expect(page.getByRole("button", { name: /New workflow|^Actions for/ }).elements()).toHaveLength(0)
    expect(await axe()).toEqual([])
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
    await expect.poll(() => stepCount(client, "network_incident_escalation")).toBe(5)
    await page.getByRole("button", { name: "Undo" }).first().click()
    await expect.poll(() => stepCount(client, "network_incident_escalation")).toBe(6)
  })

  it("the Undo of \"Step removed\" goes at the next change", async () => {
    await renderBuilder(createMockWorkflowClient(), "network_incident_escalation", "Network incident escalation")
    await page.getByRole("button", { name: /^Wait two days Timer/ }).click()
    await page.getByRole("button", { name: "Remove step" }).click()
    await page.getByRole("dialog").getByRole("button", { name: "Remove step" }).click()
    await expect.element(page.getByText("Step removed.", { exact: true })).toBeVisible()
    // At 100% the last step is below the view.
    ;(page.getByRole("button", { name: /^Escalated End/ }).element() as HTMLElement).click()
    await page.getByRole("textbox", { name: "Name" }).fill("Handed over")
    await expect.poll(() => page.getByText("Step removed.", { exact: true }).elements()).toHaveLength(0)
    expect(page.getByRole("button", { name: "Undo" }).elements()).toHaveLength(1)
  })

  it("Ctrl+Z, then redo, takes \"Step removed\" away too", async () => {
    await renderBuilder(createMockWorkflowClient(), "network_incident_escalation", "Network incident escalation")
    await page.getByRole("button", { name: /^Wait two days Timer/ }).click()
    await page.getByRole("button", { name: "Remove step" }).click()
    await page.getByRole("dialog").getByRole("button", { name: "Remove step" }).click()
    const message = () => page.getByText("Step removed.", { exact: true }).elements()
    await expect.poll(() => message().length).toBe(1)
    await userEvent.keyboard("{Control>}z{/Control}")
    await expect.poll(() => message().length).toBe(0)
    await userEvent.keyboard("{Control>}{Shift>}z{/Shift}{/Control}")
    await expect.poll(() => document.querySelectorAll('[data-step-key="step_3"]').length).toBe(0)
    expect(message()).toHaveLength(0)
  })

  it("saves the body as text, with long numbers as they were written", async () => {
    const client = createMockWorkflowClient()
    const draft = client.draft
    client.draft = async (key) => {
      const d = await draft(key)
      return { ...d, draft: { ...d.draft, body: d.draft.body.replace('"value":"network"', '"value":9007199254740993') } }
    }
    await renderBuilder(client, "network_incident_escalation", "Network incident escalation")
    await page.getByRole("button", { name: "Rename workflow" }).click()
    await page.getByRole("textbox", { name: "Workflow name" }).fill("Escalation")
    await userEvent.keyboard("{Enter}")
    await expect.poll(() => client.saved("network_incident_escalation")?.body).toContain('"value":9007199254740993,')
  })

  it("opens at 100% and moves only as far as the selected step needs", async () => {
    await renderBuilder(createMockWorkflowClient(), "sample_200_steps", "200 steps")
    const transform = () => document.querySelector<HTMLElement>(".react-flow__viewport")?.style.transform ?? ""
    await expect.poll(transform).toMatch(/scale\(1\)$/)
    const before = transform()
    // The start is in view: selecting it moves nothing.
    await page.getByRole("button", { name: /created Starts the workflow/ }).click()
    await expect.element(page.getByRole("heading", { level: 2 })).toBeVisible()
    expect(transform()).toBe(before)
  })

  it("a draft that does not load says so, with a way back", async () => {
    const client = createMockWorkflowClient()
    client.draft = () => Promise.reject(new Error("offline"))
    await renderState(fakeApi().api, <BuilderPage client={client} workflowKey="purchase_approval" onBack={() => {}} />)
    await expect.element(page.getByRole("heading", { name: "We couldn't load this draft" })).toBeVisible()
    await expect.element(page.getByText("Your saved changes are safe.", { exact: false })).toBeVisible()
    await expect.element(page.getByRole("button", { name: "Workflows" })).toBeVisible()
  })

  it("draws 200 steps and allows no more, with React Flow's attribution kept", async () => {
    await renderBuilder(createMockWorkflowClient(), "sample_200_steps", "200 steps")
    await expect.element(page.getByText("This workflow has 200 steps", { exact: false })).toBeVisible()
    await expect.poll(() => document.querySelectorAll(".react-flow__node").length).toBeGreaterThanOrEqual(201)
    await expect.element(page.getByRole("button", { name: "Add a step at the start" })).toBeDisabled()
    await expect.element(page.getByRole("link", { name: /React Flow/ })).toBeInTheDocument()
  })
})
