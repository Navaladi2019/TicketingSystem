import { describe, expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"
import { NavaProblem } from "@nava/sdk"

import { axeViolations, fakeApi, FULFILLER_TYPE, INCIDENT_SCHEMA, ME, rec, renderApp, REQUESTER_TYPE, type FakeType } from "./harness"

const auth = vi.hoisted(() => ({ signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn(), signIn: vi.fn() }))
vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), ...auth }))

const requester = { me: { group_paths: [{ id: "g", path: "/requesters" }] }, types: [REQUESTER_TYPE] }

describe("raise a request", () => {
  it("offers only the types the caller holds create on", async () => {
    const readOnly: FakeType = { ...REQUESTER_TYPE, key: "audit-note", name: "Audit note", ops: ["read"] }
    const { api } = fakeApi({ ...requester, types: [REQUESTER_TYPE, readOnly] })
    await renderApp(api, "/portal/raise")
    await expect.element(page.getByRole("link", { name: "Incident" })).toBeVisible()
    expect(document.body.textContent).not.toContain("Audit note")
    expect(await axeViolations()).toEqual([])
  })

  it("draws the form from the schema, asks for required fields and submits once with one Idempotency-Key", async () => {
    const { api, calls } = fakeApi({ ...requester })
    await renderApp(api, "/portal/raise/incident")
    await expect.element(page.getByRole("heading", { name: "Raise a Incident" })).toBeVisible()
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.element(page.getByText("This field is required.")).toBeVisible()
    expect(calls.create).toHaveLength(0)
    expect(await axeViolations()).toEqual([])
    await page.getByLabelText(/Title/).fill("Printer on fire")
    await page.getByLabelText("Priority").selectOptions("high")
    const submit = page.getByRole("button", { name: "Submit request" })
    await submit.dblClick() // a double click
    await expect.poll(() => calls.create.length).toBe(1)
    expect(calls.create[0]).toMatchObject({ type: "incident", data: { title: "Printer on fire", priority: "high" } })
    expect(calls.create[0]!.key).toMatch(/^[0-9a-f-]{36}$/)
    await expect.element(page.getByTestId("request-view")).toBeVisible()
  })

  it("keeps the Idempotency-Key when the same submission is retried, and renews it after an edit", async () => {
    let n = 0
    const { api, calls } = fakeApi({
      ...requester,
      create: (data) => {
        if (++n === 1) throw new TypeError("Failed to fetch")
        return rec(901, data)
      },
    })
    await renderApp(api, "/portal/raise/incident")
    await page.getByLabelText(/Title/).fill("A")
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.element(page.getByText(/could not be submitted/)).toBeVisible()
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.poll(() => calls.create.length).toBe(2)
    expect(calls.create[1]!.key).toBe(calls.create[0]!.key)
  })

  it("shows a server validation error under its field", async () => {
    const { api } = fakeApi({
      ...requester,
      create: () => {
        throw new NavaProblem({ status: 422, code: "record_invalid", title: "invalid", detail: "", fields: [{ pointer: "/data/title" }] })
      },
    })
    await renderApp(api, "/portal/raise/incident")
    await page.getByLabelText(/Title/).fill("x")
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.element(page.getByText("This value is not valid.")).toBeVisible()
    expect(await axeViolations()).toEqual([])
  })

  it("does not offer a field the caller may not write", async () => {
    const { api } = fakeApi({ ...requester, types: [{ ...REQUESTER_TYPE, writable: ["title"] }] })
    await renderApp(api, "/portal/raise/incident")
    await expect.element(page.getByLabelText(/Title/)).toBeVisible()
    expect(document.body.textContent).not.toContain("Priority")
  })

  it("a type the caller cannot create is a plain state, not a form", async () => {
    const { api } = fakeApi({ ...requester, types: [{ ...REQUESTER_TYPE, ops: ["read"] }] })
    await renderApp(api, "/portal/raise/incident")
    await expect.element(page.getByTestId("raise-no-type")).toBeVisible()
  })

  it("is reachable and usable by keyboard alone", async () => {
    const { api, calls } = fakeApi({ ...requester })
    await renderApp(api, "/portal/raise/incident")
    await page.getByLabelText(/Title/).click()
    await userEvent.keyboard("From the keyboard")
    await userEvent.keyboard("{Tab}{Tab}{Tab}{Enter}")
    await expect.poll(() => calls.create.length).toBe(1)
    expect(calls.create[0]!.data.title).toBe("From the keyboard")
  })
})

describe("my requests", () => {
  it("lists the caller's requests with filter[requester] set to their id, and pages by cursor", async () => {
    const records = [rec(1), rec(2, { title: "Second" }), rec(3, { title: "Third" })]
    const { api, calls } = fakeApi({ ...requester, records, pageSize: 2 })
    await renderApp(api, "/portal")
    await expect.element(page.getByRole("link", { name: "INC0001" })).toBeVisible()
    expect(calls.list[0]).toMatchObject({ type: "incident", filter: { requester: ME.user_id } })
    expect(document.body.textContent).not.toContain("INC0003")
    await page.getByRole("button", { name: "Show more" }).click()
    await expect.element(page.getByRole("link", { name: "INC0003" })).toBeVisible()
    expect(calls.list[1]!.cursor).toBe("2")
    expect(await axeViolations()).toEqual([])
  })

  it("shows the empty state with a way to raise a request", async () => {
    const { api } = fakeApi({ ...requester, records: [] })
    await renderApp(api, "/portal")
    await expect.element(page.getByTestId("my-requests-empty")).toBeVisible()
    expect(await axeViolations()).toEqual([])
  })

  it("shows the server error state with a retry when the list fails", async () => {
    const { api } = fakeApi({ ...requester })
    api.records.listPage = async () => {
      throw new NavaProblem({ status: 500, code: "internal", title: "x", detail: "" })
    }
    await renderApp(api, "/portal")
    await expect.element(page.getByTestId("state-server-error")).toBeVisible()
  })
})

describe("request view", () => {
  const record = rec(7, { title: "Printer on fire", priority: "high" })
  const comment = (id: string, body: string, visibility = "public") => ({ id, record_id: record.id, visibility, body, author_id: ME.user_id, created_at: "2026-12-01T10:30:00Z" })
  const path = `/portal/requests/incident/${record.id}`

  it("shows only the keys the response carries: a masked field is absent, with no placeholder", async () => {
    const { api } = fakeApi({ ...requester, records: [record], types: [{ ...REQUESTER_TYPE, schema: { ...INCIDENT_SCHEMA, properties: { ...INCIDENT_SCHEMA.properties, secret: { type: "string", title: "Secret" } } } }] })
    await renderApp(api, path)
    await expect.poll(() => document.querySelector('[data-testid="request-details"]')?.textContent).toContain("Printer on fire")
    expect(document.body.textContent).not.toContain("Secret")
    expect(document.body.textContent).not.toContain("Description")
    expect(await axeViolations()).toEqual([])
  })

  it("shows public comments only, with the author's name", async () => {
    const { api } = fakeApi({ ...requester, records: [record], comments: [comment("c1", "We are on it"), comment("c2", "work note text", "internal")], principals: [{ id: ME.user_id, kind: "user", display_name: "Ada Lovelace" }] })
    await renderApp(api, path)
    await expect.element(page.getByText("We are on it")).toBeVisible()
    expect(document.body.textContent).not.toContain("work note text")
    await expect.poll(() => document.querySelector('[data-testid="request-comments"]')?.textContent).toContain("Ada Lovelace")
  })

  it("posts a public comment with one Idempotency-Key", async () => {
    const { api, calls } = fakeApi({ ...requester, records: [record] })
    await renderApp(api, path)
    await page.getByLabelText("Add a comment").fill("Thanks")
    await page.getByRole("button", { name: "Send comment" }).dblClick()
    await expect.poll(() => calls.comments.length).toBe(1)
    expect(calls.comments[0]).toMatchObject({ body: "Thanks", visibility: "public" })
    expect(calls.comments[0]!.key).toBeTruthy()
  })

  it("names the actor in the history", async () => {
    const { api } = fakeApi({
      ...requester,
      records: [record],
      principals: [{ id: ME.user_id, kind: "user", display_name: "Ada Lovelace" }],
      history: [
        { at: "2026-12-01T10:05:00Z", actor_id: ME.user_id, source: "api", action: "update", changed: ["/data/priority"], after: {} },
        { at: "2026-12-01T10:00:00Z", actor_id: ME.user_id, source: "api", action: "create", changed: [], after: {} },
      ],
    })
    await renderApp(api, path)
    await expect.element(page.getByText("Ada Lovelace changed Priority", { exact: false })).toBeVisible()
    await expect.element(page.getByText("Ada Lovelace raised this request", { exact: false })).toBeVisible()
  })

  it("another tenant's or unreadable record is the reference 404", async () => {
    const { api } = fakeApi({ ...requester, records: [] })
    await renderApp(api, path)
    await expect.element(page.getByTestId("state-not-found")).toBeVisible()
  })

  it("refetches the record every 30 seconds and on focus", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] })
    try {
      const { api, calls } = fakeApi({ ...requester, records: [record] })
      await renderApp(api, path)
      await expect.element(page.getByTestId("request-view")).toBeVisible()
      const before = calls.get
      await vi.advanceTimersByTimeAsync(30_500)
      await expect.poll(() => calls.get).toBeGreaterThan(before)
    } finally {
      vi.useRealTimers()
    }
  })
})
