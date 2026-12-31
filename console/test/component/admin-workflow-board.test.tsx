// TICK-1970 (S88), PR 4: the board at /admin/workflows/$key/board (specs TICK-1655 section 6), the count of failed
// runs in the workflow list, and who gets the links.
import { describe, expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"
import { NavaProblem, type WorkflowBoard, type WorkflowBoardCard, type WorkflowBoardCardList, type WorkflowDefinitionSummary } from "@nava/sdk"

import { axeViolations, fakeApi, FULFILLER_TYPE, ME, renderApp, type FakeOver } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

const TENANT_ADMIN = { group_paths: [{ id: "g0", path: "admins" }] }
const AUDITOR = { group_paths: [{ id: "g2", path: "auditors" }] }

const n = (count: number) => ({ count, not_all_counted: false })
const CAPPED = { count: null, not_all_counted: true }
const step = (id: string, label: string | null, runs: ReturnType<typeof n> | typeof CAPPED, over: Partial<WorkflowBoard["steps"][number]> = {}) => ({ id, key: `key_${id}`, label, in_current_version: true, version: 4, runs, ...over })

const BOARD: WorkflowBoard = {
  workflow: { key: "escalation", name: "Network incident escalation", current_version: 4 },
  failed: n(3),
  steps: [step("s1", "Is it a network incident?", n(0)), step("s2", null, n(2)), step("s3", "Wait two days", CAPPED), step("old", "Notify the site lead", n(2), { in_current_version: false, version: 3 })],
  hidden: n(5),
}

const run = (number: string, over: Partial<WorkflowBoardCard> = {}): WorkflowBoardCard => ({
  id: `run-${number}`,
  record: { entity: "incident", id: `rec-${number}`, number, title: `Title of ${number}` },
  state: "failed",
  needs_attention: false,
  since: null,
  ended_at: "2026-12-04T13:20:00Z",
  failure: { code: "validation", step: "assign", label: "Assign to the network team", exact: true },
  ...over,
})
const open = (number: string, over: Partial<WorkflowBoardCard> = {}) => run(number, { state: "waiting", ended_at: null, failure: null, since: "2026-12-06T08:02:00Z", ...over })

const CARDS: Record<string, WorkflowBoardCard[]> = {
  failed: [run("INC-0377"), run("INC-0390", { failure: { code: "other", step: "escalate", label: null, exact: false } }), run("INC-0396", { failure: null }), run("INC-0397", { ended_at: null, failure: null })],
  s3: [open("INC-0398"), open("INC-0405", { needs_attention: true, state: "running" })],
  hidden: [open("INC-0399", { state: "running", since: null, record: { entity: "incident", id: "r9", number: "INC-0399", title: null } })],
}

interface Calls {
  board: Array<number | undefined>
  runs: Array<{ runs: string; version?: number | undefined; cursor?: string | undefined }>
}

interface Over {
  me?: FakeOver["me"]
  types?: FakeOver["types"]
  board?: (version?: number) => Promise<WorkflowBoard> | WorkflowBoard
  runs?: (runs: string, cursor?: string) => Promise<WorkflowBoardCardList> | WorkflowBoardCardList
  rows?: WorkflowDefinitionSummary[]
}

async function start(path = "/admin/workflows/escalation/board", over: Over = {}) {
  const calls: Calls = { board: [], runs: [] }
  const { api } = fakeApi({ me: over.me ?? TENANT_ADMIN, types: over.types ?? [] })
  api.workflows = {
    ...api.workflows,
    list: async () => ({ items: over.rows ?? [] }),
    board: async (_key, o) => {
      calls.board.push(o?.version)
      return over.board ? over.board(o?.version) : BOARD
    },
    boardRuns: async (_key, runs, o) => {
      calls.runs.push({ runs, version: o?.version, cursor: o?.cursor })
      return over.runs ? over.runs(runs, o?.cursor) : { items: CARDS[runs] ?? [] }
    },
  }
  await renderApp(api, path)
  return calls
}

const tabs = () => [...document.querySelectorAll('[role="tab"]')]
const tabTexts = () => tabs().map((t) => t.textContent)
const selected = () => tabs().find((t) => t.getAttribute("aria-selected") === "true")?.textContent
const panel = () => document.querySelector('[role="tabpanel"]')
const cards = () => [...(panel()?.querySelectorAll("li") ?? [])].map((li) => [...li.querySelectorAll("p")].map((p) => p.textContent))
const tab = (name: string | RegExp) => page.getByRole("tab", { name })
const problem = (status: number) => new NavaProblem({ status, code: "x", title: "x", detail: "" })

describe("the board", () => {
  it("opens on Failed, with each entry's count and each failed run's line", async () => {
    const calls = await start()
    await expect.element(page.getByRole("heading", { level: 1 })).toHaveTextContent("Network incident escalation")
    expect(tabTexts()).toEqual(["Failed3", "Is it a network incident?0", "key_s22", "Wait two daysNot all counted", "Hidden step5", "Notify the site leadVersion 32"])
    expect(selected()).toBe("Failed3")
    await expect.poll(() => cards().length).toBe(4)
    expect(cards()).toEqual([
      ["INC-0377Title of INC-0377", expect.stringMatching(/^Failed Dec 4, \d\d:20 at Assign to the network team$/)],
      ["INC-0390Title of INC-0390", expect.stringMatching(/^Failed Dec 4, \d\d:20 at or after escalate$/)],
      ["INC-0396Title of INC-0396", expect.stringMatching(/^Failed Dec 4, \d\d:20$/)],
      ["INC-0397Title of INC-0397", "Failed"],
    ])
    await expect.element(page.getByRole("link", { name: "View run: INC-0377" })).toHaveAttribute("href", "/admin/workflow-runs/run-INC-0377")
    expect(document.body.textContent).toContain("Only records you can open are counted.")
    expect(document.body.textContent).toContain("Not in the current version")
    expect(calls.runs).toEqual([{ runs: "failed", version: undefined, cursor: undefined }])
    expect(await axeViolations()).toEqual([])
  })

  it("lists a step's runs, says when not all were counted, and puts the step in the address", async () => {
    const calls = await start()
    await tab(/Wait two days/).click()
    await expect.poll(() => cards().length).toBe(2)
    expect(cards()).toEqual([
      ["INC-0398Title of INC-0398", expect.stringMatching(/^Waiting since Dec 6, \d\d:02$/)],
      ["INC-0405Title of INC-0405Needs attention", expect.stringMatching(/^Running since Dec 6, /)],
    ])
    expect(panel()!.textContent).toContain("Not all runs on this step were counted")
    expect(panel()!.textContent).not.toContain("+")
    expect(calls.runs.at(-1)!.runs).toBe("s3")
    await expect.element(tab(/Wait two days/)).toHaveAttribute("aria-selected", "true")
  })

  it("groups the hidden runs, without a title the reader may not see", async () => {
    await start("/admin/workflows/escalation/board?runs=hidden")
    await expect.poll(() => cards()).toEqual([["INC-0399", "Running"]])
    expect(panel()!.textContent).toContain("These runs are on steps that depend on information you can't see.")
    expect(selected()).toBe("Hidden step5")
  })

  it.each(["nowhere", "hidden"])("opens Failed for %s, which is no entry of this board", async (runs) => {
    const calls = await start(`/admin/workflows/escalation/board?runs=${runs}`, { board: () => ({ ...BOARD, hidden: null }) })
    await expect.poll(() => selected()).toBe("Failed3")
    expect(calls.runs.map((c) => c.runs)).toEqual(["failed"])
    expect(document.body.textContent).not.toContain("Hidden step")
  })

  it("reads the next page with its cursor", async () => {
    const calls = await start(undefined, { runs: (_r, cursor) => (cursor ? { items: [run("INC-2")] } : { items: [run("INC-1")], next_cursor: "c1" }) })
    await page.getByRole("button", { name: "Load more" }).click()
    await expect.poll(() => cards().length).toBe(2)
    expect(calls.runs.at(-1)).toEqual({ runs: "failed", version: undefined, cursor: "c1" })
    expect(page.getByRole("button", { name: "Load more" }).query()).toBe(null)
  })

  it("keeps the runs it has when the next page can't be read", async () => {
    await start(undefined, { runs: (_r, cursor) => (cursor ? Promise.reject(new TypeError("Failed to fetch")) : { items: [run("INC-1")], next_cursor: "c1" }) })
    await page.getByRole("button", { name: "Load more" }).click()
    await expect.element(page.getByText("We couldn't load more runs. Try again.")).toBeVisible()
    expect(cards().length).toBe(1)
    await expect.element(page.getByRole("button", { name: "Load more" })).toBeEnabled()
  })

  it("filters by version, for the counts and the runs", async () => {
    const calls = await start()
    const version = page.getByRole("combobox", { name: "Version" })
    await expect.element(version).toBeVisible()
    expect([...(version.element() as HTMLSelectElement).options].map((o) => o.text)).toEqual(["All versions", "Version 4", "Version 3", "Version 2", "Version 1"])
    await version.selectOptions("3")
    await expect.poll(() => calls.board.at(-1)).toBe(3)
    await expect.poll(() => calls.runs.at(-1)).toEqual({ runs: "failed", version: 3, cursor: undefined })
  })

  it("shows all versions for a version the workflow doesn't have", async () => {
    const calls = await start("/admin/workflows/escalation/board?version=99", { board: (v) => (v ? Promise.reject(problem(404)) : BOARD) })
    await expect.poll(() => selected()).toBe("Failed3")
    expect(calls.board).toEqual([99, undefined])
  })

  it("is worked with the arrows and Enter, as tabs", async () => {
    const calls = await start()
    await expect.poll(() => tabs().length).toBe(6)
    ;(tabs()[0] as HTMLElement).focus()
    await userEvent.keyboard("{ArrowDown}{ArrowDown}")
    expect(document.activeElement?.textContent).toBe("key_s22")
    expect(selected()).toBe("Failed3")
    expect(calls.runs.length).toBe(1)
    await userEvent.keyboard("{Enter}")
    await expect.poll(() => selected()).toBe("key_s22")
    await expect.element(page.getByText("No open runs on this step.")).toBeVisible()
    await userEvent.keyboard("{ArrowUp}{ArrowUp}{ArrowUp}")
    expect(document.activeElement?.textContent).toBe("Notify the site leadVersion 32")
    expect(tabs().filter((t) => (t as HTMLElement).tabIndex === 0).length).toBe(1)
  })

  it("says there are no failed runs, and that none is open either", async () => {
    await start(undefined, { board: () => ({ ...BOARD, failed: n(0), hidden: null, steps: [step("s1", "Ask", n(0))] }), runs: () => ({ items: [] }) })
    await expect.element(page.getByRole("heading", { name: "No failed runs" })).toBeVisible()
    await expect.element(page.getByText("No runs are open either.", { exact: false })).toBeVisible()
  })

  it("says nothing about open runs when some are open", async () => {
    await start(undefined, { runs: () => ({ items: [] }) })
    await expect.element(page.getByRole("heading", { name: "No failed runs" })).toBeVisible()
    expect(document.body.textContent).not.toContain("No runs are open either")
  })

  it("shows that it is loading", async () => {
    await start(undefined, { board: () => new Promise(() => {}) })
    await expect.element(page.getByRole("status", { name: "Loading the board" })).toBeVisible()
  })

  it.each([
    ["a step", "s3", "Not all runs on this step were counted, because there are too many."],
    ["the hidden steps", "hidden", "Not all runs on these steps were counted, because there are too many."],
    ["Failed", "failed", "Not all failed runs were counted, because there are too many."],
  ])("points %s to Load more only while the button is there", async (_, runs, note) => {
    await start(`/admin/workflows/escalation/board?runs=${runs}`, {
      board: () => ({ ...BOARD, failed: CAPPED, hidden: CAPPED }),
      runs: (_r, cursor) => (cursor ? { items: [run("INC-2")] } : { items: [run("INC-1")], next_cursor: "c1" }),
    })
    await expect.element(page.getByText(`${note} Load more to see the rest.`, { exact: true })).toBeVisible()
    await page.getByRole("button", { name: "Load more" }).click()
    await expect.element(page.getByText(note, { exact: true })).toBeVisible()
    expect(document.body.textContent).not.toContain("Load more")
  })

  it.each(["failed", "s3", "hidden"])("says nothing about counting on an empty list (%s)", async (runs) => {
    await start(`/admin/workflows/escalation/board?runs=${runs}`, { board: () => ({ ...BOARD, failed: CAPPED, hidden: CAPPED }), runs: () => ({ items: [] }) })
    await expect.poll(() => panel()?.querySelector("[role=status]")).toBe(null)
    await expect.poll(() => panel()?.textContent).toMatch(/No (failed|open) runs/)
    expect(panel()!.textContent).not.toMatch(/counted|too many|Load more/)
  })

  it("has its own words for hidden steps without a run", async () => {
    await start("/admin/workflows/escalation/board?runs=hidden", { runs: () => ({ items: [] }) })
    await expect.element(page.getByText("No open runs on steps that depend on information you can't see.")).toBeVisible()
    expect(panel()!.textContent).not.toContain("These runs are on steps")
  })

  const focused = () => document.activeElement?.getAttribute("aria-label") ?? document.activeElement?.textContent

  it.each([
    ["with a page after it", "c2"],
    ["as the last page", undefined],
  ])("moves the focus to the first new run after Load more, %s", async (_, after) => {
    await start(undefined, { runs: (_r, cursor) => (cursor ? { items: [run("INC-2"), run("INC-3")], ...(after ? { next_cursor: after } : {}) } : { items: [run("INC-1")], next_cursor: "c1" }) })
    await expect.element(page.getByRole("button", { name: "Load more" })).toBeVisible()
    ;(page.getByRole("button", { name: "Load more" }).element() as HTMLElement).focus()
    await userEvent.keyboard("{Enter}")
    await expect.poll(focused).toBe("View run: INC-2")
  })

  const failsOnce = <T,>(then: T) => {
    let calls = 0
    return () => (calls++ === 0 ? Promise.reject(new TypeError("Failed to fetch")) : Promise.resolve(then))
  }
  const tryAgain = async () => {
    await expect.element(page.getByRole("button", { name: "Try again" })).toBeVisible()
    ;(page.getByRole("button", { name: "Try again" }).element() as HTMLElement).focus()
    await userEvent.keyboard("{Enter}")
  }

  it.each([
    ["the board", { board: failsOnce(BOARD) }],
    ["the runs", { runs: failsOnce({ items: [run("INC-1")] }) }],
  ])("moves the focus to the list's heading after Try again for %s", async (_, over) => {
    await start(undefined, over)
    await tryAgain()
    await expect.poll(() => cards().length).toBeGreaterThan(0)
    expect(document.activeElement?.tagName).toBe("H2")
    expect(focused()).toBe("Failed runs")
  })

  it.each([
    ["the board", { board: () => Promise.reject(new TypeError("Failed to fetch")) }],
    ["the runs", { runs: () => Promise.reject(new TypeError("Failed to fetch")) }],
  ])("keeps the focus on Try again when %s still can't be read", async (_, over) => {
    await start(undefined, over)
    await tryAgain()
    await new Promise((r) => setTimeout(r, 200))
    expect(focused()).toBe("Try again")
  })

  it.each(["another entry", "another version"])("leaves the focus where it is when %s is chosen after a failed Try again", async (what) => {
    let broken = true
    const calls = await start(undefined, { runs: () => (broken ? Promise.reject(new TypeError("Failed to fetch")) : { items: [run("INC-1")] }) })
    await tryAgain()
    await expect.poll(() => calls.runs.length).toBe(2)
    await expect.element(page.getByRole("button", { name: "Try again" })).toBeVisible()
    broken = false
    let chosen: HTMLElement
    if (what === "another entry") {
      chosen = tabs()[1] as HTMLElement
      chosen.focus()
      await userEvent.keyboard("{Enter}")
    } else {
      chosen = page.getByRole("combobox", { name: "Version" }).element() as HTMLElement
      chosen.focus()
      await page.getByRole("combobox", { name: "Version" }).selectOptions("3")
    }
    await expect.poll(() => cards().length).toBeGreaterThan(0)
    expect(document.activeElement?.tagName).not.toBe("H2")
    if (what === "another entry") expect(document.activeElement).toBe(chosen)
  })

  it("says these runs, not the board, when only one entry's runs fail", async () => {
    await start(undefined, { runs: () => Promise.reject(new TypeError("Failed to fetch")) })
    await expect.element(page.getByRole("heading", { name: "We couldn't load these runs" })).toBeVisible()
    expect(document.body.textContent).not.toContain("couldn't load the board")
    expect(tabs().length).toBe(6)
  })

  it.each([
    ["the board", { board: vi.fn<() => Promise<WorkflowBoard>>().mockRejectedValueOnce(new TypeError("Failed to fetch")).mockResolvedValue(BOARD) }],
    ["the runs", { runs: vi.fn<() => Promise<WorkflowBoardCardList>>().mockRejectedValueOnce(new TypeError("Failed to fetch")).mockResolvedValue({ items: [run("INC-1")] }) }],
  ])("says it could not load %s, and tries again", async (_, over) => {
    await start(undefined, over)
    await expect.element(page.getByRole("heading", { name: /We couldn't load (the board|these runs)/ })).toBeVisible()
    await page.getByRole("button", { name: "Try again" }).click()
    await expect.poll(() => cards().length).toBeGreaterThan(0)
  })

  it("is the refusal page for staff the API refuses, and Not found for an unknown workflow", async () => {
    await start(undefined, { me: ME, board: () => Promise.reject(problem(403)) })
    await expect.element(page.getByTestId("state-forbidden")).toBeVisible()
    expect(tabs().length).toBe(0)
  })

  it("is Not found, with the way back to the list, for an unknown workflow", async () => {
    await start(undefined, { board: () => Promise.reject(problem(404)) })
    await expect.element(page.getByTestId("state-not-found")).toBeVisible()
    await expect.element(page.getByRole("main").getByText("Back to workflows")).toHaveAttribute("href", "/admin/workflows")
  })

  it("gives a tenant admin the link into the builder, and the ticket's only with the workspace", async () => {
    await start(undefined, { types: [FULFILLER_TYPE] })
    await expect.element(page.getByRole("link", { name: "INC-0377" })).toHaveAttribute("href", "/workspace/tickets/incident/rec-INC-0377")
    expect(document.querySelector('a[href="/admin/workflows/escalation"]')).not.toBe(null)
  })

  it("gives an auditor the runs, with no link into the builder and no Retry", async () => {
    await start(undefined, { me: AUDITOR, types: [] })
    await expect.poll(() => cards().length).toBe(4)
    expect(document.querySelector('a[href="/admin/workflows/escalation"]')).toBe(null)
    expect(document.querySelector('a[href^="/workspace/tickets/"]')).toBe(null)
    expect(document.body.textContent).not.toContain("Retry")
  })

  it("is one column below 768px: the entries, then the runs", async () => {
    await page.viewport(600, 900)
    try {
      await start()
      await expect.poll(() => cards().length).toBe(4)
      const list = document.querySelector('[role="tablist"]')!.getBoundingClientRect()
      expect(panel()!.getBoundingClientRect().top).toBeGreaterThanOrEqual(list.bottom)
    } finally {
      await page.viewport(1280, 720)
    }
  })
})

const row = (key: string, name: string, over: Partial<WorkflowDefinitionSummary> = {}): WorkflowDefinitionSummary => ({
  key,
  name,
  entity: "incident",
  enabled: true,
  current_version: 2,
  published_at: "2026-12-02T10:00:00Z",
  trigger: { on: "record.created" },
  draft: null,
  failed_runs: n(0),
  ...over,
})
const ROWS = [row("escalation", "Escalation", { failed_runs: n(3) }), row("loan", "Loan check", { failed_runs: CAPPED }), row("starter", "Starter", { current_version: 0, published_at: null, draft: { base_version: 0, updated_at: "2026-12-02T10:00:00Z" }, failed_runs: null })]
const failedCells = () => [...document.querySelectorAll("tbody tr")].map((tr) => tr.querySelectorAll("td")[3]!.textContent)

describe("the workflow list", () => {
  it("shows the count of failed runs, Not all counted, and a dash for a draft", async () => {
    await start("/admin/workflows", { rows: ROWS })
    await expect.element(page.getByText("Failed runs", { exact: true })).toBeVisible()
    await expect.poll(failedCells).toEqual(["3", "Not all counted", "–"])
  })

  it("opens the board from See runs in a tenant admin's row menu, only for a published workflow", async () => {
    await start("/admin/workflows", { rows: ROWS })
    await page.getByRole("button", { name: /Starter/ }).last().click()
    await expect.element(page.getByRole("menuitem", { name: "See runs" })).toHaveAttribute("aria-disabled", "true")
    await userEvent.keyboard("{Escape}")
    // The first menu is still closing: opening the second now would leave two "See runs".
    await expect.poll(() => page.getByRole("menuitem").elements().length).toBe(0)
    await page.getByRole("button", { name: /Escalation/ }).last().click()
    await page.getByRole("menuitem", { name: "See runs" }).click()
    await expect.poll(() => tabs().length).toBe(6)
  })

  it("opens the board from an auditor's row", async () => {
    await start("/admin/workflows", { me: AUDITOR, rows: ROWS.slice(0, 1) })
    await page.getByRole("button", { name: "See runs" }).click()
    await expect.poll(() => tabs().length).toBe(6)
  })

  it("gives other staff no link to a board or a run", async () => {
    const { api } = fakeApi({ me: ME, types: [] })
    api.workflows = {} as typeof api.workflows
    api.workflows.list = async () => Promise.reject(problem(403))
    await renderApp(api, "/admin/workflows")
    await expect.element(page.getByTestId("state-forbidden")).toBeVisible()
    expect(document.body.textContent).not.toContain("See runs")
    expect(document.querySelector('a[href*="/board"], a[href*="/workflow-runs/"]')).toBe(null)
  })
})
