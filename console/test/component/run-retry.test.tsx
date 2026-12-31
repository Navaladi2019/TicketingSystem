// TICK-1970 (S88): Retry on the run page and the earlier attempts on the ticket card, on the sample-data client, whose
// answers have the shape of the TICK-1968 contract.
import * as React from "react"
import { createMemoryHistory, createRootRoute, createRouter, RouterProvider, useRouterState } from "@tanstack/react-router"
import { afterEach, describe, expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"

import { createMockRunClient, sampleRuns, type MockRunClient } from "~/drafts/runs/mock"
import { createRunClient, RunError, type Run, type RunDetail } from "~/runs/client"
import { RunPage } from "~/runs/RunPage"
import { RunsCard } from "~/runs/RunsCard"
import { axeViolations, fakeApi, renderState } from "./harness"

function render(ui: React.ReactElement, address = "/") {
  const router = createRouter({ routeTree: createRootRoute({ component: () => ui }), history: createMemoryHistory({ initialEntries: [address] }) })
  return renderState(fakeApi({ me: { group_paths: [{ id: "g0", path: "admins" }] } }).api, <RouterProvider router={router as never} />)
}
const path = (id: string) => `/runs/${id}`
/** The run page of the address, mounted anew for each run, as the route does it. */
function Pages({ client }: { client: MockRunClient }) {
  const id = useRouterState({ select: (s) => s.location.pathname.split("/").pop()! })
  return <RunPage key={id} client={client} runId={id} runPath={path} />
}
async function open(id: string, client: MockRunClient = createMockRunClient()) {
  const router = createRouter({ routeTree: createRootRoute({ component: () => <Pages client={client} /> }), history: createMemoryHistory({ initialEntries: [path(id)] }), notFoundMode: "root" })
  await renderState(fakeApi({ me: { group_paths: [{ id: "g0", path: "admins" }] } }).api, <RouterProvider router={router as never} />)
  await expect.element(page.getByRole("heading", { level: 1 })).toBeVisible()
  return { client, router }
}
/** A sample run, changed, as the only thing `getRun` gives. */
function fixed(id: string, over: Partial<RunDetail>) {
  const client = createMockRunClient()
  const run = { ...sampleRuns().find((r) => r.id === id)!, ...over }
  client.getRun = async () => structuredClone(run)
  return client
}

const retryButton = () => page.getByRole("button", { name: "Retry", exact: true })
const dialog = () => page.getByRole("dialog")
const inDialog = (name: string) => dialog().getByRole("button", { name })
const body = () => document.body.textContent ?? ""
const notice = () => document.querySelector("[data-failure]")?.textContent ?? ""
const heading = () => page.getByRole("heading", { level: 1 })
const startRetry = async () => {
  await retryButton().click()
  await inDialog("Retry run").click()
}

afterEach(() => void vi.useRealTimers())

const WHY = "The change was refused because a value on the record isn't valid."

describe("the notice of a failed run", () => {
  it.each([
    [{ allowed: true, reason: null }, `${WHY} Correct the record, then retry.`],
    [{ allowed: false, reason: "workflow_off" }, `${WHY} It can't be retried while the workflow is switched off.`],
    [{ allowed: false, reason: "loop_limit" }, `${WHY} It can't be retried.`],
    [{ allowed: false, reason: "ai_step" }, `${WHY} It can't be retried, because an AI step had already started.`],
    [{ allowed: false, reason: "applied_unknown" }, `${WHY} It can't be retried, because we can't tell whether an AI step changed the record. Check the record and finish the work by hand.`],
    [{ allowed: false, reason: "other" }, `${WHY} It can't be retried, because not enough was recorded to start it again.`],
    [{ allowed: false, reason: "brand_new" as "other" }, `${WHY} It can't be retried, because not enough was recorded to start it again.`],
    [{ allowed: false, reason: null }, WHY],
  ] as const)("%j", async (retry, text) => {
    await open("failed", fixed("failed", { retry }))
    expect(notice()).toBe(`Failed at: Assign to the network team${text}`)
    expect(document.querySelectorAll("[data-failure]").length).toBe(1)
    expect((await retryButton().query()) !== null).toBe(retry.allowed)
  })

  it("already retried: when, and a link to the retry", async () => {
    await open("retried")
    expect(notice()).toMatch(/It was retried on .*\. View the retry$/)
    await expect.element(page.getByRole("link", { name: "View the retry" })).toHaveAttribute("href", "/runs/retry")
    expect(await retryButton().query()).toBe(null)
  })

  it("already retried, and the retry is deleted: no time, no link", async () => {
    await open("failed", fixed("failed", { retry: { allowed: false, reason: "already_retried" }, retried_by: { id: "gone", started_at: null } }))
    expect(notice()).toBe(`Failed at: Assign to the network team${WHY} It was retried.`)
    expect(document.querySelector("[data-failure] a")).toBe(null)
  })

  it("has the same HTML whatever keeps a run with no reason from being retried", async () => {
    const html = async (over: Partial<RunDetail>) => {
      const client = fixed("failed-hidden", over)
      const screen = await render(<RunPage client={client} runId="failed-hidden" />)
      await expect.element(heading()).toBeVisible()
      const out = document.querySelector("[data-failure]")!.parentElement!.parentElement!.innerHTML.replaceAll(/_r_\w+_|:r\w+:/g, "")
      await screen.unmount()
      return out
    }
    const none = await html({ retry: null })
    expect(await html({ retry: { allowed: false, reason: null } })).toBe(none)
    expect(none).not.toMatch(/retr/i)
  })
})

describe("the retry dialog", () => {
  it("names the step, warns that the record may have changed, and starts on Cancel", async () => {
    const { client } = await open("retryable")
    await retryButton().click()
    await expect.poll(() => dialog().element().textContent).toContain('It starts again at "Assign to the network team", not from the beginning.')
    await expect.poll(() => dialog().element().textContent).toContain("INC-0412 may have changed since the run failed. Conditions before this step aren't checked again. You can retry a run only once.")
    expect(dialog().element().textContent).not.toContain("is published")
    await expect.element(inDialog("Cancel")).toHaveFocus()
    expect(await axeViolations()).toEqual([])
    await userEvent.keyboard("{Escape}")
    await expect.element(dialog()).not.toBeInTheDocument()
    await expect.element(retryButton()).toHaveFocus()
    expect(client.retryKeys).toEqual([])
  })

  it.each([
    ["the failure is after the step", { code: "step_invalid", step: "is_network", exact: false }],
    ["the failed step is hidden", null],
  ] as const)("doesn't name a step when %s", async (_, failure) => {
    await open("retryable", fixed("retryable", { failure }))
    await retryButton().click()
    await expect.poll(() => dialog().element().textContent).toContain("It starts again at the step that failed, not from the beginning.")
    await expect.poll(() => dialog().element().textContent).toContain("Conditions before that step aren't checked again.")
  })

  it("warns about a newer version", async () => {
    const run = sampleRuns().find((r) => r.id === "retryable")!
    await open("retryable", fixed("retryable", { workflow: { ...run.workflow, current_version: 5 } }))
    await retryButton().click()
    await expect.poll(() => dialog().element().textContent).toContain("Version 5 is published. This retry still uses version 4.")
  })

  it("no answer: says so, and Try again sends the same key; closing drops it and reads the run again", async () => {
    const client = createMockRunClient()
    client.fail("retryRun", new Error("no answer"), 3)
    const getRun = vi.spyOn(client, "getRun")
    await open("retryable", client)
    await startRetry()
    await expect.element(page.getByRole("alert")).toHaveTextContent("We couldn't confirm that the retry started. Trying again won't start a second run.")
    await expect.element(inDialog("Try again")).toHaveFocus()
    await inDialog("Try again").click()
    await expect.poll(() => client.retryKeys.length).toBe(2)
    expect(client.retryKeys[1]).toBe(client.retryKeys[0])
    const reads = getRun.mock.calls.length
    await inDialog("Cancel").click()
    await expect.poll(() => getRun.mock.calls.length).toBe(reads + 1)
    await startRetry()
    await expect.poll(() => client.retryKeys.length).toBe(3)
    expect(client.retryKeys[2]).not.toBe(client.retryKeys[0])
  })

  it.each([
    ["already_retried", "The retry didn't start. This run had already been retried.", "already_retried"],
    ["workflow_off", "The retry didn't start. The workflow is switched off.", "workflow_off"],
    ["not_retryable", "The retry didn't start. This run can't be retried.", null],
  ] as const)("409 %s: closes, reads the run again and keeps the refusal", async (code, text, reason) => {
    const client = createMockRunClient()
    const run = sampleRuns().find((r) => r.id === "retryable")!
    let refused = false
    client.getRun = async () => structuredClone(refused ? { ...run, retry: { allowed: false, reason } } : run)
    client.retryRun = async () => {
      refused = true
      throw new RunError(409, code)
    }
    await open("retryable", client)
    await startRetry()
    await expect.element(dialog()).not.toBeInTheDocument()
    await expect.element(page.getByText(text)).toBeVisible()
    expect(await retryButton().query()).toBe(null)
    await expect.element(heading()).toHaveFocus()
  })

  it.each([403, 404])("%i: as for Stop run", async (status) => {
    const client = createMockRunClient()
    client.fail("retryRun", new RunError(status, "refused"))
    await open("retryable", client)
    await startRetry()
    await expect.element(dialog()).not.toBeInTheDocument()
    expect(document.querySelector("[data-failure]")).toBe(null)
  })
})

describe("after a retry", () => {
  it("opens the new run, shows Starting while it has no step, then what the API says", async () => {
    const client = createMockRunClient()
    const { router } = await open("retryable", client)
    await startRetry()
    await expect.poll(() => router.history.location.pathname).toBe("/runs/retryable-retry")
    await expect.element(page.getByText("The new run is starting. Its steps appear here in a few seconds.")).toBeVisible()
    await expect.element(page.getByText("Retry started.")).toBeVisible()
    await expect.element(heading()).toHaveFocus()
    expect(body()).toContain("Starting")
    expect(body()).not.toContain("Status unknown")
    // The worker starts it; the page reads it again by itself.
    client.begin("retryable-retry")
    await expect.element(page.getByText("Update record. Started here after a retry"), { timeout: 5000 }).toBeVisible()
    expect(body()).not.toContain("Starting")
    await expect.element(page.getByRole("link", { name: /^Run of / })).toHaveAttribute("href", "/runs/retryable")
  })

  it("after 20 seconds without a state: Status unknown, No steps yet, and no more reads", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true, advanceTimeDelta: 20 })
    const client = createMockRunClient()
    const getRun = vi.spyOn(client, "getRun")
    await open("retryable", client)
    await startRetry()
    await expect.element(page.getByText("The new run is starting.", { exact: false })).toBeVisible()
    const before = getRun.mock.calls.length
    await vi.advanceTimersByTimeAsync(21_000)
    await expect.element(page.getByText("No steps yet.")).toBeVisible()
    expect(body()).toContain("Status unknown")
    const after = getRun.mock.calls.length
    expect(after - before).toBeGreaterThanOrEqual(9)
    expect(after - before).toBeLessThanOrEqual(11)
    await vi.advanceTimersByTimeAsync(10_000)
    expect(getRun.mock.calls.length).toBe(after)
  })

  it("never says Starting on a page that was loaded", async () => {
    await open("unknown-retry")
    await expect.element(page.getByText("No steps yet.")).toBeVisible()
    expect(body()).not.toContain("Starting")
  })

  it("says it was started by a retry", async () => {
    await open("retry")
    await expect.element(page.getByText("Retry of", { exact: true })).toBeVisible()
    const row = [...document.querySelectorAll("dt")].find((dt) => dt.textContent === "Started by")
    expect(row?.nextElementSibling?.textContent).toBe("Retry")
  })

  it("a deleted first run is plain text", async () => {
    await open("retry", fixed("retry", { retry_of: { id: "gone", started_at: null } }))
    await expect.element(page.getByText("A deleted run")).toBeVisible()
    expect(document.querySelector('a[href="/runs/gone"]')).toBe(null)
  })
})

describe("the first row of a retried run", () => {
  const base = sampleRuns().find((r) => r.id === "retry")!
  const first = base.steps[0]!
  const second = { ...first, key: "notify", label: "Tell the requester", status: "current" as const }
  const ROW = "Started here after a retry"
  const rows = () => [...document.querySelectorAll("ol:not(nav ol) > li")].map((li) => li.textContent ?? "")
  const times = () => body().split(ROW).length - 1

  it.each([
    ["current", {}, "Update record"],
    ["waiting", { waiting_until: "2026-12-10T10:00:00Z" }, "waiting until"],
    ["done", { status: "done" as const }, "Update record"],
    ["failed", { status: "failed" as const }, "Update record"],
    ["stopped", { status: "stopped" as const }, "Stopped here"],
  ])("says it started there while the step is %s, and on no other row", async (_name, over, usual) => {
    await open("retry", fixed("retry", { steps: [{ ...first, ...over }, second] }))
    await expect.poll(() => rows().length).toBe(2)
    expect(rows()[0]!.toLowerCase()).toContain(usual.toLowerCase())
    expect(rows()[0]).toContain(`. ${ROW}`)
    expect(times()).toBe(1)
  })

  it.each([
    ["earlier steps are not recorded", { earlier_steps_missing: true }],
    ["the steps are hidden", { steps: [], further_steps_hidden: true }],
  ])("says it nowhere when %s", async (_name, over) => {
    await open("retry", fixed("retry", over))
    await expect.poll(() => rows().length).toBeGreaterThan(0)
    expect(times()).toBe(0)
  })
})

describe("answers that come late or not at all", () => {
  it("leaving the page while the retry is being sent is not undone by the answer", async () => {
    const client = createMockRunClient()
    const real = client.retryRun.bind(client)
    let answer = () => {}
    const held = new Promise<void>((resolve) => (answer = resolve))
    client.retryRun = async (id, key) => {
      await held
      return real(id, key)
    }
    const { router } = await open("waiting", client)
    router.history.push(path("retryable"))
    await startRetry()
    router.history.back()
    await expect.poll(() => router.history.location.pathname).toBe(path("waiting"))
    answer()
    await new Promise((r) => setTimeout(r, 500))
    expect(router.history.location.pathname).toBe(path("waiting"))
  })

  it("one read that never answers doesn't stop the re-reading", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true, advanceTimeDelta: 20 })
    const client = createMockRunClient()
    await open("retryable", client)
    await startRetry()
    await expect.element(page.getByText("The new run is starting.", { exact: false })).toBeVisible()
    const real = client.getRun.bind(client)
    let reads = 0
    client.getRun = (id) => (reads++ === 0 ? new Promise(() => {}) : real(id))
    await vi.advanceTimersByTimeAsync(3000)
    client.begin("retryable-retry")
    await vi.advanceTimersByTimeAsync(18_000)
    expect(reads).toBeGreaterThan(1)
    expect(body()).not.toContain("Starting")
    expect(body()).not.toContain("Status unknown")
  })
})

describe("the ticket card: earlier attempts", () => {
  const WORKFLOW = { key: "w", name: "Network incident escalation" }
  const run = (id: string, over: Partial<Run> = {}): Run => ({ id, workflow: WORKFLOW, state: "failed", result: null, can_open: true, retry_of: null, started_at: "2026-12-08T09:14:00Z", ...over })
  const CHAIN = [run("c", { state: "running", retry_of: "b", started_at: "2026-12-08T11:00:00Z" }), run("b", { retry_of: "a", started_at: "2026-12-08T10:20:00Z" }), run("a")]
  const card = async (list: Run[], pageSize?: number) => {
    await render(<RunsCard client={createMockRunClient({ list, ...(pageSize ? { pageSize } : {}) })} entity="incident" id="r" runPath={path} />)
    await expect.element(page.getByRole("region", { name: "Workflows" }).getByRole("listitem").first()).toBeVisible()
  }
  const items = () => [...document.querySelectorAll("section > ul > li")]
  const earlier = () => [...document.querySelectorAll("section > ul > li ul > li")].map((li) => li.textContent)

  it("a chain is one flat list under the newest run, newest first, with times and links", async () => {
    await card(CHAIN)
    expect(items().length).toBe(1)
    await expect.element(page.getByRole("list", { name: "Earlier attempts" })).toBeVisible()
    expect(earlier()).toEqual([expect.stringMatching(/10:20|11:20/), expect.stringMatching(/9:14|10:14/)])
    expect(document.querySelectorAll("li ul ul").length).toBe(0)
    await expect.element(page.getByRole("link", { name: /^View run: Network incident escalation, earlier attempt, / }).first()).toHaveAttribute("href", "/runs/b")
    expect(await axeViolations()).toEqual([])
  })

  it("other staff: Earlier attempt on each row, with no label, time or link", async () => {
    await card(CHAIN.map((r) => ({ ...r, can_open: false, started_at: null })))
    expect(earlier()).toEqual(["Earlier attemptFailed", "Earlier attemptFailed"])
    expect(body()).not.toContain("Earlier attempts")
    expect(document.querySelector("a")).toBe(null)
    expect(document.querySelector("ul ul")!.hasAttribute("aria-labelledby")).toBe(false)
  })

  it("says why only under the newest run, when it failed", async () => {
    await card([run("b", { retry_of: "a", can_open: false, started_at: null }), run("a", { can_open: false, started_at: null })])
    expect(body().match(/A tenant admin can see why\./g)).toHaveLength(1)
  })

  it("attempts on different pages of the list stay rows of their own", async () => {
    await card(CHAIN, 1)
    await expect.poll(() => items().length).toBe(3)
    expect(earlier()).toEqual([])
  })
})

describe("retry through the API client", () => {
  it("sends the key it is given", async () => {
    const api = fakeApi().api
    const retry = vi.fn(async () => sampleRuns()[0]!)
    Object.assign(api.workflowRuns, { retry })
    await createRunClient(api).retryRun("r1", "k1")
    expect(retry).toHaveBeenCalledWith("r1", { idempotencyKey: "k1" })
  })
})
