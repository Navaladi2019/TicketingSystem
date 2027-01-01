// TICK-1970 (S88): the run page's List / Diagram (specs 2a), on the sample-data client.
import * as React from "react"
import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from "@tanstack/react-router"
import { afterEach, describe, expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"

import { createMockRunClient, sampleRuns, type MockRunClient } from "~/drafts/runs/mock"
import type { RunDetail } from "~/runs/client"
import { RunPage } from "~/runs/RunPage"
import { axeViolations, fakeApi, renderState } from "./harness"

function render(ui: React.ReactElement, address = "/") {
  const history = createMemoryHistory({ initialEntries: [address] })
  const router = createRouter({ routeTree: createRootRoute({ component: () => ui }), history })
  return renderState(fakeApi({ me: { group_paths: [{ id: "g0", path: "admins" }] } }).api, <RouterProvider router={router as never} />).then(() => history)
}
async function mount(ui: React.ReactElement, address: string) {
  const router = createRouter({ routeTree: createRootRoute({ component: () => ui }), history: createMemoryHistory({ initialEntries: [address] }) })
  const screen = await renderState(fakeApi({ me: { group_paths: [{ id: "g0", path: "admins" }] } }).api, <RouterProvider router={router as never} />)
  return async () => void (await screen.unmount())
}
const open = (id: string, address = "/?view=diagram", client: MockRunClient = createMockRunClient()) => render(<RunPage client={client} runId={id} />, address)

const radio = (name: string) => page.getByRole("radio", { name })
const diagram = () => page.getByRole("region", { name: "Workflow diagram. The list view shows the same run as text." })
const node = (key: string) => document.querySelector<HTMLElement>(`[data-step-key="${key}"]`)
const names = () => [...document.querySelectorAll("[data-step-key]")].map((n) => n.getAttribute("aria-label"))
const taken = () => [...document.querySelectorAll(".react-flow__edge.nava-taken")].map((e) => e.getAttribute("data-id")).sort()
/** Every line as drawn: whether it was taken, its path, its dashes and its arrowhead. */
const lines = () => [...document.querySelectorAll(".react-flow__edge")].map((e) => `${e.getAttribute("data-id")} ${e.getAttribute("class")} ${e.querySelector("path")!.outerHTML}`.replaceAll(/_r_\w+_|:r\w+:|«r\w+»/g, "")).sort()
const loaded = async () => {
  await expect.element(diagram()).toBeVisible()
  await expect.poll(() => node("wait")).not.toBe(null)
}

afterEach(async () => {
  await page.viewport(1280, 800)
})

describe("run page: List or Diagram", () => {
  it("opens on the list and loads the version only when Diagram is opened, with the run's own version", async () => {
    const client = createMockRunClient()
    const getShape = vi.spyOn(client, "getShape")
    const run = sampleRuns().find((r) => r.id === "waiting")!
    client.getRun = async () => ({ ...run, workflow: { ...run.workflow, version: 3 } })
    const history = await open("waiting", "/", client)
    await expect.element(radio("List")).toBeChecked()
    expect(getShape).not.toHaveBeenCalled()
    await page.getByText("Diagram", { exact: true }).click()
    await loaded()
    expect(getShape.mock.calls).toEqual([["network_incident_escalation", 3]])
    expect(history.location.search).toContain("view=diagram")
    await page.getByText("List", { exact: true }).click()
    await expect.element(diagram()).not.toBeInTheDocument()
    expect(history.location.search).not.toContain("view=diagram")
  })

  it("a link with ?view=diagram opens the diagram, with a status only on the steps of the run", async () => {
    await open("waiting")
    await loaded()
    expect(node("is_network")!.getAttribute("aria-label")).toMatch(/^Is it a network incident\?, Condition, done /)
    expect(node("wait")!.getAttribute("aria-label")).toMatch(/^Wait two days, Timer, waiting until /)
    expect(node("escalate")!.getAttribute("aria-label")).toBe("Escalate to the duty manager, Update record")
    expect(node("")!.textContent).toContain("Incident created")
    expect(taken()).toEqual(["/start", "assign/next", "is_network/then"])
    expect(document.body.textContent).not.toMatch(/Not reached|Skipped|Hidden/)
    await new Promise((r) => setTimeout(r, 300))
    expect(await axeViolations()).toEqual([])
  })

  it.each([
    ["failed", "assign", /, failed /],
    ["stopped", "wait", /, stopped /],
    ["running", "priority", /, running$/],
    ["needs-attention", "priority", /, not finished$/],
  ] as const)("%s run: the step says so", async (id, key, text) => {
    await open(id)
    await expect.poll(() => node(key)?.getAttribute("aria-label")).toMatch(text)
  })

  it("finished with a result names it on the end step", async () => {
    await open("finished")
    await expect.poll(() => node("approved")?.getAttribute("aria-label")).toMatch(/, finished: Approved /i)
  })

  it("a step the run hasn't reached and a hidden step have the same HTML", async () => {
    const run = sampleRuns().find((r) => r.id === "further-hidden")!
    const client = createMockRunClient()
    client.getRun = async () => run
    await open("further-hidden", "/?view=diagram", client)
    await loaded()
    await expect.element(page.getByText("Further progress hidden. It depends on information you can't see.")).toBeVisible()
    expect(document.body.textContent).not.toContain("Further steps hidden")
    const shape = (key: string) => node(key)!.outerHTML.replaceAll(/data-step-key="[^"]*"|aria-label="[^"]*"|tabindex="[^"]*"|>[^<]+</g, "")
    // Neither is in the answer, hidden or not reached: the page can't tell which, and draws both alike.
    expect(shape("priority")).toBe(shape("escalate"))
  })

  it("draws a line solid only between two steps of the run, so a line into a hidden step is like any other", async () => {
    const run = sampleRuns().find((r) => r.id === "further-hidden")!
    let unmount = async () => {}
    const drawn = async (steps: RunDetail["steps"]) => {
      const client = createMockRunClient()
      client.getRun = async () => ({ ...run, steps })
      unmount = await mount(<RunPage client={client} runId="further-hidden" />, "/?view=diagram")
      await loaded()
      await expect.poll(() => lines().length).toBeGreaterThan(5)
      const out = { taken: taken(), lines: lines() }
      return out
    }
    // The API gives the way out of "assign" although the step it leads to, "wait", is hidden.
    expect(run.steps.at(-1)).toMatchObject({ key: "assign", exit: "next" })
    const told = await drawn(run.steps)
    expect(told.taken).toEqual(["/start", "is_network/then"])
    await unmount()
    const untold = await drawn(run.steps.map((s) => (s.key === "assign" ? { ...s, exit: null } : s)))
    expect(told.lines).toEqual(untold.lines)
  })

  it("centres the whole diagram across when its width fits", async () => {
    await open("waiting")
    await loaded()
    const view = () => diagram().element().getBoundingClientRect()
    await expect.poll(() => {
      const boxes = [...document.querySelectorAll("[data-step-key]")].map((n) => n.getBoundingClientRect())
      return Math.round(Math.abs(Math.min(...boxes.map((b) => b.left)) - view().left - (view().right - Math.max(...boxes.map((b) => b.right)))))
    }).toBeLessThanOrEqual(2)
  })

  it("an arrow key leaves the focused step below the zoom buttons", async () => {
    await open("waiting")
    await loaded()
    node("wait")!.focus()
    await userEvent.keyboard("{ArrowUp}{ArrowUp}{ArrowUp}")
    await expect.poll(() => node("")!.getBoundingClientRect().top - diagram().element().getBoundingClientRect().top).toBeGreaterThanOrEqual(69)
  })

  it("says when earlier steps were not recorded, and leaves the line from the start dashed", async () => {
    await open("earlier-missing")
    await loaded()
    await expect.element(page.getByText("Earlier steps not recorded.")).toBeVisible()
    expect(document.querySelectorAll(".react-flow__edge.nava-taken").length).toBe(0)
  })

  it("is one tab stop, and the arrows move along the lines", async () => {
    await open("waiting")
    await loaded()
    expect([...document.querySelectorAll('[data-step-key][tabindex="0"]')]).toEqual([node("wait")])
    node("wait")!.focus()
    await userEvent.keyboard("{ArrowUp}")
    expect(document.activeElement).toBe(node("assign"))
    await userEvent.keyboard("{ArrowUp}{ArrowUp}{ArrowUp}")
    expect(document.activeElement).toBe(node(""))
    await userEvent.keyboard("{ArrowDown}{ArrowDown}")
    expect(document.activeElement).toBe(node("assign"))
    await userEvent.keyboard("{ArrowUp}")
    await userEvent.keyboard("{ArrowDown}{ArrowDown}{ArrowDown}")
    expect(document.activeElement).toBe(node("escalate"))
    expect(names().length).toBeGreaterThan(5)
  })

  it("has zoom out, zoom in and fit of 44px, and nothing to edit", async () => {
    await open("waiting")
    await loaded()
    for (const name of ["Zoom out", "Zoom in", "Fit to view"]) {
      const box = page.getByRole("button", { name }).element().getBoundingClientRect()
      expect([box.width, box.height]).toEqual([44, 44])
    }
    expect(diagram().element().querySelectorAll("button").length).toBe(0)
  })

  it("if it can't load, offers Try again and Show the list", async () => {
    const client = createMockRunClient()
    client.fail("getShape", new Error("no answer"), 2)
    await open("waiting", "/?view=diagram", client)
    await expect.element(page.getByText("We couldn't load the diagram.")).toBeVisible()
    await expect.element(page.getByRole("button", { name: "Stop run" })).toBeVisible()
    await page.getByRole("button", { name: "Try again" }).click()
    await expect.element(page.getByText("We couldn't load the diagram.")).toBeVisible()
    await page.getByRole("button", { name: "Show the list" }).click()
    await expect.element(radio("List")).toBeChecked()
    await expect.element(page.getByText(/Waiting until/)).toBeVisible()
  })

  it("has no switch below 1024px, and shows the list", async () => {
    await page.viewport(900, 800)
    await open("waiting")
    await expect.element(page.getByText(/Waiting until/)).toBeVisible()
    expect(document.querySelector('input[type="radio"]')).toBe(null)
    expect(document.querySelector(".react-flow")).toBe(null)
  })
})

describe("run page: the run's version through the API client", () => {
  it("reads labels and body from the version's text", async () => {
    const { createRunClient } = await import("~/runs/client")
    const api = fakeApi().api
    api.workflows.version = async (key, n) => ({
      text: JSON.stringify({ key, version: n, labels: { a: "First" }, body: { format: "nava.workflow/v1", trigger: { on: "record.created", entity: "incident" }, start: "a", steps: [{ key: "a", type: "end" }] } }),
    })
    const shape = await createRunClient(api).getShape("w", 2)
    expect(shape.labels).toEqual({ a: "First" })
    expect(shape.body.steps.map((s) => s.key)).toEqual(["a"])
  })
})

/** One choice and a branch of two cases, stopped at the branch or past it. */
describe("run page: the diagram of a branch", () => {
  const BODY = {
    format: "nava.workflow/v1",
    trigger: { on: "record.created", entity: "incident" },
    start: "gate",
    steps: [
      { key: "gate", type: "condition", then: "pick", else: "z" },
      { key: "pick", type: "branch", cases: [{ next: "x" }, { next: "y" }], default: "z" },
      { key: "x", type: "update_record", next: "z" },
      { key: "y", type: "update_record", next: "z" },
      { key: "z", type: "end" },
    ],
  }
  const step = (key: string, type: string, over: Partial<RunDetail["steps"][number]> = {}): RunDetail["steps"][number] => ({ key, label: key, type, status: "done", at: "2026-12-08T09:14:00Z", exit: null, exit_label: null, waiting_until: null, ai_run_id: null, ...over })
  const GATE = step("gate", "condition", { exit: "then", exit_label: "If yes" })
  async function branch(over: Partial<RunDetail>) {
    const client = createMockRunClient()
    const base = sampleRuns().find((r) => r.id === "running")!
    client.getRun = async () => ({ ...base, ...over })
    client.getShape = async () => ({ body: BODY, labels: {} })
    const unmount = await mount(<RunPage client={client} runId="running" />, "/?view=diagram")
    await expect.element(diagram()).toBeVisible()
    await expect.poll(() => lines().length).toBe(8)
    await new Promise((r) => setTimeout(r, 400))
    return unmount
  }
  const later = () => ({
    boxes: ["x", "y", "z"].map((k) => node(k)!.closest(".react-flow__node")!.outerHTML),
    lines: [...document.querySelectorAll(".react-flow__edge")].map((e) => e.outerHTML),
  })

  it("draws later steps and every line the same, whether they are hidden or not reached", async () => {
    const steps = [GATE, step("pick", "branch", { status: "current" })]
    const unmount = await branch({ steps })
    const notReached = later()
    expect(taken()).toEqual(["/start", "gate/then"])
    await unmount()
    await branch({ steps, further_steps_hidden: true })
    expect(later()).toEqual(notReached)
  })

  it.each([
    ["Case 2", ["/start", "gate/then", "pick/cases/1"]],
    ["The second one", ["/start", "gate/then"]],
  ])("a branch that went by %s", async (exit_label, expected) => {
    await branch({ steps: [GATE, step("pick", "branch", { exit: "case", exit_label }), step("y", "update_record", { status: "current" })] })
    expect(taken()).toEqual(expected)
  })
})

describe("run page: focus when the diagram can't load", () => {
  it.each([
    ["Show the list", "List"],
    ["Try again", "Diagram"],
  ])("%s removes itself, so focus goes to the %s choice", async (button, choice) => {
    const client = createMockRunClient()
    client.fail("getShape", new Error("no answer"), 9)
    await open("waiting", "/?view=diagram", client)
    await page.getByRole("button", { name: button }).click()
    await expect.element(radio(choice)).toHaveFocus()
  })
})

/** The steps a drawn line passes through, other than the two it joins. */
function crossed(edge: string): string[] {
  const path = document.querySelector<SVGPathElement>(`.react-flow__edge[data-id="${edge}"] path.react-flow__edge-path`)!
  const to = path.getScreenCTM()!
  const points = Array.from({ length: 401 }, (_, i) => path.getPointAtLength((path.getTotalLength() * i) / 400).matrixTransform(to))
  const ends = [points[0]!, points.at(-1)!]
  return [...document.querySelectorAll<HTMLElement>(".react-flow__node")]
    .filter((n) => {
      const box = n.getBoundingClientRect()
      const inside = (p: DOMPoint) => p.x > box.left + 2 && p.x < box.right - 2 && p.y > box.top + 2 && p.y < box.bottom - 2
      const joins = ends.some((p) => p.x >= box.left && p.x <= box.right && p.y >= box.top - 8 && p.y <= box.bottom + 8)
      return !joins && points.some(inside)
    })
    .map((n) => n.getAttribute("data-id")!)
}

describe("the lines of the diagram", () => {
  it('in the finished run, the "If no" line crosses no step', async () => {
    await open("finished")
    await expect.poll(() => document.querySelector('.react-flow__edge[data-id="cost/else"] path')).not.toBe(null)
    await new Promise((r) => setTimeout(r, 200))
    expect(crossed("cost/else")).toEqual([])
    for (const edge of document.querySelectorAll(".react-flow__edge")) expect(crossed(edge.getAttribute("data-id")!)).toEqual([])
  })
})
