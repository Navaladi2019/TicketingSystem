// TICK-1429 (S55, ADR-012-A1 A1-7 to A1-9): the Access tab's dry run, the second-approval flow, the request screens and the setting.
import { expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"
import { focusManager } from "@tanstack/react-query"
import { NavaProblem } from "@nava/sdk"
import type { AccessChangeRequest, AccessEvaluation } from "@nava/sdk"

import { adminApi, EVAL_OK, INCIDENT_RULES, ME_ID, REQ, type AdminState } from "./admin-fake"
import { axeViolations, renderApp } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

const hasText = (loc: { element: () => Element }, text: string) =>
  expect.poll(() => { try { return loc.element().textContent ?? "" } catch { return "" } }).toContain(text)
const ACCESS = "/admin/types/incident/access"
const BOB = "bob00000-0000-4000-8000-000000000000"
const state = (over: Partial<AdminState> = {}): AdminState => ({
  version: { version: 1 },
  access: { version: 3, rules: structuredClone(INCIDENT_RULES), masks: [] },
  ...over,
})
const WIDENING: AccessEvaluation = {
  ...EVAL_OK,
  classification: { kind: "widening", reasons: [{ code: "subject_added", pointer: "/rules/policies/0", op: "read" }] },
  impact: { ...EVAL_OK.impact!, approximate: true },
}
const edit = async () => {
  await page.getByRole("button", { name: "Edit rule requester_read" }).click()
  await page.getByLabelText("Rule name").fill("requester_read2")
}
const second = () => new NavaProblem({ status: 409, code: "second_approval_required", title: "x", detail: "", reasons: [{ code: "subject_added", pointer: "/rules/policies/0", op: "read" }] })
const req = (over: Partial<AccessChangeRequest> = {}): AccessChangeRequest => ({ ...REQ, ...over })

it("the dry run asks after an edit with the published version, and shows the badge, reasons, counts and masks: keys and counts only", async () => {
  const { api, calls } = adminApi(state({ evaluate: () => WIDENING }))
  await renderApp(api, ACCESS)
  await expect.element(page.getByText("Change a rule or mask to see who gains or loses access.")).toBeVisible()
  expect(calls.evaluate.length).toBe(0)
  await edit()
  await expect.poll(() => calls.evaluate.length).toBe(1)
  expect(calls.evaluate[0]!.version).toBe(3)
  await expect.element(page.getByTestId("classification").getByText("Widening")).toBeVisible()
  await expect.element(page.getByTestId("reasons").getByText("Rule requester_read2 now covers more people.")).toBeVisible()
  await expect.element(page.getByTestId("approximate")).toBeVisible()
  const read = page.getByTestId("impact-read")
  await hasText(read, "about 1,840 all")
  await hasText(read, "about 14 all, 1,826 none")
  await hasText(page.getByTestId("impact-mask-salary"), "Read: about 1,840 people can use it → about 14")
  expect(await axeViolations()).toEqual([])
})

it("rule problems from the dry run show on their rule and stop Publish", async () => {
  const bad: AccessEvaluation = { problems: [{ pointer: "/policies/0/when", code: "x", message: "This rule never matches." }], classification: null, impact: null }
  const { api } = adminApi(state({ evaluate: () => bad }))
  await renderApp(api, ACCESS)
  await edit()
  await expect.element(page.getByText("This rule never matches.", { exact: true })).toBeVisible()
  await expect.element(page.getByText("Fix the rule problems first; the impact is shown when the draft is valid.")).toBeVisible()
  expect((page.getByRole("button", { name: "Publish access" }).element() as HTMLButtonElement).disabled).toBe(true)
})

it("a rate-limited check keeps the last impact and never blocks editing", async () => {
  let n = 0
  const { api } = adminApi(state({ evaluate: () => { if (++n > 1) throw new NavaProblem({ status: 429, code: "rate_limited", title: "x", detail: "" }); return WIDENING } }))
  await renderApp(api, ACCESS)
  await edit()
  await expect.element(page.getByTestId("classification")).toBeVisible()
  await page.getByLabelText("Rule name").fill("requester_read3")
  await expect.element(page.getByText(/Too many checks at once/)).toBeVisible()
  await expect.element(page.getByTestId("classification")).toBeVisible()
  expect((page.getByRole("button", { name: "Publish access" }).element() as HTMLButtonElement).disabled).toBe(false)
})

it("a 409 second_approval_required shows the reasons and Request approval files the change, then Request filed", async () => {
  const { api, calls } = adminApi(state({ putError: second() }))
  await renderApp(api, ACCESS)
  await edit()
  await page.getByRole("button", { name: "Publish access" }).click()
  const banner = page.getByTestId("needs-approval")
  await expect.element(banner).toBeVisible()
  await hasText(banner, "Rule requester_read2 now covers more people.")
  expect(document.activeElement).toBe(banner.element())
  await page.getByRole("button", { name: "Request approval" }).click()
  await expect.poll(() => calls.filedAcl.length).toBe(1)
  const f = calls.filedAcl[0]!
  expect(f.key).toBe("incident")
  expect(f.body.base_acl_version).toBe(3)
  expect(f.body.document.policies[0].name).toBe("requester_read2")
  expect(f.idem).toBeTruthy()
  await hasText(page.getByTestId("request-filed"), "Request filed")
  await expect.element(page.getByRole("link", { name: "View change request" })).toBeVisible()
  // The draft went back to what is published.
  await expect.element(page.getByTestId("rule-requester_read2")).not.toBeInTheDocument()
})

it("Keep editing closes the refusal and keeps the draft", async () => {
  const { api, calls } = adminApi(state({ putError: second() }))
  await renderApp(api, ACCESS)
  await edit()
  await page.getByRole("button", { name: "Publish access" }).click()
  await page.getByRole("button", { name: "Keep editing" }).click()
  await expect.element(page.getByTestId("needs-approval")).not.toBeInTheDocument()
  await expect.element(page.getByLabelText("Rule name")).toHaveValue("requester_read2")
  expect(calls.filedAcl.length).toBe(0)
})

it("a failed background refresh keeps the unsaved draft (isBlocking)", async () => {
  const made = adminApi(state())
  let fail = false
  const get = made.api.access.get
  const api = { ...made.api, access: { ...made.api.access, get: async (k: string) => { if (fail) throw new NavaProblem({ status: 500, code: "internal", title: "x", detail: "" }); return get(k) } } } as typeof made.api
  await renderApp(api, ACCESS)
  await edit()
  fail = true
  focusManager.setFocused(false)
  focusManager.setFocused(true)
  await new Promise((r) => setTimeout(r, 600))
  await expect.element(page.getByLabelText("Rule name")).toHaveValue("requester_read2")
  expect(document.querySelector("[data-testid=error-state]")).toBeNull()
  focusManager.setFocused(undefined)
})

it("the group picker searches GET /groups?q= and adds the pick, by keyboard", async () => {
  const q: (string | undefined)[] = []
  const made = adminApi(state())
  const api = { ...made.api, groups: { list: async (o?: { q?: string }) => { q.push(o?.q); return { items: [{ id: "99999999-9999-4999-8999-999999999999", name: "Contractors", path: "/Contractors" }], truncated: false } } } } as typeof made.api
  await renderApp(api, ACCESS)
  await page.getByRole("button", { name: "Edit rule requester_read" }).click()
  const box = page.getByRole("combobox", { name: /Search groups: Members of/ })
  await box.fill("contr")
  await expect.element(page.getByRole("option", { name: "/Contractors" })).toBeVisible()
  expect(q).toContain("contr")
  await box.click()
  await userEvent.keyboard("{ArrowDown}")
  await userEvent.keyboard("{Enter}")
  await expect.element(page.getByText("/Contractors").first()).toBeVisible()
})

// ---------------------------------------------------------------- list

it("the list shows pending, stale and expired rows, with stale and expired marked not approvable, and follows next_cursor", async () => {
  const requests = [
    req({ id: "a1", requested_by: BOB }),
    req({ id: "a2", stale: true }),
    req({ id: "a3", expired: true }),
    req({ id: "a4", kind: "setting", entity_type: null, base_acl_version: null, document: null, masks: null, setting_value: false }),
  ]
  const { api, calls } = adminApi(state({ requests, requestPage: 2 }))
  await renderApp(api, "/admin/access-change-requests")
  await expect.element(page.getByTestId("request-a1")).toBeVisible()
  await hasText(page.getByTestId("request-a2"), "Pending · Stale")
  await hasText(page.getByTestId("request-a2"), "Cannot be approved")
  await expect.element(page.getByTestId("request-a4")).not.toBeInTheDocument()
  await page.getByRole("button", { name: "Load more" }).click()
  await hasText(page.getByTestId("request-a3"), "Pending · Expired")
  await hasText(page.getByTestId("request-a4"), "Two-person approval · Turn off")
  expect(calls.listReads.map((c) => c.state)).toEqual(expect.arrayContaining(["pending"]))
  // The nav counts the pending requests across pages, only the ones that can still be approved.
  await hasText(page.getByTestId("pending-count"), "2 pending")
  expect(await axeViolations()).toEqual([])
})

it("an empty list says so", async () => {
  const { api } = adminApi(state({ requests: [] }))
  await renderApp(api, "/admin/access-change-requests")
  await hasText(page.getByTestId("requests-empty"), "Nothing needs a second approval")
})

// ---------------------------------------------------------------- detail

const openReq = (id: string, over: Partial<AccessChangeRequest> = {}) => ({ requests: [req({ id, requested_by: BOB, ...over })] })

it("another admin sees the diff, a fresh impact, Approve and Reject; Approve publishes and shows the approver", async () => {
  const { api, calls } = adminApi(state({ ...openReq("r1"), evaluate: () => WIDENING }))
  await renderApp(api, "/admin/access-change-requests/r1")
  await expect.element(page.getByTestId("impact")).toBeVisible()
  expect(calls.evaluate[0]!.version).toBe(3)
  await expect.element(page.getByRole("button", { name: "Approve" })).toBeVisible()
  await expect.element(page.getByRole("button", { name: "Reject" })).toBeVisible()
  await expect.element(page.getByRole("button", { name: "Withdraw request" })).not.toBeInTheDocument()
  expect(await axeViolations()).toEqual([])
  await page.getByRole("button", { name: "Approve" }).click()
  await expect.poll(() => calls.decided.length).toBe(1)
  expect(calls.decided[0]).toMatchObject({ id: "r1", verb: "approve" })
  await hasText(page.getByTestId("approved-banner"), "Applied as access version 5")
  await expect.element(page.getByText("Published by (approver)")).toBeVisible()
  await expect.element(page.getByRole("button", { name: "Approve" })).not.toBeInTheDocument()
})

it("the requester has Withdraw only: no Approve, no Reject", async () => {
  const { api, calls } = adminApi(state({ requests: [req({ id: "r2", requested_by: ME_ID })] }))
  await renderApp(api, "/admin/access-change-requests/r2")
  await expect.element(page.getByRole("button", { name: "Withdraw request" })).toBeVisible()
  await expect.element(page.getByRole("button", { name: "Approve" })).not.toBeInTheDocument()
  await expect.element(page.getByRole("button", { name: "Reject" })).not.toBeInTheDocument()
  await page.getByRole("button", { name: "Withdraw request" }).click()
  await expect.poll(() => calls.decided[0]?.verb).toBe("withdraw")
  await expect.element(page.getByText("This request was withdrawn.")).toBeVisible()
})

it.each([
  ["r3", { stale: true }, "stale-banner"],
  ["r4", { expired: true }, "expired-banner"],
] as const)("a stale or expired request (%s) has no Approve, says why, and asks for no impact", async (id, over, banner) => {
  const { api, calls } = adminApi(state(openReq(id, over)))
  await renderApp(api, `/admin/access-change-requests/${id}`)
  await expect.element(page.getByTestId(banner)).toBeVisible()
  await expect.element(page.getByTestId("not-evaluated")).toBeVisible()
  await expect.element(page.getByRole("button", { name: "Approve" })).not.toBeInTheDocument()
  expect(calls.evaluate.length).toBe(0)
})

it.each([
  ["approver_is_requester", "Another tenant admin must approve this change request."],
  ["approver_not_separate", "You cannot approve this request because you became a tenant admin after it was filed, or you share an email address or federated identity with the requester."],
  ["request_expired", "This change request has expired. File a new one."],
  ["request_stale", "What this change request was filed against has changed. File a new one."],
  ["request_decided", "This change request has already been approved, rejected, or withdrawn."],
])("%s is shown in words", async (code, words) => {
  const { api } = adminApi(state({ ...openReq("r5"), decideError: new NavaProblem({ status: 409, code, title: "x", detail: "raw detail", }) }))
  await renderApp(api, "/admin/access-change-requests/r5")
  await page.getByRole("button", { name: "Approve" }).click()
  const alert = page.getByTestId("decision-error")
  await hasText(alert, words)
  expect(document.body.textContent).not.toContain("raw detail")
})

// ---------------------------------------------------------------- setting

it("turning the setting off files a setting request with POST; it stays on and shows the pending request", async () => {
  const { api, calls } = adminApi(state({ twoPerson: { enabled: true }, requests: [] }))
  await renderApp(api, "/admin/settings/two-person")
  const sw = page.getByRole("switch", { name: "Require a second admin for widening access changes" })
  await expect.element(sw).toHaveAttribute("aria-checked", "true")
  await sw.click()
  await expect.poll(() => calls.filedSetting.length).toBe(1)
  expect(calls.twoPutCalls.length).toBe(0)
  await expect.element(page.getByTestId("setting-pending")).toBeVisible()
  await expect.element(sw).toHaveAttribute("aria-checked", "true")
  expect((sw.element() as HTMLButtonElement).disabled).toBe(true)
  expect(await axeViolations()).toEqual([])
})

it("finds a pending setting request on a later page of the list", async () => {
  const filler = Array.from({ length: 3 }, (_, i) => req({ id: `f${i}`, requested_by: BOB }))
  const setting = req({ id: "s1", kind: "setting", entity_type: null, base_acl_version: null, document: null, masks: null, setting_value: false, requested_by: BOB })
  const { api, calls } = adminApi(state({ twoPerson: { enabled: true }, requests: [...filler, setting], requestPage: 2 }))
  await renderApp(api, "/admin/settings/two-person")
  await expect.element(page.getByTestId("setting-pending")).toBeVisible()
  expect(calls.listReads.length).toBeGreaterThan(1)
  expect((page.getByRole("switch").element() as HTMLButtonElement).disabled).toBe(true)
})

it("turning the setting on is a PUT with the ETag", async () => {
  const { api, calls } = adminApi(state({ twoPerson: { enabled: false }, requests: [] }))
  await renderApp(api, "/admin/settings/two-person")
  await page.getByRole("switch").click()
  await expect.poll(() => calls.twoPutCalls.length).toBe(1)
  expect(calls.twoPutCalls[0]).toEqual({ enabled: true, etag: '"s1"' })
  expect(calls.filedSetting.length).toBe(0)
})


it("Approve stays disabled until the diff and the impact have both loaded, and while either failed", async () => {
  let release: (() => void) | undefined
  const gate = new Promise<void>((r) => (release = r))
  const { api } = adminApi(state({ ...openReq("g1"), evaluate: async () => { await gate; return WIDENING } }))
  await renderApp(api, "/admin/access-change-requests/g1")
  await expect.element(page.getByTestId("approve-wait")).toBeVisible()
  expect((page.getByRole("button", { name: "Approve" }).element() as HTMLButtonElement).disabled).toBe(true)
  release!()
  await expect.poll(() => (page.getByRole("button", { name: "Approve" }).element() as HTMLButtonElement).disabled).toBe(false)
})

it("a failed impact check keeps Approve disabled", async () => {
  const { api } = adminApi(state({ ...openReq("g2"), evaluate: () => { throw new NavaProblem({ status: 500, code: "internal", title: "x", detail: "" }) } }))
  await renderApp(api, "/admin/access-change-requests/g2")
  await expect.element(page.getByText(/could not be loaded/)).toBeVisible()
  expect((page.getByRole("button", { name: "Approve" }).element() as HTMLButtonElement).disabled).toBe(true)
})

it("the buttons are in the header, above the dry-run impact", async () => {
  const { api } = adminApi(state({ ...openReq("g3"), evaluate: () => WIDENING }))
  await renderApp(api, "/admin/access-change-requests/g3")
  await expect.element(page.getByTestId("impact")).toBeVisible()
  const top = (el: Element) => el.getBoundingClientRect().top
  expect(top(page.getByRole("button", { name: "Approve" }).element())).toBeLessThan(top(page.getByTestId("impact").element()))
})

it("a stale request shows its full stored rules, not a diff", async () => {
  const { api } = adminApi(state(openReq("g4", { stale: true })))
  await renderApp(api, "/admin/access-change-requests/g4")
  await expect.element(page.getByTestId("snapshot")).toBeVisible()
  await expect.element(page.getByTestId("view-rule-requester_read")).toBeVisible()
  await expect.element(page.getByTestId("diff")).not.toBeInTheDocument()
})

it("an approved request shows the rules it published", async () => {
  const { api } = adminApi(state({ requests: [req({ id: "g5", state: "approved", decided_by: ME_ID, applied_version: 5, requested_by: BOB })] }))
  await renderApp(api, "/admin/access-change-requests/g5")
  await expect.element(page.getByRole("heading", { name: "Published rules" })).toBeVisible()
  await expect.element(page.getByTestId("view-rule-requester_read")).toBeVisible()
})

it("an expired request still shows the diff against the published rules, without Approve", async () => {
  const doc = structuredClone(INCIDENT_RULES)
  doc.policies.push({ name: "extra", ops: ["read"], when: { shared: true } })
  const { api } = adminApi(state(openReq("g6", { expired: true, document: doc as never })))
  await renderApp(api, "/admin/access-change-requests/g6")
  await expect.element(page.getByTestId("diff-rule-extra")).toBeVisible()
  await expect.element(page.getByRole("button", { name: "Approve" })).not.toBeInTheDocument()
})

it("the requests link is in the sidebar with the pending count", async () => {
  const { api } = adminApi(state({ requests: [req({ id: "n1" }), req({ id: "n2" })] }))
  await renderApp(api, "/admin")
  await expect.element(page.getByRole("navigation", { name: "Main navigation" }).getByRole("link", { name: /Access change requests/ })).toBeVisible()
  await hasText(page.getByTestId("pending-count"), "2 pending")
  await expect.element(page.getByRole("link", { name: "Two-person approval" })).toBeVisible()
})

it("the group search has a visible label", async () => {
  const { api } = adminApi(state())
  await renderApp(api, ACCESS)
  await page.getByRole("button", { name: "Edit rule requester_read" }).click()
  await expect.element(page.getByText("Search groups", { exact: true }).first()).toBeVisible()
})
