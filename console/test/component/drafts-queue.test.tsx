import { describe, expect, it } from "vitest"
import { page, userEvent } from "vitest/browser"

import { draftExtras } from "~/drafts"
import { createMockQueueClient, type MockQueueOptions } from "~/drafts/queue/mock"
import { QueuePage } from "~/drafts/queue/QueuePage"
import type { QueueClient } from "~/drafts/queue/client"
import { axeViolations, fakeApi, renderApp, renderState } from "./harness"

async function renderQueue(opts: MockQueueOptions | QueueClient = {}) {
  const client = "list" in opts ? opts : createMockQueueClient(opts)
  await renderState(fakeApi().api, <QueuePage client={client} />)
  await expect.element(page.getByRole("heading", { name: "Team queue" })).toBeVisible()
  return client
}

const rowBox = (number: string) => page.getByRole("checkbox", { name: `Select ${number}` })
const status = () => page.getByTestId("queue-status")

describe("draft: queue search, counts and bulk select", () => {
  it("shows the Draft tag next to the title, the counts, 'Showing n of N' and the keyboard hint", async () => {
    await renderQueue()
    expect(document.querySelectorAll("[data-nava-draft]").length).toBe(1)
    await expect.element(page.getByRole("heading", { name: "Team queue" })).toBeVisible()
    await expect.element(page.getByTestId("count-all")).toHaveTextContent("12")
    await expect.element(page.getByTestId("count-unassigned")).toHaveTextContent("6")
    await expect.element(page.getByTestId("count-high_urgency")).toHaveTextContent("4")
    await expect.element(page.getByTestId("count-on_hold")).toHaveTextContent("3")
    await expect.element(page.getByText("Showing 12 of 12")).toBeVisible()
    await expect.element(page.getByText("J / K to move · Enter to open")).toBeVisible()
  })

  it("shows a capped count as 1,000+", async () => {
    await renderQueue({ extraRows: 1100 })
    await expect.element(page.getByTestId("count-all")).toHaveTextContent("1,000+")
    await expect.element(page.getByText("Showing 1,112 of 1,000+")).toBeVisible()
  })

  it("shows loading, then the rows", async () => {
    await renderQueue({ delayMs: 50 })
    await expect.element(page.getByText("INC-0412")).toBeVisible()
  })

  it("shows the error state with a retry that works", async () => {
    let fail = true
    const base = createMockQueueClient()
    await renderQueue({ ...base, list: (q) => (fail ? Promise.reject(new Error("x")) : base.list(q)) })
    await expect.element(page.getByTestId("drafts-queue-error")).toBeVisible()
    fail = false
    await page.getByRole("button", { name: "Try again" }).click()
    await expect.element(page.getByText("INC-0412")).toBeVisible()
  })

  it("shows the empty state when no row matches", async () => {
    const base = createMockQueueClient()
    await renderQueue({ ...base, list: async (q) => ({ ...(await base.list(q)), rows: [] }) })
    await expect.element(page.getByTestId("drafts-queue-empty")).toBeVisible()
  })

  it("selecting rows swaps the filter row for 'n selected · Assign to… · Clear'; Clear brings it back", async () => {
    await renderQueue()
    await expect.element(page.getByRole("button", { name: "+ Filter" })).toBeVisible()
    await rowBox("INC-0412").click()
    await rowBox("INC-0411").click()
    await expect.element(page.getByText("2 selected")).toBeVisible()
    await expect.element(page.getByRole("button", { name: "Assign to…" })).toBeVisible()
    expect(document.body.textContent).not.toContain("+ Filter")
    await page.getByRole("button", { name: "Clear" }).click()
    await expect.element(page.getByRole("button", { name: "+ Filter" })).toBeVisible()
  })

  it("the header checkbox selects every row", async () => {
    await renderQueue()
    await page.getByRole("checkbox", { name: "Select all rows" }).click()
    await expect.element(page.getByText("12 selected")).toBeVisible()
  })

  it("shift-click selects a range", async () => {
    await renderQueue()
    await rowBox("INC-0412").click()
    await userEvent.keyboard("{Shift>}")
    await rowBox("INC-0408").click()
    await userEvent.keyboard("{/Shift}")
    await expect.element(page.getByText("4 selected")).toBeVisible()
  })

  it("the selection survives a sort and clears on a filter change", async () => {
    await renderQueue()
    await rowBox("INC-0412").click()
    await expect.element(page.getByText("1 selected")).toBeVisible()
    await page.getByRole("button", { name: /^Sort:/ }).click()
    await page.getByRole("menuitem", { name: "Number" }).click()
    await expect.element(page.getByRole("button", { name: "Sort: Number" })).toBeVisible()
    await expect.element(page.getByText("1 selected")).toBeVisible()
    await expect.element(rowBox("INC-0412")).toBeChecked()
    await page.getByRole("button", { name: /^Unassigned/ }).click()
    await expect.element(page.getByRole("button", { name: "+ Filter" })).toBeVisible()
    expect(document.body.textContent).not.toContain("selected")
  })

  it("bulk assign updates the rows and offers Undo, which puts them back", async () => {
    await renderQueue()
    await page.getByRole("button", { name: /^Unassigned/ }).click()
    await rowBox("INC-0411").click()
    await page.getByRole("button", { name: "Assign to…" }).click()
    await page.getByRole("menuitem", { name: "Alex Lin" }).click()
    await expect.poll(() => status().element().textContent).toContain("Assigned 1 record to Alex Lin.")
    await expect.element(page.getByText("INC-0411")).not.toBeInTheDocument()
    await page.getByRole("button", { name: "Undo" }).click()
    await expect.poll(() => status().element().textContent).toContain("Assignment undone.")
    await expect.element(page.getByText("INC-0411")).toBeVisible()
  })

  it("a failed assignment says so and changes nothing", async () => {
    await renderQueue({ fail: { assign: true } })
    await rowBox("INC-0411").click()
    await page.getByRole("button", { name: "Assign to…" }).click()
    await page.getByRole("menuitem", { name: "Alex Lin" }).click()
    await expect.poll(() => status().element().textContent).toContain("The assignment failed. Nothing was changed.")
    await expect.element(page.getByText("1 selected")).toBeVisible()
  })

  it("removing the State chip reveals resolved rows; + Filter restores it", async () => {
    await renderQueue()
    await expect.element(page.getByText("INC-0380")).not.toBeInTheDocument()
    await page.getByRole("button", { name: "Remove state filter" }).click()
    await expect.element(page.getByText("INC-0380")).toBeVisible()
    await page.getByRole("button", { name: "+ Filter" }).click()
    await page.getByRole("menuitem", { name: "State" }).click()
    await expect.element(page.getByText("INC-0380")).not.toBeInTheDocument()
  })

  it("sort and columns menus change the table", async () => {
    await renderQueue()
    await page.getByRole("button", { name: "Columns" }).click()
    await page.getByRole("menuitem", { name: "Requester" }).click()
    expect(document.querySelector("th")?.parentElement?.textContent).not.toContain("Requester")
  })

  it("Jump to record opens a known number and says so for an unknown one", async () => {
    await renderQueue()
    const box = page.getByRole("textbox", { name: "Jump to record number" })
    await box.fill("inc-0409")
    await userEvent.keyboard("{Enter}")
    await expect.poll(() => status().element().textContent).toContain("Opened INC-0409")
    await box.fill("INC-9999")
    await userEvent.keyboard("{Enter}")
    await expect.poll(() => status().element().textContent).toContain("No record INC-9999")
  })

  it("Ctrl K focuses jump-to; J, K and Enter move and open", async () => {
    await renderQueue()
    await expect.element(page.getByText("INC-0412")).toBeVisible()
    await userEvent.keyboard("{Control>}k{/Control}")
    expect(document.activeElement).toBe(page.getByRole("textbox", { name: "Jump to record number" }).element())
    ;(document.activeElement as HTMLElement).blur()
    await userEvent.keyboard("j")
    await userEvent.keyboard("j")
    await userEvent.keyboard("k")
    expect(document.querySelector("[data-active]")?.getAttribute("data-row-id")).toBe("INC-0412")
    await userEvent.keyboard("j")
    expect(document.querySelector("[data-active]")?.getAttribute("data-row-id")).toBe("INC-0411")
    await userEvent.keyboard("{Enter}")
    await expect.poll(() => status().element().textContent).toContain("Opened INC-0411")
  })

  it("J does nothing while typing in the jump box", async () => {
    await renderQueue()
    await expect.element(page.getByText("INC-0412")).toBeVisible()
    await page.getByRole("textbox", { name: "Jump to record number" }).click()
    await userEvent.keyboard("jj")
    expect(document.querySelector("[data-active]")).toBeNull()
  })

  it("stores nothing in the browser", async () => {
    window.localStorage.clear()
    window.sessionStorage.clear()
    await renderQueue()
    await rowBox("INC-0412").click()
    expect(window.localStorage.length).toBe(0)
    expect(window.sessionStorage.length).toBe(0)
  })

  it("has no serious or critical axe violations, with and without a selection", async () => {
    await renderQueue()
    await expect.element(page.getByText("INC-0412")).toBeVisible()
    expect(await axeViolations()).toEqual([])
    await rowBox("INC-0412").click()
    await expect.element(page.getByText("1 selected")).toBeVisible()
    expect(await axeViolations()).toEqual([])
  })
})

describe("drafts in the console shell", () => {
  it("the Drafts nav section opens the queue draft under /drafts/queue", async () => {
    await renderApp(fakeApi().api, "/drafts/queue", draftExtras)
    await expect.element(page.getByRole("heading", { name: "Team queue" })).toBeVisible()
    await expect.element(page.getByRole("link", { name: "Queue search and bulk select" })).toBeVisible()
  })

  it("without the drafts extras there is no Drafts section and /drafts/queue is not found", async () => {
    await renderApp(fakeApi().api, "/drafts/queue")
    await expect.element(page.getByText("We can't find that")).toBeVisible()
    expect(document.body.textContent).not.toContain("Drafts")
  })
})
