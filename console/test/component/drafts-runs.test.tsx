// TICK-1947 (S89): the Workflows card and the run page with Stop run, on the sample-data client.
import * as React from "react"
import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from "@tanstack/react-router"
import { describe, expect, it } from "vitest"
import { page, userEvent } from "vitest/browser"

import { RunError, type Run, type RunClient } from "~/drafts/runs/client"
import { CARD_SAMPLES, createMockRunClient, sampleRuns, type MockRunClient } from "~/drafts/runs/mock"
import { FAILURE_CODES } from "~/drafts/runs/parts"
import { RunPage } from "~/drafts/runs/RunPage"
import { RunsCard } from "~/drafts/runs/RunsCard"
import en from "~/drafts/runs/en.json"
import { axeViolations, fakeApi, renderState, tokenColour } from "./harness"

/** The screens link to other pages, so they need a router around them. */
function render(ui: React.ReactElement) {
  const router = createRouter({ routeTree: createRootRoute({ component: () => ui }), history: createMemoryHistory() })
  return renderState(fakeApi().api, <RouterProvider router={router as never} />)
}
const card = (client: RunClient) => render(<RunsCard client={client} entity="incident" id="r-412" runPath={(id) => `/drafts/runs/${id}`} />)
const cardWith = (list: Run[]) => card(createMockRunClient({ list }))
const region = () => page.getByRole("region", { name: "Workflows" })
const body = () => document.body.textContent ?? ""

async function open(id: string, client: MockRunClient = createMockRunClient()) {
  const screen = await render(<RunPage client={client} runId={id} />)
  await expect.element(page.getByRole("heading", { level: 1 })).toBeVisible()
  return { client, screen }
}
const stopButton = () => page.getByRole("button", { name: "Stop run" })
const inDialog = (name: string) => page.getByRole("dialog").getByRole("button", { name })
const steps = () => [...document.querySelectorAll("ol:not(nav ol) > li")].map((li) => li.textContent)

const axe = async () => {
  await new Promise((r) => setTimeout(r, 300))
  return axeViolations()
}

describe("draft: Workflows card", () => {
  it.each([
    ["running", "Network incident escalationRunning"],
    ["waiting", "Network incident escalationWaiting"],
    ["finished", "Purchase approvalFinished"],
    ["result", "Purchase approvalFinished: Approved"],
    ["failedStaff", "Network incident escalationFailedA tenant admin can see why."],
    ["failedAdmin", "Network incident escalationFailedView run"],
    ["stopped", "Network incident escalationStopped"],
    ["unknown", "Network incident escalationStatus unknown"],
    ["attention", "Network incident escalationNeeds attentionView run"],
    ["ended", "Network incident escalationEndedResult not recorded"],
    ["long", "Quarterly access review for contractors and partner accountsRunning"],
  ] as const)("%s", async (name, text) => {
    await cardWith(CARD_SAMPLES[name])
    await expect.poll(() => region().element().querySelector("li")?.textContent).toBe(text)
    expect(await axeViolations()).toEqual([])
  })

  it("empty", async () => {
    await cardWith([])
    await expect.element(page.getByText("No workflow runs in the last 30 days")).toBeVisible()
  })

  it("lists every page, newest first, with a link that names its workflow", async () => {
    await card(createMockRunClient({ list: CARD_SAMPLES.several, pageSize: 1 }))
    await expect.poll(() => region().element().querySelectorAll("li").length).toBe(2)
    await expect.element(page.getByRole("link", { name: "View run: Network incident escalation" })).toHaveAttribute("href", "/drafts/runs/running")
    await expect.element(page.getByRole("link", { name: "View run: Purchase approval" })).toBeVisible()
    // Tab stops only on the links, in order.
    await userEvent.tab()
    await expect.element(page.getByRole("link", { name: "View run: Network incident escalation" })).toHaveFocus()
    await userEvent.tab()
    await expect.element(page.getByRole("link", { name: "View run: Purchase approval" })).toHaveFocus()
  })

  it("shows the key without a name, and the result's key without a label", async () => {
    await cardWith([{ id: "x", workflow: { key: "purchase_approval", name: null }, state: "finished", result: { key: "approved", label: null }, can_open: false }])
    await expect.element(page.getByText("purchase_approval")).toBeVisible()
    await expect.element(page.getByText("Finished: approved")).toBeVisible()
  })

  it("could not load offers Try again", async () => {
    const client = createMockRunClient({ list: CARD_SAMPLES.running })
    client.fail("listRuns", new Error("no answer"))
    await card(client)
    await expect.element(page.getByText("We couldn't load the workflows.")).toBeVisible()
    await page.getByRole("button", { name: "Try again" }).click()
    await expect.element(page.getByText("Running")).toBeVisible()
  })

  it.each([403, 404])("has no card at all on %s (the requester)", async (status) => {
    const client = createMockRunClient()
    let asked = false
    await card({ ...client, listRuns: async () => ((asked = true), Promise.reject(new RunError(status, "refused"))) })
    await expect.poll(() => asked).toBe(true)
    await expect.poll(() => document.querySelector("section")).toBe(null)
    expect(body()).not.toContain("Workflows")
  })

  it("a hidden result and no result give the same HTML", async () => {
    // Both arrive as null; a result the API leaves out altogether reads the same.
    const html = async (result: Run["result"] | undefined) => {
      const screen = await cardWith([{ ...CARD_SAMPLES.finished[0]!, result: result as Run["result"] }])
      await expect.element(page.getByText("Finished")).toBeVisible()
      const out = region().element().innerHTML.replace(/ (id|aria-labelledby)="[^"]*"/g, "")
      await screen.unmount()
      return out
    }
    expect(await html(null)).toBe(await html(undefined))
  })
})

describe("draft: run page", () => {
  it("waiting: steps as an ordered list, the current one marked, and the details", async () => {
    await open("waiting")
    expect(steps()).toEqual([expect.stringContaining("Condition. Went to: If yes"), expect.stringContaining("Update record"), expect.stringContaining("Timer. Waiting until Dec 10, 10:14")])
    expect(document.querySelector('[aria-current="step"]')?.textContent).toContain("Wait two days")
    await expect.element(page.getByText("Times are shown in Europe/Berlin")).toBeVisible()
    await expect.element(page.getByText("Running on")).toBeVisible()
    await expect.element(page.getByText("Incident created")).toBeVisible()
    await expect.element(page.getByText("4 (current)")).toBeVisible()
    await expect.element(stopButton()).toBeVisible()
    // Not in this task.
    await expect.element(page.getByRole("button", { name: "Retry" })).not.toBeInTheDocument()
    await expect.element(page.getByText("Diagram")).not.toBeInTheDocument()
    expect(await axe()).toEqual([])
  })

  it("tabs through breadcrumb, record link, Stop run and the audit log link", async () => {
    await open("waiting")
    const names = ["Workflows", "Network incident escalation", "INC-0412", "Stop run"]
    for (const name of names) {
      await userEvent.tab()
      expect(document.activeElement?.textContent).toBe(name)
    }
    await userEvent.tab()
    expect(document.activeElement?.textContent).toBe("INC-0412")
    await userEvent.tab()
    expect(document.activeElement?.textContent).toBe("See this run in the audit log")
  })

  it.each([
    ["running", "Running"],
    ["failed", "Failed at: Assign to the network team"],
    ["failed-after", "Failed at or after: Is it a network incident?"],
    ["failed-hidden", "It failed at a step you can't see."],
    ["further-hidden", "Further steps hidden. They depend on information you can't see."],
    ["earlier-missing", "Earlier steps not recorded."],
    ["stopped", "Timer. Stopped here"],
    ["finished", "End. Result: Approved"],
    ["needs-attention", "This run isn't moving"],
    ["on-hold", "This run is on hold"],
    ["auditor", "Waiting"],
    ["ended", "Ended, result not recorded"],
  ])("%s has no serious accessibility violation", async (id, text) => {
    await open(id)
    expect(body()).toContain(text)
    expect(await axe()).toEqual([])
  })

  it("an auditor gets no Stop run", async () => {
    await open("auditor")
    await expect.element(stopButton()).not.toBeInTheDocument()
  })

  it("says nothing about hidden steps unless the answer does", async () => {
    await open("waiting")
    expect(body()).not.toContain("hidden")
  })

  it("the last row is the hidden-steps row", async () => {
    await open("further-hidden")
    expect(steps().at(-1)).toBe("Further steps hidden. They depend on information you can't see.")
  })

  it("a hidden result and no result give the same HTML", async () => {
    const finished = sampleRuns().find((r) => r.id === "finished")!
    const html = async (result: null | undefined) => {
      const client = createMockRunClient()
      const screen = await render(<RunPage client={{ ...client, getRun: async () => ({ ...structuredClone(finished), result: result as null }) }} runId="finished" />)
      await expect.element(page.getByRole("heading", { level: 1 })).toBeVisible()
      await expect.element(page.getByText("Request created")).toBeVisible()
      const out = screen.container.innerHTML
      await screen.unmount()
      return out
    }
    const without = await html(null)
    expect(without).toBe(await html(undefined))
    expect(without).not.toContain("Approved</dd>")
    expect(without).not.toContain("Result")
  })

  it("has a sentence and a short reason for every failure code of the worker", async () => {
    for (const code of FAILURE_CODES) {
      expect(en).toHaveProperty([`drafts.runs.why.${code}`])
      expect(en).toHaveProperty([`drafts.runs.short.${code}`])
    }
  })

  it("an unknown failure code reads as other", async () => {
    const failed = sampleRuns().find((r) => r.id === "failed")!
    await render(<RunPage client={{ ...createMockRunClient(), getRun: async () => ({ ...failed, failure: { code: "brand_new", step: "assign", exact: true } }) }} runId="failed" />)
    await expect.element(page.getByText("Something went wrong on the platform.")).toBeVisible()
    expect(body()).not.toContain("brand_new")
  })

  it("not found", async () => {
    await open("nothing-here")
    await expect.element(page.getByRole("heading", { name: "We can't find this run" })).toBeVisible()
    await expect.element(page.getByRole("link", { name: "Back to workflows" })).toBeVisible()
    expect(await axe()).toEqual([])
  })

  it("could not load, then Try again", async () => {
    const client = createMockRunClient()
    client.fail("getRun", new Error("no answer"))
    await open("waiting", client)
    await expect.element(page.getByRole("heading", { name: "We couldn't load this run" })).toBeVisible()
    expect(await axe()).toEqual([])
    await page.getByRole("button", { name: "Try again" }).click()
    await expect.element(page.getByRole("heading", { name: "Network incident escalation" })).toBeVisible()
  })

  it("loading", async () => {
    await render(<RunPage client={{ ...createMockRunClient(), getRun: () => new Promise(() => {}) }} runId="waiting" />)
    await expect.element(page.getByRole("status", { name: "Loading the run" })).toBeVisible()
  })
})

describe("draft: stop run", () => {
  it("asks first, with Keep running focused; Esc sends nothing and returns focus", async () => {
    const { client } = await open("waiting")
    await stopButton().click()
    await expect.element(inDialog("Keep running")).toHaveFocus()
    await expect.element(page.getByText("Network incident escalation will make no more changes to INC-0412.", { exact: false })).toBeVisible()
    await expect.poll(() => getComputedStyle(inDialog("Stop run").element()).backgroundColor).toBe(tokenColour("danger"))
    expect(await axe()).toEqual([])
    await userEvent.keyboard("{Escape}")
    await expect.element(page.getByRole("dialog")).not.toBeInTheDocument()
    await expect.element(stopButton()).toHaveFocus()
    expect(client.stopKeys).toEqual([])
  })

  it("stops, says so, and moves focus to the heading", async () => {
    await open("waiting")
    await stopButton().click()
    await inDialog("Stop run").click()
    await expect.element(page.getByText("Run stopped.")).toBeVisible()
    await expect.element(page.getByText("Timer. Stopped here")).toBeVisible()
    await expect.element(stopButton()).not.toBeInTheDocument()
    await expect.element(page.getByRole("heading", { level: 1 })).toHaveFocus()
  })

  it("Try again after no clear answer sends the same key", async () => {
    const { client } = await open("waiting")
    client.fail("stopRun", new Error("no answer"))
    await stopButton().click()
    await inDialog("Stop run").click()
    await expect.element(page.getByText("We couldn't confirm that the run stopped. Try again.")).toBeVisible()
    expect(await axe()).toEqual([])
    await inDialog("Stop run").click()
    await expect.element(page.getByText("Run stopped.")).toBeVisible()
    expect(client.stopKeys).toHaveLength(2)
    expect(client.stopKeys[1]).toBe(client.stopKeys[0])
  })

  it("409 run_closed: says nothing was changed and reads the run again", async () => {
    const { client } = await open("waiting")
    client.finish("waiting")
    await stopButton().click()
    await inDialog("Stop run").click()
    await expect.element(page.getByText("This run had already ended. Nothing was changed.")).toBeVisible()
    await expect.element(page.getByText("Ran on")).toBeVisible()
    await expect.element(stopButton()).not.toBeInTheDocument()
    await expect.element(page.getByRole("heading", { level: 1 })).toHaveFocus()
  })

  it.each([
    [403, "You don't have access to the admin console"],
    [404, "We can't find this run"],
  ])("a %s refusal replaces the page", async (status, heading) => {
    const { client } = await open("waiting")
    client.fail("stopRun", new RunError(status, "refused"))
    await stopButton().click()
    await inDialog("Stop run").click()
    await expect.element(page.getByRole("heading", { name: heading })).toBeVisible()
    expect(body()).not.toContain("INC-0412")
  })
})
