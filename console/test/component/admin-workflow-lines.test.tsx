// TICK-1970 (S88), specs section 8, acceptance 16 and 17: lines that leave one step don't cross or share a segment,
// and a label sits on its own line and covers nothing, in the run diagram and in the builder.
import * as React from "react"
import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from "@tanstack/react-router"
import { describe, expect, it } from "vitest"
import { page } from "vitest/browser"

import { BuilderPage } from "~/admin/workflows/BuilderPage"
import { createMockRunClient, sampleRuns } from "~/drafts/runs/mock"
import { RunPage } from "~/runs/RunPage"
import { fakeApi, renderState } from "./harness"
import { createMockWorkflowClient, type MockWorkflowClient } from "./workflows-fake/mock"

const KEY = "network_incident_escalation"
const PURCHASE = {
  format: "nava.workflow/v1",
  trigger: { on: "record.created", entity: "request" },
  start: "cost",
  steps: [{ key: "cost", type: "condition", then: "decision", else: "approved" }, { key: "decision", type: "wait_signal", next: "approved", on_timeout: "rejected" }, { key: "approved", type: "end" }, { key: "rejected", type: "end" }],
}
const BOTH_WAYS = {
  format: "nava.workflow/v1",
  trigger: { on: "record.created", entity: "request" },
  start: "decision",
  steps: [{ key: "decision", type: "wait_signal", next: "done", on_timeout: "done" }, { key: "done", type: "end" }],
}

const edges = () => [...document.querySelectorAll<SVGGElement>(".react-flow__edge")]
/** A line as points on screen, 2px apart. */
function points(edge: Element): DOMPoint[] {
  const path = edge.querySelector<SVGPathElement>("path.react-flow__edge-path")!
  const to = path.getScreenCTM()!
  const length = path.getTotalLength()
  const n = Math.ceil((length * to.a) / 2)
  return Array.from({ length: n + 1 }, (_, i) => path.getPointAtLength((length * i) / n).matrixTransform(to))
}
const near = (a: DOMPoint, b: DOMPoint, d: number) => Math.hypot(a.x - b.x, a.y - b.y) < d
function crosses(a: DOMPoint[], b: DOMPoint[]) {
  const side = (p: DOMPoint, q: DOMPoint, r: DOMPoint) => Math.sign((q.x - p.x) * (r.y - p.y) - (q.y - p.y) * (r.x - p.x))
  return a.slice(1).some((a2, i) => b.slice(1).some((b2, j) => side(a[i]!, a2, b[j]!) * side(a[i]!, a2, b2) < 0 && side(b[j]!, b2, a[i]!) * side(b[j]!, b2, a2) < 0))
}

/** The pairs of lines from one step that cross or run along each other. Two to the same step may join just before it. */
function tangled(): string[] {
  const all = edges().map((e) => ({ id: e.getAttribute("data-id")!, at: points(e) }))
  const source = (id: string) => id.slice(0, id.lastIndexOf("/"))
  return all.flatMap((a, i) =>
    all.slice(i + 1).flatMap((b) => {
      if (source(a.id) !== source(b.id)) return []
      const end = a.at.at(-1)!
      const apart = (p: DOMPoint) => !near(end, b.at.at(-1)!, 2) || !near(p, end, 48)
      const one = a.at.filter(apart)
      const other = b.at.filter(apart)
      return crosses(one, other) || one.some((p) => other.some((q) => near(p, q, 4))) ? [`${a.id} + ${b.id}`] : []
    }),
  )
}

const touches = (a: DOMRect, b: DOMRect) => a.left < b.right - 0.5 && b.left < a.right - 0.5 && a.top < b.bottom - 0.5 && b.top < a.bottom - 0.5
/** What each label or "+" covers that isn't its own line, and each label whose text is cut. */
function covered(): string[] {
  const held = [...document.querySelectorAll<HTMLElement>("[data-line]")]
  const parts = held.flatMap((box) => (box.matches("span") ? [box] : [...box.children]).map((el) => ({ line: box.dataset.line!, el: el as HTMLElement, box: el.getBoundingClientRect() })))
  const steps = [...document.querySelectorAll(".react-flow__node")].map((n) => ({ id: n.getAttribute("data-id")!, box: n.getBoundingClientRect() }))
  return parts.flatMap((part, i) => [
    ...parts.slice(i + 1).flatMap((o) => (touches(part.box, o.box) ? [`${part.line} on the label of ${o.line}`] : [])),
    ...steps.flatMap((s) => (touches(part.box, s.box) ? [`${part.line} on the step ${s.id}`] : [])),
    ...edges().flatMap((e) => {
      const id = e.getAttribute("data-id")!
      const b = part.box
      return id !== part.line && points(e).some((p) => p.x > b.left && p.x < b.right && p.y > b.top && p.y < b.bottom) ? [`${part.line} on the line ${id}`] : []
    }),
    ...(!part.el.querySelector("button") && part.el.scrollWidth > part.el.clientWidth + 1 ? [`${part.line} is cut`] : []),
  ])
}
/** Every label sits on the middle of its own line's run. */
function adrift(): string[] {
  return [...document.querySelectorAll<HTMLElement>("[data-line]")].flatMap((label) => {
    const box = label.getBoundingClientRect()
    const x = (box.left + box.right) / 2
    const y = (box.top + box.bottom) / 2
    const line = edges().find((e) => e.getAttribute("data-id") === label.dataset.line)!
    return points(line).some((p) => Math.abs(p.x - x) < 2 && Math.abs(p.y - y) < 4) ? [] : [label.dataset.line!]
  })
}

/** The two labels of the two-ways case: level with each other and at least 16px apart, in the canvas's own pixels. */
function level() {
  const [a, b] = [...document.querySelectorAll<HTMLElement>("[data-line]")]
    .filter((l) => !l.dataset.line!.endsWith("/start"))
    .map((l) => (l.matches("span") ? l : (l.firstElementChild as HTMLElement)))
    .map((el) => ({ box: el.getBoundingClientRect(), zoom: el.getBoundingClientRect().width / el.offsetWidth }))
    .sort((a, b) => a.box.left - b.box.left)
  expect(Math.abs(a!.box.top - b!.box.top)).toBeLessThanOrEqual(1)
  expect((b!.box.left - a!.box.right) / a!.zoom).toBeGreaterThanOrEqual(16)
}

async function drawn(count: number) {
  await expect.poll(() => edges().length).toBe(count)
  // The handles are measured again after the layout, and the view settles.
  await new Promise((r) => setTimeout(r, 400))
}
async function clean() {
  expect(tangled()).toEqual([])
  expect(covered()).toEqual([])
  expect(adrift()).toEqual([])
}

/** Dagre puts "If yes" of `b` left in the label's row, although it goes on to the right of "If no". */
const SWAPPING = {
  format: "nava.workflow/v1",
  trigger: { on: "record.created", entity: "request" },
  start: "a",
  steps: [{ key: "a", type: "condition", then: "b", else: "c" }, { key: "b", type: "condition", then: "c", else: "d" }, { key: "c", type: "update_record", next: "d", set: {} }, { key: "d", type: "end" }],
}

/** Swapping the columns of the second branch would put its "Otherwise" label on a step, so those lines stay. */
const NO_ROOM = {
  format: "nava.workflow/v1",
  trigger: { on: "record.created", entity: "request" },
  start: "a",
  steps: [
    { key: "a", type: "branch", cases: [{ next: "c" }, { next: "e" }], default: "b" },
    { key: "b", type: "branch", cases: [{ next: "f" }, { next: "d" }], default: "e" },
    { key: "c", type: "timer", next: "d" },
    { key: "d", type: "condition", then: "e", else: "g" },
    { key: "e", type: "branch", cases: [{ next: "f" }, { next: "g" }], default: "f" },
    { key: "f", type: "timer", next: "g" },
    { key: "g", type: "end" },
  ],
}

/** Only a draft saved through the API can hold a loop: the builder makes none, and it can't be published. */
const LOOP = {
  format: "nava.workflow/v1",
  trigger: { on: "record.created", entity: "request" },
  start: "a",
  steps: [{ key: "a", type: "timer", next: "b" }, { key: "b", type: "condition", then: "a", else: "done" }, { key: "done", type: "end" }],
}

async function run(body?: typeof BOTH_WAYS | typeof SWAPPING | typeof NO_ROOM) {
  const client = createMockRunClient()
  if (body) {
    const done = sampleRuns().find((r) => r.id === "finished")!
    client.getRun = async () => ({ ...done, steps: [] })
    client.getShape = async () => ({ body, labels: { decision: "Wait for the manager's decision", done: "Done" } })
  }
  const router = createRouter({ routeTree: createRootRoute({ component: () => <RunPage client={client} runId="finished" /> }), history: createMemoryHistory({ initialEntries: ["/?view=diagram"] }) })
  await renderState(fakeApi({ me: { group_paths: [{ id: "g0", path: "admins" }] } }).api, <RouterProvider router={router as never} />)
}

async function builder(body: typeof BOTH_WAYS | typeof PURCHASE | typeof SWAPPING | typeof LOOP): Promise<MockWorkflowClient> {
  const client = createMockWorkflowClient()
  const { draft, etag } = await client.draft(KEY)
  await client.saveDraft(KEY, { ...draft, body: JSON.stringify(body) }, etag)
  await renderState(fakeApi().api, <BuilderPage client={client} workflowKey={KEY} onBack={() => {}} timing={{ pause: 50, retries: [50] }} />)
  await expect.element(page.getByRole("heading", { level: 1, name: "Network incident escalation" })).toBeVisible()
  return client
}

describe("the sample run finished", () => {
  it("in the run diagram, lines from one step keep apart and every label is on its own line", async () => {
    await run()
    await drawn(5)
    await clean()
  })

  it("in the builder too", async () => {
    await builder(PURCHASE)
    await drawn(5)
    await clean()
  })
})

describe("two lines of one step that would swap sides further down", () => {
  it("don't cross in the run diagram", async () => {
    await run(SWAPPING)
    await drawn(6)
    await clean()
  })

  it("don't cross in the builder", async () => {
    await builder(SWAPPING)
    await drawn(6)
    await clean()
  })
})

describe("a swap with no room for a label", () => {
  it("leaves no label on a step in the run diagram", async () => {
    await run(NO_ROOM)
    await drawn(14)
    expect(covered().filter((c) => c.includes("on the step"))).toEqual([])
  })
})

describe("a wait whose two ways both lead to one step", () => {
  it("in the run diagram, both labels are readable on their own lines", async () => {
    await run(BOTH_WAYS)
    await drawn(3)
    expect([...document.querySelectorAll<HTMLElement>("[data-line]")].map((l) => l.textContent).sort()).toEqual(["When the event arrives", "When the time is up"])
    await clean()
    level()
  })

  it('in the builder, the two "+" are 44px apart and each adds a step to its own line', async () => {
    const client = await builder(BOTH_WAYS)
    await drawn(3)
    await clean()
    level()
    const plus = (way: string) => page.getByRole("button", { name: new RegExp(`^Add a step: .*, ${way}$`) })
    const centre = (way: string) => {
      const box = plus(way).element().getBoundingClientRect()
      // The canvas may be zoomed, so the distance is measured in its own pixels.
      const zoom = box.width / (plus(way).element() as HTMLElement).offsetWidth
      return { x: (box.left + box.right) / 2 / zoom, y: (box.top + box.bottom) / 2 / zoom }
    }
    const a = centre("When the event arrives")
    const b = centre("When the time is up")
    expect(Math.max(Math.abs(a.x - b.x), Math.abs(a.y - b.y))).toBeGreaterThanOrEqual(44)
    ;(plus("When the time is up").element() as HTMLElement).click()
    await page.getByRole("menuitem", { name: /^End/ }).click()
    const saved = () => (JSON.parse(client.saved(KEY)!.body) as typeof BOTH_WAYS).steps[0]!
    await expect.poll(() => saved().on_timeout).not.toBe("done")
    expect(saved().next).toBe("done")
  })
})

describe("a draft with a loop", () => {
  it("shows the line that goes back and the dot it starts from", async () => {
    await builder(LOOP)
    await drawn(4)
    expect(edges().filter((e) => e.getAttribute("data-id")!.startsWith("step:b/"))).toHaveLength(2)
    expect(document.querySelectorAll('.react-flow__node[data-id="step:b"] .react-flow__handle.source')).toHaveLength(2)
  })
})
