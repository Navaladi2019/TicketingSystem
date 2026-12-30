// TICK-1903 (S87), PR 6: a start on a date says which day, in the list, the builder and the check page
// (Stitch "List, starts on a date" eaef5fd310df4bf493b9845a388ee8b6).
import { describe, expect, it } from "vitest"
import { page } from "vitest/browser"

import { axeViolations, fakeApi, renderState } from "./harness"
import { BuilderPage } from "~/admin/workflows/BuilderPage"
import { readBody, writeBody } from "~/admin/workflows/model"
import { WorkflowsPage } from "~/admin/workflows/WorkflowsPage"
import { createMockWorkflowClient, type MockWorkflowClient } from "./workflows-fake/mock"

const DUE = "Contract end date is due"
const STARTS: Array<[string, string]> = [
  ["P0D", DUE],
  ["+P0D", DUE],
  ["-P0D", DUE],
  ["-P1D", "1 day before Contract end date"],
  ["-P30D", "30 days before Contract end date"],
  ["P1D", "1 day after Contract end date"],
  ["+P1D", "1 day after Contract end date"],
  ["P7D", "7 days after Contract end date"],
  ["-P3650D", "3,650 days before Contract end date"],
]
/** The builder names a start it can't read without claiming a day. */
const INVALID: Array<[string | undefined]> = [["P1W"], ["P3651D"], ["-P01D"], [""], [undefined]]

/** A new "A date is due" draft with its offset set as the API would allow or keep it. */
async function dated(client: MockWorkflowClient, offset: string | undefined, name = "Dated") {
  const { key } = await client.createDraft({ name, entity: "contract", on: "date.due", field: "end_date" })
  const { draft, etag } = await client.draft(key)
  const body = readBody(draft.body)
  const { offset: _, ...trigger } = body.trigger
  await client.saveDraft(key, { ...draft, body: writeBody({ ...body, trigger: { ...trigger, ...(offset === undefined ? {} : { offset }) } }) }, etag)
  return key
}
async function build(client: MockWorkflowClient, key: string) {
  await renderState(fakeApi().api, <BuilderPage client={client} workflowKey={key} onBack={() => {}} timing={{ pause: 50, retries: [50] }} />)
  await expect.element(page.getByRole("heading", { level: 1, name: "Dated" })).toBeVisible()
}
const start = () => document.querySelector<HTMLElement>('[data-step-key=""]')

describe("a new workflow that starts on a date", () => {
  it("starts on the day itself", async () => {
    const client = createMockWorkflowClient()
    const { key } = await client.createDraft({ name: "Dated", entity: "contract", on: "date.due", field: "end_date" })
    expect(readBody((await client.draft(key)).draft.body).trigger).toMatchObject({ offset: "P0D" })
  })
})

describe("the start's text", () => {
  it("in the list, for every offset, and a dash for a draft the server can't read", async () => {
    const client = createMockWorkflowClient()
    for (const [i, [offset]] of STARTS.entries()) await dated(client, offset, `Dated ${i}`)
    await dated(client, "P1W", "Unreadable")
    await renderState(fakeApi().api, <WorkflowsPage client={client} onOpen={() => {}} />)
    for (const [i, [, shown]] of STARTS.entries()) {
      const row = page.getByRole("row", { name: new RegExp(`Dated ${i} `) })
      await expect.element(row.getByRole("cell", { name: shown, exact: true })).toBeVisible()
    }
    await expect.element(page.getByRole("row", { name: /Unreadable/ }).getByRole("cell").nth(1)).toHaveTextContent("–")
    expect(await axeViolations()).toEqual([])
  })

  it.each(STARTS)("on the canvas, in the panel and in the outline for %s", async (offset, shown) => {
    const client = createMockWorkflowClient()
    await build(client, await dated(client, offset))
    await expect.poll(() => start()?.textContent).toBe(`${shown}Starts the workflow`)
    start()!.click()
    await expect.element(page.getByRole("heading", { level: 2, name: shown, exact: true })).toBeVisible()
    await page.getByText("Outline", { exact: true }).click()
    await expect.poll(() => start()?.textContent).toBe(`${shown}Starts the workflow`)
  })

  it.each(INVALID)("claims no day for the offset %s", async (offset) => {
    const client = createMockWorkflowClient()
    await build(client, await dated(client, offset))
    await expect.poll(() => start()?.textContent).toBe("Contract end dateStarts the workflow")
  })

  it("names a problem in the start on the check page", async () => {
    const client = createMockWorkflowClient()
    const key = await dated(client, "-P30D")
    client.checkDraft = async () => ({ problems: [{ step: null, pointer: "/trigger/when", code: "invalid" }], warnings: [], date_trigger: null, base_version: 0, current_version: 0, open_runs: [], open_runs_capped: false })
    await build(client, key)
    await page.getByRole("button", { name: "Check and publish" }).click()
    await expect.element(page.getByRole("button", { name: "Go to step: 30 days before Contract end date" })).toBeVisible()
  })

  it("keeps the offset through opening and saving", async () => {
    const client = createMockWorkflowClient()
    const key = await dated(client, "+P7D")
    await build(client, key)
    await page.getByRole("button", { name: "Rename workflow" }).click()
    await page.getByRole("textbox", { name: "Workflow name" }).fill("Renamed")
    await page.getByRole("textbox", { name: "Workflow name" }).element().blur()
    await expect.poll(() => client.saved(key)?.name).toBe("Renamed")
    expect(readBody(client.saved(key)!.body).trigger.offset).toBe("+P7D")
  })
})
