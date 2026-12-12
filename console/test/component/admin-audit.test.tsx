import { expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"
import { NavaProblem, type AuditEntryList } from "@nava/sdk"

import { adminApi } from "./admin-fake"
import { axeViolations as axeNow, fakeApi, renderApp } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

/** axe on the final frame: a dialog's open animation leaves partly transparent text that fails color-contrast mid-way. */
async function axeViolations(): Promise<string[]> {
  for (let i = 0; i < 3; i++) {
    const running = document.getAnimations()
    if (running.length === 0) break
    await Promise.all(running.map((a) => a.finished.catch(() => undefined)))
  }
  return axeNow()
}

type Entry = AuditEntryList["items"][number]
const ADA = "0b9f1c2e-aaaa-4bbb-8ccc-ddddeeeeffff"
const entry = (n: number, over: Partial<Entry> = {}): Entry => ({
  id: `10000000-0000-4000-8000-${String(n).padStart(12, "0")}`,
  occurred_at: "2026-12-08T10:04:00Z",
  domain: "record",
  action: "update",
  subject_type: "record",
  subject_id: "20000000-0000-4000-8000-000000000001",
  source: "api",
  causation_depth: 0,
  backfilled: false,
  diff_truncated: false,
  diff_nul_escaped: false,
  diff_redacted: false,
  actor_principal_id: ADA,
  seq: n,
  diff: [{ op: "replace", path: "/state", value: "resolved" }],
  ...over,
})

function setup(opts: { pages?: AuditEntryList[]; exportFn?: (o: any, ctl: any) => Promise<{ blob: Blob; contentType: string }>; listError?: Error } = {}) {
  const base = adminApi({ version: { version: 1 }, access: null })
  const pages = opts.pages ?? [{ items: [entry(10482), entry(10480, { domain: "config", action: "publish", subject_type: "entity_definition", diff: [{ op: "add", path: "/properties/site", value: { type: "string" } }] })] }]
  const calls = { list: [] as any[], exports: [] as any[] }
  const api = {
    ...base.api,
    principals: { list: async (ids: string[]) => ids.map((id) => ({ id, display_name: "Omar Farouk" })) },
    audit: {
      listPage: async (o: any) => {
        calls.list.push(o)
        if (opts.listError) throw opts.listError
        return pages[o?.page_token ? Number(o.page_token) : 0]!
      },
      export: async (o: any, ctl: any) => {
        calls.exports.push(o)
        return opts.exportFn ? opts.exportFn(o, ctl) : { blob: new Blob(["{}\n"]), contentType: "application/x-ndjson" }
      },
    },
  } as never
  return { api, calls }
}

it("Audit log / Default: lists record and configuration entries with actor names, and pages by token", async () => {
  const { api, calls } = setup({ pages: [{ items: [entry(2)], next_page_token: "1" }, { items: [entry(1, { domain: "config", action: "publish", subject_type: "entity_definition" })] }] })
  await renderApp(api, "/admin/audit")
  await expect.element(page.getByRole("heading", { name: "Audit log" })).toBeVisible()
  await expect.element(page.getByText("Omar Farouk")).toBeVisible()
  await expect.element(page.getByText("record.update")).toBeVisible()
  expect(await axeViolations()).toEqual([])
  await page.getByRole("button", { name: "Load more" }).click()
  await expect.element(page.getByText("config.publish")).toBeVisible()
  expect(calls.list.map((c) => c.page_token)).toEqual([undefined, "1"])
})

it("Audit log / Entry expanded: shows the diff, and says hidden only where the API returned a redaction", async () => {
  const masked = entry(7, { diff_redacted: true, diff: [{ op: "replace", path: "/secret", value: { redacted: "mask" } }, { op: "replace", path: "/visible", value: "x" }] })
  const { api } = setup({ pages: [{ items: [entry(6), masked] }] })
  await renderApp(api, "/admin/audit")
  await page.getByRole("button", { name: "Entry #6" }).click()
  await expect.element(page.getByTestId("audit-diff")).toContainElement(page.getByText('replace /state').element() as HTMLElement)
  expect(page.getByText("hidden").elements()).toHaveLength(0)
  expect(page.getByTestId("audit-redacted").elements()).toHaveLength(0)
  await page.getByRole("button", { name: "Entry #7" }).click()
  await expect.element(page.getByText("hidden")).toBeVisible()
  await expect.element(page.getByTestId("audit-redacted")).toBeVisible()
  expect(await axeViolations()).toEqual([])
})

it("Audit log / Empty", async () => {
  const { api } = setup({ pages: [{ items: [] }] })
  await renderApp(api, "/admin/audit")
  await expect.element(page.getByTestId("audit-empty")).toBeVisible()
  expect(await axeViolations()).toEqual([])
})

it("filters go to the API", async () => {
  const { api, calls } = setup()
  await renderApp(api, "/admin/audit")
  await expect.element(page.getByRole("heading", { name: "Audit log" })).toBeVisible()
  await page.getByLabelText("Domain", { exact: false }).selectOptions("config")
  await page.getByLabelText("After seq #", { exact: false }).fill("10")
  await expect.poll(() => calls.list.at(-1)).toMatchObject({ domain: "config", after_seq: 10 })
})

it("a non-admin cannot open the audit log", async () => {
  const { api } = fakeApi({ me: { group_paths: [{ id: "g", path: "service-desk" }] } })
  await renderApp(api, "/admin/audit")
  await expect.element(page.getByText("You don't have access to the admin console")).toBeVisible()
})

async function openExport(api: never) {
  await renderApp(api, "/admin/audit")
  await page.getByRole("button", { name: "Export", exact: true }).click()
  await expect.element(page.getByRole("dialog")).toBeVisible()
}

it("Export / Default: a 31-day range downloads once through the SDK, as a blob, with no token anywhere", async () => {
  const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
    expect(this.href.startsWith("blob:")).toBe(true)
    expect(this.download).toBe("audit-2026-11-01_2026-12-01.jsonl")
  })
  const { api, calls } = setup()
  await openExport(api)
  await page.getByRole("textbox", { name: /^From/ }).fill("2026-11-01")
  await page.getByRole("textbox", { name: /^To/ }).fill("2026-12-01")
  expect(page.getByTestId("export-range-error").element().textContent).toBe("")
  expect(await axeViolations()).toEqual([])
  await page.getByRole("button", { name: "Download export" }).click()
  await expect.element(page.getByTestId("export-done")).toBeVisible()
  expect(calls.exports).toEqual([{ from: "2026-11-01T00:00:00Z", to: "2026-12-02T00:00:00Z", format: "jsonl", stubs: true }])
  expect(click).toHaveBeenCalledTimes(1)
  click.mockRestore()
})

it("Export: a 32-day range is refused in the UI and nothing is sent", async () => {
  const { api, calls } = setup()
  await openExport(api)
  await page.getByRole("textbox", { name: /^From/ }).fill("2026-11-01")
  await page.getByRole("textbox", { name: /^To/ }).fill("2026-12-02")
  await expect.poll(() => page.getByTestId("export-range-error").element().textContent).toContain("at most 31 days")
  await expect.element(page.getByRole("button", { name: "Download export" })).toBeDisabled()
  expect(calls.exports).toHaveLength(0)
})

it("Export / Downloading: shows progress, and stops the second click", async () => {
  let finish!: () => void
  const { api, calls } = setup({
    exportFn: (_o, ctl) => new Promise((resolve) => {
      ctl.onProgress(2048)
      finish = () => resolve({ blob: new Blob(["x"]), contentType: "text/csv" })
    }),
  })
  vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {})
  await openExport(api)
  await page.getByRole("button", { name: "Download export" }).click()
  await expect.poll(() => page.getByTestId("export-progress").element().textContent).toContain("2 KB")
  await expect.element(page.getByRole("button", { name: "Download export" })).toBeDisabled()
  expect(await axeViolations()).toEqual([])
  finish()
  await expect.element(page.getByTestId("export-done")).toBeVisible()
  expect(calls.exports).toHaveLength(1)
})

it("Export / Already running: a 409 says so", async () => {
  const { api } = setup({ exportFn: async () => { throw new NavaProblem({ status: 409, code: "export_in_progress", title: "export in progress", detail: "" }) } })
  await openExport(api)
  await page.getByRole("button", { name: "Download export" }).click()
  await expect.element(page.getByTestId("export-running")).toBeVisible()
  expect(await axeViolations()).toEqual([])
})

it("Export: a preset fills the dates in UTC ending today, and typing a date switches to Custom", async () => {
  const { api } = setup()
  await openExport(api)
  const today = new Date().toISOString().slice(0, 10)
  const from = page.getByRole("textbox", { name: /^From/ })
  const sel = page.getByRole("combobox", { name: "Range" })
  expect((to31(from)).value).toBe(new Date(Date.now() - 6 * 86_400_000).toISOString().slice(0, 10))
  await sel.selectOptions("31")
  await expect.poll(() => (page.getByRole("textbox", { name: /^From/ }).element() as HTMLInputElement).value).toBe(new Date(Date.now() - 30 * 86_400_000).toISOString().slice(0, 10))
  expect((page.getByRole("textbox", { name: /^To/ }).element() as HTMLInputElement).value).toBe(today)
  await page.getByRole("textbox", { name: /^From/ }).fill("2026-11-01")
  await expect.poll(() => (sel.element() as HTMLSelectElement).value).toBe("custom")
})
const to31 = (l: { element(): Element }) => l.element() as HTMLInputElement

it("Export: the verify guide opens inline by keyboard, with no link, and passes axe", async () => {
  const { api } = setup()
  await openExport(api)
  const b = page.getByRole("button", { name: "Verify CLI guide" })
  ;(b.element() as HTMLElement).focus()
  await userEvent.keyboard("{Enter}")
  await expect.element(page.getByTestId("export-guide")).toBeVisible()
  expect(page.getByTestId("export-guide").element().textContent).toContain("nava audit verify <file>")
  expect(page.getByTestId("export-guide").element().querySelector("a")).toBeNull()
  expect(b.element().getAttribute("aria-expanded")).toBe("true")
  expect(await axeViolations()).toEqual([])
})

it("Export / Failed: a 500 shows the alert and leaves Download enabled for a retry", async () => {
  let n = 0
  const { api, calls } = setup({
    exportFn: async () => {
      if (++n === 1) throw new NavaProblem({ status: 500, code: "internal", title: "internal", detail: "" })
      return { blob: new Blob(["x"]), contentType: "application/x-ndjson" }
    },
  })
  vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {})
  await openExport(api)
  await page.getByRole("button", { name: "Download export" }).click()
  await expect.element(page.getByRole("alert").filter({ hasText: "The export failed" })).toBeVisible()
  expect(page.getByTestId("export-running").elements()).toHaveLength(0)
  await expect.element(page.getByRole("button", { name: "Download export" })).toBeEnabled()
  expect(await axeViolations()).toEqual([])
  await page.getByRole("button", { name: "Download export" }).click()
  await expect.element(page.getByTestId("export-done")).toBeVisible()
  expect(calls.exports).toHaveLength(2)
})
