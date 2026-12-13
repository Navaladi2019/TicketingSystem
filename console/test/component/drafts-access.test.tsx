// Draft 4 (S57-T3): AI access draft + dry-run impact, on the ADR-012-A1 shapes. Spec section 8.2 states and acceptance.
import { describe, expect, it } from "vitest"
import { page, userEvent } from "vitest/browser"

import { AccessDraftPage } from "~/drafts/access/AccessDraftPage"
import { AccessApiError, type AccessClient } from "~/drafts/access/client"
import type { AccessDocument, AccessPolicy } from "~/drafts/access/types"
import { classifyFields, createMockAccessClient, type MockAccessOptions } from "~/drafts/access/mock"
import { SAM } from "~/drafts/access/fixtures"
import { axeViolations, fakeApi, renderState } from "./harness"

async function renderAccess(opts: MockAccessOptions = {}) {
  const client = createMockAccessClient(opts)
  await renderState(fakeApi().api, <AccessDraftPage client={client} />)
  await expect.element(page.getByRole("heading", { name: "Loan application" })).toBeVisible()
  return client
}

async function generate(text: string) {
  await page.getByRole("textbox", { name: "Describe the access you want" }).fill(text)
  await page.getByRole("button", { name: "Generate AI draft" }).click()
}

const WIDEN = "Underwriters may approve loans over 50000"
const NARROW = "Only Underwriters see Annual gross income"

// The pointer leaves the buttons and their colour transition finishes before axe measures contrast (a hover tint is not the resting state).
const axe = async () => {
  await page.getByRole("heading", { name: "Loan application" }).hover()
  await new Promise((r) => setTimeout(r, 500))
  return axeViolations()
}

describe("draft: access policy AI draft and dry run", () => {
  it("shows the Draft tag, the inert and zero-data copy, and the empty state", async () => {
    await renderAccess()
    expect(document.querySelectorAll("[data-nava-draft]").length).toBe(1)
    await expect.element(page.getByText("Zero record data sent to model")).toBeVisible()
    await expect.element(page.getByText("(Inert AI draft: never auto-publishes)")).toBeVisible()
    await expect.element(page.getByTestId("access-empty")).toBeVisible()
    await expect.element(page.getByText("ACL v3 (current)")).toBeVisible()
  })

  it("shows generating, then the proposed rules, the draft id, the change count and the impact", async () => {
    // The draft answers only when the test lets it, so "generating" cannot be missed under load (a timer window flaked).
    let release!: () => void
    const gate = new Promise<void>((r) => (release = r))
    const base = createMockAccessClient()
    const client: AccessClient = { ...base, draft: async (req) => (await gate, base.draft(req)) }
    await renderState(fakeApi().api, <AccessDraftPage client={client} />)
    await expect.element(page.getByRole("heading", { name: "Loan application" })).toBeVisible()
    await generate(WIDEN)
    await expect.element(page.getByTestId("access-generating")).toBeVisible()
    release()
    await expect.element(page.getByText("underwriter_read")).toBeVisible()
    await expect.element(page.getByText("Draft da:0001")).toBeVisible()
    await expect.element(page.getByText("3 changes")).toBeVisible()
    await expect.element(page.getByText("Reads 0 records")).toBeVisible()
    await expect.poll(() => page.getByTestId("impact-read").element().textContent).toContain("14 people")
    await expect.poll(() => page.getByTestId("impact-read").element().textContent).toContain("212 people")
    await expect.poll(() => page.getByTestId("impact-mask-annual_income").element().textContent).toContain("1,826 people hidden")
  })

  it("a widening draft shows the warning and Request approval, never Publish", async () => {
    await renderAccess()
    await generate(WIDEN)
    await expect.element(page.getByTestId("widening-warning")).toBeVisible()
    await expect.element(page.getByRole("button", { name: "Request 2nd admin approval" })).toBeVisible()
    expect(page.getByRole("button", { name: "Publish" }).elements().length).toBe(0)
  })

  it("a narrowing draft shows no warning and Publish; publishing moves the ACL version", async () => {
    await renderAccess()
    await generate(NARROW)
    await expect.element(page.getByTestId("narrowing-note")).toBeVisible()
    expect(page.getByTestId("widening-warning").elements().length).toBe(0)
    expect(page.getByRole("button", { name: "Request 2nd admin approval" }).elements().length).toBe(0)
    await page.getByRole("button", { name: "Publish" }).click()
    await expect.poll(() => page.getByTestId("access-published").element().textContent).toContain("Published as ACL v4")
    await expect.element(page.getByText("ACL v4 (current)")).toBeVisible()
  })

  it("Discard returns to empty", async () => {
    await renderAccess()
    await generate(WIDEN)
    await page.getByRole("button", { name: "Discard draft" }).click()
    await expect.element(page.getByTestId("access-empty")).toBeVisible()
    expect(page.getByText("underwriter_read").elements().length).toBe(0)
  })

  it("an ambiguous group is a question the admin answers; nothing can proceed before", async () => {
    await renderAccess()
    await generate("Only HR sees Salary")
    await expect.element(page.getByTestId("access-questions")).toBeVisible()
    await expect.element(page.getByText("Which group is “HR”?")).toBeVisible()
    await expect.element(page.getByRole("button", { name: "Publish" })).toBeDisabled()
    await expect.element(page.getByRole("button", { name: "Use these answers" })).toBeDisabled()
    await page.getByRole("radio", { name: "HR (/finance/hr-payroll)" }).click()
    await page.getByRole("button", { name: "Use these answers" }).click()
    await expect.element(page.getByText("hr_read_salary")).toBeVisible()
    expect(page.getByTestId("access-questions").elements().length).toBe(0)
    await expect.element(page.getByRole("button", { name: "Request 2nd admin approval" })).toBeEnabled()
  })

  it("ai_output_invalid (422) shows the failed state, and Try again works", async () => {
    await renderAccess()
    await generate("make it invalid")
    await expect.poll(() => page.getByTestId("access-failed").element().textContent).toContain("could not be used")
    await page.getByRole("textbox", { name: "Describe the access you want" }).fill(NARROW)
    await page.getByRole("button", { name: "Try again" }).click()
    await expect.element(page.getByText("underwriter_read")).toBeVisible()
  })

  it("ai_disabled (409) shows the AI-off state and locks the prompt", async () => {
    await renderAccess({ fixture: "ai_disabled" })
    await generate(WIDEN)
    await expect.element(page.getByTestId("access-ai-off")).toBeVisible()
    await expect.element(page.getByRole("textbox", { name: "Describe the access you want" })).toBeDisabled()
  })

  it("second_approval_required (409) on publish turns a narrowing draft into a widening one", async () => {
    await renderAccess({ fixture: "second_approval_required" })
    await generate(WIDEN)
    await page.getByRole("button", { name: "Publish" }).click()
    await expect.poll(() => page.getByTestId("widening-warning").element().textContent).toContain("needs a second admin")
    await expect.element(page.getByRole("button", { name: "Request 2nd admin approval" })).toBeVisible()
    expect(page.getByRole("button", { name: "Publish" }).elements().length).toBe(0)
  })

  it("requesting approval makes the draft read-only, waiting for a second admin; the requester cannot approve", async () => {
    await renderAccess()
    await generate(WIDEN)
    await page.getByRole("button", { name: "Request 2nd admin approval" }).click()
    await expect.element(page.getByText("Waiting for second admin")).toBeVisible()
    await expect.poll(() => page.getByTestId("request-state").element().textContent).toContain("Pending")
    await expect.element(page.getByRole("textbox", { name: "Describe the access you want" })).toBeDisabled()
    await expect.element(page.getByRole("button", { name: "Withdraw" })).toBeVisible()
    expect(page.getByRole("button", { name: "Approve" }).elements().length).toBe(0)
  })

  it("the server refuses a self-approval too (403 approver_is_requester)", async () => {
    const client = createMockAccessClient()
    const res = await client.draft({ prompt: WIDEN })
    const req = await client.createRequest({ document: res.document, masks: res.masks, ai_run_id: res.ai_run_id, base_acl_version: 3 })
    await expect(client.approve(req.id)).rejects.toMatchObject({ status: 403, code: "approver_is_requester" })
    await expect(client.approve(req.id)).rejects.toBeInstanceOf(AccessApiError)
  })

  it("a second admin approves: the request is approved and the ACL version is published", async () => {
    await renderAccess()
    await generate(WIDEN)
    await page.getByRole("button", { name: "Request 2nd admin approval" }).click()
    await page.getByRole("combobox").selectOptions(SAM.id)
    await expect.element(page.getByRole("button", { name: "Approve" })).toBeVisible()
    await page.getByRole("button", { name: "Approve" }).click()
    await expect.poll(() => page.getByTestId("request-state").element().textContent).toContain("Approved")
    await expect.element(page.getByText("Approved by Sam Okafor. Published as ACL v4.")).toBeVisible()
  })

  it("a second admin can reject; the requester can withdraw", async () => {
    await renderAccess()
    await generate(WIDEN)
    await page.getByRole("button", { name: "Request 2nd admin approval" }).click()
    await page.getByRole("button", { name: "Withdraw" }).click()
    await expect.poll(() => page.getByTestId("request-state").element().textContent).toContain("Withdrawn")
    await page.getByRole("button", { name: "Start over" }).click()
    await generate(WIDEN)
    await page.getByRole("button", { name: "Request 2nd admin approval" }).click()
    await page.getByRole("combobox").selectOptions(SAM.id)
    await page.getByRole("button", { name: "Reject" }).click()
    await expect.poll(() => page.getByTestId("request-state").element().textContent).toContain("Rejected")
  })

  it("an expired request shows Expired and cannot be approved", async () => {
    const client = await renderAccess()
    await generate(WIDEN)
    await page.getByRole("button", { name: "Request 2nd admin approval" }).click()
    ;(client as ReturnType<typeof createMockAccessClient>).advance(8 * 86_400_000)
    await page.getByRole("combobox").selectOptions(SAM.id)
    await page.getByRole("button", { name: "Check status" }).click()
    await expect.poll(() => page.getByTestId("request-state").element().textContent).toContain("Expired")
    await expect.poll(() => page.getByTestId("access-request").element().textContent).toContain("expired after 7 days")
  })

  it("a stale request (the ACL moved) shows Stale", async () => {
    const client = (await renderAccess()) as ReturnType<typeof createMockAccessClient>
    await generate(WIDEN)
    await page.getByRole("button", { name: "Request 2nd admin approval" }).click()
    client.bumpAcl()
    await page.getByRole("button", { name: "Check status" }).click()
    await expect.poll(() => page.getByTestId("request-state").element().textContent).toContain("Stale")
  })

  it("a second approval request works after the first one was approved (TICK-1453)", async () => {
    await renderAccess()
    await generate(WIDEN)
    await page.getByRole("button", { name: "Request 2nd admin approval" }).click()
    await page.getByRole("combobox").selectOptions(SAM.id)
    await page.getByRole("button", { name: "Approve" }).click()
    await expect.element(page.getByText("Approved by Sam Okafor. Published as ACL v4.")).toBeVisible()
    await page.getByRole("button", { name: "Start over" }).click()
    await generate(WIDEN)
    await page.getByRole("button", { name: "Request 2nd admin approval" }).click()
    await expect.poll(() => page.getByTestId("request-state").element().textContent).toContain("Pending")
  })

  it("recovers from a stale request: start over and request again (TICK-1453)", async () => {
    const client = (await renderAccess()) as ReturnType<typeof createMockAccessClient>
    await generate(WIDEN)
    await page.getByRole("button", { name: "Request 2nd admin approval" }).click()
    client.bumpAcl()
    await page.getByRole("button", { name: "Check status" }).click()
    await expect.poll(() => page.getByTestId("request-state").element().textContent).toContain("Stale")
    await page.getByRole("button", { name: "Start over" }).click()
    await generate(WIDEN)
    await page.getByRole("button", { name: "Request 2nd admin approval" }).click()
    await expect.poll(() => page.getByTestId("request-state").element().textContent).toContain("Pending")
  })

  it("shows no decision button while the signed-in admin is unknown (whoami fails)", async () => {
    const client = { ...createMockAccessClient(), whoami: () => Promise.reject(new Error("offline")) }
    await renderState(fakeApi().api, <AccessDraftPage client={client} />)
    await expect.element(page.getByRole("heading", { name: "Loan application" })).toBeVisible()
    await generate(WIDEN)
    await page.getByRole("button", { name: "Request 2nd admin approval" }).click()
    await expect.poll(() => page.getByTestId("request-state").element().textContent).toContain("Pending")
    for (const name of ["Approve", "Reject", "Withdraw"]) expect(page.getByRole("button", { name }).elements().length).toBe(0)
  })

  it("the mock fails closed and follows the A1 status codes (412 stale base, 409 not_widening, unknown document is widening, 404 and 403 codes)", async () => {
    const client = createMockAccessClient()
    const wide = await client.draft({ prompt: WIDEN })
    const narrow = await client.draft({ prompt: NARROW })
    await expect(client.createRequest({ document: wide.document, masks: wide.masks, ai_run_id: null, base_acl_version: 2 })).rejects.toMatchObject({ status: 412 })
    await expect(client.createRequest({ document: narrow.document, masks: narrow.masks, ai_run_id: null, base_acl_version: 3 })).rejects.toMatchObject({ status: 409, code: "not_widening" })
    const unknown = { format: 1 as const, policies: [{ name: "x", ops: ["read" as const], when: { member_of: ["g-support"] } }] }
    expect((await client.evaluate({ document: unknown, masks: [] })).classification).toBe("widening")
    await expect(client.publish({ document: unknown, masks: [], ai_run_id: null })).rejects.toMatchObject({ status: 409, code: "second_approval_required" })
    await expect(client.approve("nope")).rejects.toMatchObject({ status: 404, code: "not_found" })
    const req = await client.createRequest({ document: wide.document, masks: wide.masks, ai_run_id: null, base_acl_version: 3 })
    client.actAs?.("a-sam")
    await expect(client.withdraw(req.id)).rejects.toMatchObject({ status: 403, code: "forbidden" })
  })

  it("Generate again after a decided request replaces the request panel with the draft actions", async () => {
    await renderAccess()
    await generate(WIDEN)
    await page.getByRole("button", { name: "Request 2nd admin approval" }).click()
    await page.getByRole("button", { name: "Withdraw" }).click()
    await expect.poll(() => page.getByTestId("request-state").element().textContent).toContain("Withdrawn")
    await page.getByRole("button", { name: "Generate again" }).click()
    await expect.element(page.getByRole("button", { name: "Request 2nd admin approval" })).toBeVisible()
    expect(page.getByTestId("access-request").elements().length).toBe(0)
  })

  it("an expired request frees the prompt again", async () => {
    const client = (await renderAccess()) as ReturnType<typeof createMockAccessClient>
    await generate(WIDEN)
    await page.getByRole("button", { name: "Request 2nd admin approval" }).click()
    client.advance(8 * 86_400_000)
    await page.getByRole("button", { name: "Check status" }).click()
    await expect.poll(() => page.getByTestId("request-state").element().textContent).toContain("Expired")
    await expect.element(page.getByRole("textbox", { name: "Describe the access you want" })).toBeEnabled()
  })

  it("mock shapes: draft, evaluate and groups answer the ADR-012-A1 members", async () => {
    const client = createMockAccessClient()
    const d = await client.draft({ prompt: WIDEN })
    expect(Object.keys(d).sort()).toEqual(["ai_run_id", "changes", "document", "evaluate", "masks", "questions"])
    const e = await client.evaluate({ document: d.document, masks: d.masks })
    expect(Object.keys(e).sort()).toEqual(["classification", "impact", "problems"])
    expect((await client.groups()).items[0]).toEqual({ id: expect.any(String), name: expect.any(String), path: expect.any(String) })
    await expect(client.publish({ document: d.document, masks: d.masks, ai_run_id: d.ai_run_id })).rejects.toMatchObject({ status: 409, code: "second_approval_required" })
  })

  it("axe is clean in the empty, widening and request states", async () => {
    await renderAccess()
    await page.getByRole("textbox", { name: "Describe the access you want" }).fill(WIDEN)
    expect(await axe()).toEqual([])
    await generate(WIDEN)
    await expect.element(page.getByTestId("widening-warning")).toBeVisible()
    expect(await axe()).toEqual([])
    await page.getByRole("button", { name: "Request 2nd admin approval" }).click()
    await expect.element(page.getByText("Waiting for second admin")).toBeVisible()
    expect(await axe()).toEqual([])
  })

  it("keyboard: type, Enter generates, Tab reaches the request button and Enter activates it", async () => {
    await renderAccess()
    await page.getByRole("textbox", { name: "Describe the access you want" }).click()
    await userEvent.keyboard(WIDEN)
    await userEvent.keyboard("{Enter}")
    await expect.element(page.getByTestId("widening-warning")).toBeVisible()
    page.getByRole("button", { name: "Request 2nd admin approval" }).element().focus()
    await userEvent.keyboard("{Enter}")
    await expect.element(page.getByText("Waiting for second admin")).toBeVisible()
  })
})

// ADR-010-A7 rule A7-9: a policy's `fields` list is shown, survives load and save unchanged, and is classified.
describe("draft: access policy write fields", () => {
  const rule = (name: string, fields?: string[]): AccessPolicy => ({ name, ops: ["read", "write"], when: { member_of: ["g-support"] }, ...(fields ? { fields } : {}) })
  const doc = (...policies: AccessPolicy[]): AccessDocument => ({ format: 1, policies })
  const LOADED = doc(rule("requester_new", ["short_description", "description"]), rule("desk"))

  /** The page on a client whose draft is `LOADED`, with what it sends back on save. */
  async function renderFields(published: AccessDocument, loaded: AccessDocument = LOADED) {
    const base = createMockAccessClient({ published: { document: published, masks: [] } })
    const sent: string[] = []
    const client: AccessClient = {
      ...base,
      draft: async (req) => ({ ...(await base.draft(req)), document: structuredClone(loaded), masks: [], evaluate: await base.evaluate({ document: loaded, masks: [] }) }),
      publish: async (req) => (sent.push(JSON.stringify(req.document)), base.publish(req)),
      createRequest: async (req) => (sent.push(JSON.stringify(req.document)), base.createRequest(req)),
    }
    await renderState(fakeApi().api, <AccessDraftPage client={client} />)
    await expect.element(page.getByRole("heading", { name: "Loan application" })).toBeVisible()
    await generate(NARROW)
    return { base, sent }
  }

  it("shows 'may write' on a rule with a list, and nothing on a rule without one", async () => {
    await renderFields(doc(rule("requester_new"), rule("desk")))
    await expect.element(page.getByText("may write: short_description, description")).toBeVisible()
    expect(page.getByText(/may write:/).elements()).toHaveLength(1)
    expect(await axe()).toEqual([])
  })

  it("shows 'may write: none' for an empty list rather than a blank", async () => {
    await renderFields(doc(rule("requester_new"), rule("desk")), doc(rule("requester_new", []), rule("desk")))
    await expect.element(page.getByText("may write: none")).toBeVisible()
    expect(page.getByText(/may write:/).elements()).toHaveLength(1)
  })

  it("publishes a narrowing change with the lists byte for byte", async () => {
    const { sent } = await renderFields(doc(rule("requester_new"), rule("desk")))
    await page.getByRole("button", { name: "Publish" }).click()
    await expect.element(page.getByTestId("access-published")).toBeVisible()
    expect(sent).toEqual([JSON.stringify(LOADED)])
    expect(sent[0]).not.toContain('"fields":null')
    expect(Object.keys((JSON.parse(sent[0]!) as AccessDocument).policies[1]!)).toEqual(["name", "ops", "when"])
  })

  it("a widening change goes to a change request, which reads back byte for byte", async () => {
    const { base, sent } = await renderFields(doc(rule("requester_new", ["short_description"]), rule("desk")))
    await page.getByRole("button", { name: "Request 2nd admin approval" }).click()
    await expect.element(page.getByText("Waiting for second admin")).toBeVisible()
    expect(sent).toEqual([JSON.stringify(LOADED)])
    expect(JSON.stringify((await base.getRequest("cr-1")).rules)).toBe(JSON.stringify(LOADED))
  })

  it.each([
    ["adding a list", rule("r"), rule("r", ["a"]), "narrowing"],
    ["shrinking a list", rule("r", ["a", "b"]), rule("r", ["a"]), "narrowing"],
    ["removing a list", rule("r", ["a"]), rule("r"), "widening"],
    ["growing a list", rule("r", ["a"]), rule("r", ["a", "b"]), "widening"],
    ["swapping a field", rule("r", ["a"]), rule("r", ["b"]), "widening"],
    ["keeping a list", rule("r", ["a", "b"]), rule("r", ["b", "a"]), "narrowing"],
  ])("classifies %s", async (_what, before, after, expected) => {
    expect(classifyFields(doc(before), doc(after))).toBe(expected)
    const client = createMockAccessClient({ published: { document: doc(before), masks: [] } })
    expect((await client.evaluate({ document: doc(after), masks: [] })).classification).toBe(expected)
  })

  it("does not classify a change that is more than the lists, so the mock fails closed", () => {
    expect(classifyFields(doc(rule("r")), doc(rule("other", ["a"])))).toBeUndefined()
    expect(classifyFields(doc(rule("r")), doc(rule("r"), rule("s")))).toBeUndefined()
  })
})
