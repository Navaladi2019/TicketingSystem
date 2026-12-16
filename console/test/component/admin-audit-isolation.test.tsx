import { expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import { render } from "vitest-browser-react"
import { QueryClientProvider } from "@tanstack/react-query"
import { NavaProblem, type AuditEntryList } from "@nava/sdk"
import { UiLabelsProvider } from "@nava/ui"

import { AuditLog } from "~/admin/AuditLog"
import { ApiProvider } from "~/api/context"
import { createQueryClient } from "~/api/query"
import { ME_KEY } from "~/hooks/useMe"
import { createTranslator, I18nProvider, uiLabels } from "~/i18n/i18n"
import { adminApi } from "./admin-fake"
import { ME } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn(), markApiAccepted: vi.fn() }))

// Adversarial guard for TICK-1584 item 3: no audit row of another filter or tenant is ever on screen.
type Entry = AuditEntryList["items"][number]
const entry = (n: number, action: string): Entry => ({
  id: `10000000-0000-4000-8000-${String(n).padStart(12, "0")}`, occurred_at: "2026-12-08T10:04:00Z", domain: "record", action, subject_type: "record",
  subject_id: "20000000-0000-4000-8000-000000000001", source: "api", causation_depth: 0, backfilled: false, diff_truncated: false, diff_nul_escaped: false,
  diff_redacted: false, seq: n, diff: [],
})
function auditApi(reply: (o: any) => Promise<AuditEntryList>) {
  const base = adminApi({ version: { version: 1 }, access: null })
  return { ...base.api, principals: { list: async () => [] }, audit: { listPage: reply, export: async () => ({ blob: new Blob([]), contentType: "x" }) } } as never
}
function gate() {
  let open: () => void = () => undefined
  const wait = new Promise<void>((r) => (open = r))
  return { wait, open: () => open() }
}
/** The page on the app's own query client (30 s stale time), so cached rows behave as they do in production. */
async function renderAudit(api: never) {
  const client = createQueryClient()
  client.setQueryDefaults(ME_KEY, { staleTime: Infinity })
  client.setQueryData(ME_KEY, ME)
  await render(
    <I18nProvider locale="en">
      <UiLabelsProvider labels={uiLabels(createTranslator("en"))}>
        <QueryClientProvider client={client}>
          <ApiProvider api={api}>
            <AuditLog />
          </ApiProvider>
        </QueryClientProvider>
      </UiLabelsProvider>
    </I18nProvider>,
  )
  return client
}
const shown = (text: string) => page.getByText(text).elements().length
const settle = () => new Promise((r) => setTimeout(r, 300))
const domain = () => page.getByLabelText("Domain", { exact: false })

it("a slow reply for an earlier filter never shows under the new one, and the open entry is closed", async () => {
  const slow = gate()
  const api = auditApi(async (o) => {
    if (o.domain === "config") { await slow.wait; return { items: [entry(2, "stale")] } }
    if (o.domain === "audit") return { items: [entry(3, "current")] }
    return { items: [entry(1, "first")] }
  })
  await renderAudit(api)
  await page.getByRole("button", { name: /1/, expanded: false }).first().click()
  await domain().selectOptions("config")
  await expect.element(page.getByTestId("audit-loading")).toBeVisible()
  expect(shown("record.first")).toBe(0)
  expect(page.getByTestId("audit-inspector").elements()).toHaveLength(0)
  await domain().selectOptions("audit")
  await expect.element(page.getByText("record.current")).toBeVisible()
  slow.open()
  await settle()
  expect(shown("record.stale")).toBe(0)
  expect(shown("record.current")).toBe(1)
})

it("a late next page of an earlier filter is not added to the new list", async () => {
  const slow = gate()
  const api = auditApi(async (o) => {
    if (o.page_token) { await slow.wait; return { items: [entry(2, "stale")] } }
    return o.domain ? { items: [entry(3, "current")] } : { items: [entry(1, "first")], next_page_token: "p2" }
  })
  await renderAudit(api)
  await page.getByRole("button", { name: "Load more" }).click()
  await domain().selectOptions("config")
  await expect.element(page.getByText("record.current")).toBeVisible()
  slow.open()
  await settle()
  expect(shown("record.stale") + shown("record.first")).toBe(0)
})

it("a tenant change under the mounted page shows loading, never the other tenant's rows", async () => {
  const slow = gate()
  let calls = 0
  const api = auditApi(async () => {
    if (++calls === 1) return { items: [entry(1, "tenant_a")] }
    await slow.wait
    return { items: [entry(1, "tenant_b")] }
  })
  const client = await renderAudit(api)
  await expect.element(page.getByText("record.tenant_a")).toBeVisible()
  client.setQueryData(ME_KEY, { ...ME, tenant_id: "99999999-1111-2222-3333-444455556666" })
  await expect.poll(() => shown("record.tenant_a")).toBe(0)
  slow.open()
  await expect.element(page.getByText("record.tenant_b")).toBeVisible()
  expect(shown("record.tenant_a")).toBe(0)
})

it("after a 403, changing the filter does not bring back rows cached before access was lost", async () => {
  let revoked = false
  const api = auditApi(async (o) => {
    if (revoked) throw new NavaProblem({ status: 403, code: "forbidden", title: "no", detail: "" })
    return { items: [entry(1, o.domain ? "cached_config" : "cached_all")] }
  })
  await renderAudit(api)
  await expect.element(page.getByText("record.cached_all")).toBeVisible()
  await domain().selectOptions("config")
  await expect.element(page.getByText("record.cached_config")).toBeVisible()
  revoked = true
  await domain().selectOptions("audit")
  await expect.poll(() => shown("record.cached_config")).toBe(0)
  await settle()
  await domain().selectOptions("config")
  await settle()
  expect(shown("record.cached_config")).toBe(0)
})
