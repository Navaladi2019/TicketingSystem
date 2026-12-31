// TICK-1947 (S89): the Workflows card and the run page with Stop run, on the sample-data client.
import * as React from "react"
import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from "@tanstack/react-router"
import { describe, expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"

import { RunError, type Run, type RunClient } from "~/runs/client"
import { CARD_SAMPLES, createMockRunClient, sampleRuns, type MockRunClient } from "~/drafts/runs/mock"
import { FAILURE_CODES } from "~/runs/parts"
import { RunPage } from "~/runs/RunPage"
import { RunsCard } from "~/runs/RunsCard"
import { SamplePage } from "~/drafts/runs/SamplePage"
import en from "~/i18n/en.json"
import { axeViolations, fakeApi, renderState, tokenColour } from "./harness"

/** The screens link to other pages, so they need a router around them. The reader is a tenant admin. */
function render(ui: React.ReactElement) {
  const router = createRouter({ routeTree: createRootRoute({ component: () => ui }), history: createMemoryHistory() })
  return renderState(fakeApi({ me: { group_paths: [{ id: "g0", path: "admins" }] } }).api, <RouterProvider router={router as never} />)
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
    await cardWith([{ id: "x", workflow: { key: "purchase_approval", name: null }, state: "finished", result: { key: "approved", label: null }, can_open: false, retry_of: null, started_at: null }])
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
    await expect.element(page.getByRole("radio", { name: "List" })).toBeChecked()
    expect(await axe()).toEqual([])
  })

  it("tabs through breadcrumb, record link, Stop run, the view switch and the audit log link", async () => {
    await open("waiting")
    const names = ["Workflows", "Network incident escalation", "INC-0412", "Stop run"]
    for (const name of names) {
      await userEvent.tab()
      expect(document.activeElement?.textContent).toBe(name)
    }
    await userEvent.tab()
    // List / Diagram is one radio group: one tab stop, at the top of the steps.
    await expect.element(page.getByRole("radio", { name: "List" })).toHaveFocus()
    await userEvent.tab()
    expect(document.activeElement?.textContent).toBe("INC-0412")
    await userEvent.tab()
    expect(document.activeElement?.textContent).toBe("Open the audit log")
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
      expect(en).toHaveProperty([`runs.why.${code}`])
      expect(en).toHaveProperty([`runs.short.${code}`])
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

const stopping = () => page.getByRole("dialog").getByRole("button", { name: "Stopping…" })
const UNCONFIRMED = "We couldn't confirm that the run stopped. Try again."
const dialogText = () => document.querySelector('[role="dialog"]')?.textContent ?? ""

/** A client whose first stop answers only when the test says so; later ones answer as the sample does. */
function heldClient() {
  const client = createMockRunClient()
  const real = client.stopRun
  const held: { answer(): void; refuse(e: Error): void } = { answer: () => {}, refuse: () => {} }
  let first = true
  client.stopRun = (id, key) => {
    if (!first) return real(id, key)
    first = false
    client.stopKeys.push(key)
    return new Promise((resolve, reject) => {
      held.answer = () => void real(id, "late").then(resolve)
      held.refuse = reject
    })
  }
  return { client, held }
}

describe("draft: stop run while the request is being sent", () => {
  it("shows Stopping on a button that keeps the focus, with Keep running disabled and Esc blocked", async () => {
    const { client } = heldClient()
    await open("waiting", client)
    await stopButton().click()
    await inDialog("Stop run").click()
    await expect.element(stopping()).toHaveAttribute("aria-disabled", "true")
    await expect.element(stopping()).toHaveAttribute("aria-busy", "true")
    await expect.element(stopping()).toHaveFocus()
    expect((stopping().element() as HTMLButtonElement).disabled).toBe(false)
    // Full strength: white on a faded red is too faint.
    expect(getComputedStyle(stopping().element()).opacity).toBe("1")
    await expect.element(inDialog("Keep running")).toBeDisabled()
    await userEvent.keyboard("{Escape}")
    // Pressing it again sends nothing.
    ;(stopping().element() as HTMLElement).click()
    await expect.element(page.getByRole("dialog")).toBeVisible()
    expect(client.stopKeys).toHaveLength(1)
    expect(await axe()).toEqual([])
  })

  /** Presses the red button and lets `ms` of the page's timers pass. */
  async function pressAndWait(ms: number) {
    const button = inDialog("Stop run").element() as HTMLElement
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] })
    try {
      button.click()
      await vi.advanceTimersByTimeAsync(ms)
    } finally {
      vi.useRealTimers()
    }
  }

  it("a client that never answers: still Stopping just before 15 seconds", async () => {
    const { client } = heldClient()
    await open("waiting", client)
    await stopButton().click()
    await expect.element(inDialog("Keep running")).toHaveFocus()
    await pressAndWait(14_900)
    expect(dialogText()).toContain("Stopping…")
    expect(dialogText()).not.toContain(UNCONFIRMED)
  })

  it("15 seconds without an answer shows Stop not confirmed; Try again sends the same key", async () => {
    const { client } = heldClient()
    await open("waiting", client)
    await stopButton().click()
    await expect.element(inDialog("Keep running")).toHaveFocus()
    await pressAndWait(15_000)
    await expect.element(page.getByText(UNCONFIRMED)).toBeVisible()
    await expect.element(inDialog("Keep running")).toBeEnabled()
    await inDialog("Stop run").click()
    await expect.element(page.getByText("Run stopped.")).toBeVisible()
    expect(client.stopKeys[1]).toBe(client.stopKeys[0])
  })

  it.each(["answer", "refusal"])("a late %s does not change the page", async (kind) => {
    const { client, held } = heldClient()
    await open("waiting", client)
    await stopButton().click()
    await expect.element(inDialog("Keep running")).toHaveFocus()
    await pressAndWait(15_000)
    await expect.element(page.getByText(UNCONFIRMED)).toBeVisible()
    if (kind === "answer") held.answer()
    else held.refuse(new RunError(404, "not_found"))
    await new Promise((r) => setTimeout(r, 200))
    await expect.element(page.getByText(UNCONFIRMED)).toBeVisible()
    expect(body()).not.toContain("Run stopped.")
    expect(body()).not.toContain("Stopped here")
    expect(body()).not.toContain("We can't find this run")
  })

  it("run already ended, and reading it again never answers: could not load after 15 seconds", async () => {
    const client = createMockRunClient()
    await open("waiting", client)
    client.fail("stopRun", new RunError(409, "run_closed"))
    client.getRun = () => new Promise(() => {})
    await stopButton().click()
    await expect.element(inDialog("Keep running")).toHaveFocus()
    await pressAndWait(15_000)
    await expect.element(page.getByRole("heading", { name: "We couldn't load this run" })).toHaveFocus()
  })

  it("Try again hides the notice while it sends", async () => {
    const client = createMockRunClient()
    client.fail("stopRun", new Error("no answer"))
    await open("waiting", client)
    await stopButton().click()
    await inDialog("Stop run").click()
    await expect.element(page.getByText(UNCONFIRMED)).toBeVisible()
    client.stopRun = () => new Promise(() => {})
    await inDialog("Stop run").click()
    await expect.element(stopping()).toBeVisible()
    expect(body()).not.toContain(UNCONFIRMED)
  })
})

describe("draft: review changes", () => {
  it.each([
    [403, "You don't have access to the admin console"],
    [404, "We can't find this run"],
  ])("a %s on Stop run moves focus to the new page's heading", async (status, heading) => {
    const { client } = await open("waiting")
    client.fail("stopRun", new RunError(status, "refused"))
    await stopButton().click()
    await inDialog("Stop run").click()
    await expect.element(page.getByRole("heading", { name: heading })).toHaveFocus()
  })

  const KEY = "approved_with_conditions_by_the_finance1"
  const LONG = { key: KEY, label: null }
  const inside = (child: Element, parent: Element) => child.getBoundingClientRect().right <= parent.getBoundingClientRect().right + 0.5 && parent.scrollWidth <= parent.clientWidth

  it("a 40-character result key stays inside a narrow card, under the name", async () => {
    expect(KEY).toHaveLength(40)
    const client = createMockRunClient({ list: [{ ...CARD_SAMPLES.finished[0]!, result: LONG }] })
    await render(
      <div style={{ width: 266 }}>
        <RunsCard client={client} entity="incident" id="r-412" runPath={(id) => id} />
      </div>,
    )
    const pill = page.getByText(`Finished: ${KEY}`)
    await expect.element(pill).toBeVisible()
    const name = page.getByText("Purchase approval").element()
    expect(inside(pill.element(), region().element())).toBe(true)
    expect(pill.element().getBoundingClientRect().top).toBeGreaterThanOrEqual(name.getBoundingClientRect().bottom)
    // The name keeps its words: one line, not one letter per line.
    expect(name.getBoundingClientRect().height).toBeLessThan(30)
  })

  it("a 40-character result key stays inside the run page on a phone", async () => {
    await page.viewport(390, 800)
    try {
      const finished = sampleRuns().find((r) => r.id === "finished")!
      await render(<RunPage client={{ ...createMockRunClient(), getRun: async () => ({ ...finished, result: LONG }) }} runId="finished" />)
      await expect.element(page.getByRole("heading", { level: 1 })).toBeVisible()
      expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(document.documentElement.clientWidth)
      for (const el of document.querySelectorAll("h1, h1 + span, dd, ol li")) expect(el.getBoundingClientRect().right).toBeLessThanOrEqual(390)
    } finally {
      await page.viewport(1280, 800)
    }
  })

  it.each([
    ["bad_input", "The run was started with information it couldn't use.", "Failed: the starting information couldn't be used"],
    ["directive_invalid", "The platform couldn't carry out this step.", "Failed: the step couldn't be carried out"],
  ])("%s reads as the UX review wrote it", async (code, notice, row) => {
    const failed = sampleRuns().find((r) => r.id === "failed")!
    await render(<RunPage client={{ ...createMockRunClient(), getRun: async () => ({ ...failed, failure: { code, step: "assign", exact: true } }) }} runId="failed" />)
    await expect.element(page.getByText(notice)).toBeVisible()
    expect(body()).toContain(row)
  })

  it("the audit link says it opens the log", async () => {
    await open("waiting")
    await expect.element(page.getByRole("link", { name: "Open the audit log" })).toHaveAttribute("href", "/admin/audit")
  })
})

describe("draft: sample page", () => {
  it("its run links stay put while the cards load, so a click is not lost", async () => {
    let answer = () => {}
    const list = new Promise<{ items: Run[] }>((resolve) => (answer = () => resolve({ items: CARD_SAMPLES.several })))
    await render(<SamplePage cards={[{ id: "several", client: { ...createMockRunClient(), listRuns: () => list } }]} runs={["long-result"]} runPath={(id) => `/drafts/runs/${id}`} />)
    const link = page.getByRole("link", { name: "long-result" })
    await expect.element(link).toBeVisible()
    const top = () => link.element().getBoundingClientRect().top
    const before = top()
    answer()
    await expect.poll(() => region().element().querySelectorAll("li").length).toBe(2)
    expect(top()).toBe(before)
  })
})
