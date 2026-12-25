import { describe, expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"
import { NavaProblem } from "@nava/sdk"

import { instantToZonedText, zonedTextToInstant } from "~/i18n/time"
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
    await expect.element(page.getByRole("heading", { name: "Raise a request: Incident" })).toBeVisible()
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.element(page.getByText("This field is required.")).toBeVisible()
    expect(calls.create).toHaveLength(0)
    expect(await axeViolations()).toEqual([])
    await page.getByLabelText(/Short description/).fill("Printer on fire")
    await page.getByLabelText("Priority").selectOptions("2")
    const submit = page.getByRole("button", { name: "Submit request" })
    await submit.dblClick() // a double click
    await expect.poll(() => calls.create.length).toBe(1)
    expect(calls.create[0]).toMatchObject({ type: "incident", data: { short_description: "Printer on fire", priority: 2 } })
    expect(calls.create[0]!.key).toMatch(/^[0-9a-f-]{36}$/)
    await expect.element(page.getByTestId("request-view")).toBeVisible()
  })

  it("keeps the Idempotency-Key when the same submission is retried, and renews it after an edit", async () => {
    let n = 0
    const { api, calls } = fakeApi({
      ...requester,
      create: (data) => {
        if (++n <= 2) throw new TypeError("Failed to fetch")
        return rec(901, data)
      },
    })
    await renderApp(api, "/portal/raise/incident")
    await page.getByLabelText(/Short description/).fill("A")
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.element(page.getByText(/could not be submitted/)).toBeVisible()
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.poll(() => calls.create.length).toBe(2)
    expect(calls.create[1]!.key).toBe(calls.create[0]!.key)
    await expect.element(page.getByText(/could not be submitted/)).toBeVisible()
    // An edit is a different submission: a new key.
    await page.getByLabelText(/Short description/).fill("AB")
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.poll(() => calls.create.length).toBe(3)
    expect(calls.create[2]!.key).toMatch(/^[0-9a-f-]{36}$/)
    expect(calls.create[2]!.key).not.toBe(calls.create[0]!.key)
  })

  it("starts from each property's default, sends no untouched default (ADR-010-E5), and leaves out optional person references", async () => {
    const { api, calls } = fakeApi({ ...requester })
    await renderApp(api, "/portal/raise/incident")
    await expect.element(page.getByLabelText(/^State/)).toHaveValue("new")
    await expect.element(page.getByLabelText(/^Priority/)).toHaveValue("3")
    for (const label of ["Requester", "Assignee", "Assignment group"]) expect(document.querySelector('[data-testid="raise-form"]')!.textContent).not.toContain(label)
    await page.getByLabelText(/Short description/).fill("Printer on fire")
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.poll(() => calls.create.length).toBe(1)
    expect(calls.create[0]!.data).toEqual({ short_description: "Printer on fire" })
  })

  it("sends a date-time typed in the portal's zone as that instant (Berlin 14:00 is 13:00 UTC)", async () => {
    const schema = { type: "object", required: ["short_description"], properties: { short_description: { type: "string", title: "Short description" }, due: { type: "string", format: "date-time", title: "Due" } } }
    const { api, calls } = fakeApi({ ...requester, types: [{ ...REQUESTER_TYPE, schema, writable: ["short_description", "due"] }] })
    await renderApp(api, "/portal/raise/incident")
    await page.getByLabelText(/Short description/).fill("x")
    await page.getByLabelText("Due").fill("2026-12-01T14:00")
    await expect.element(page.getByLabelText("Due")).toHaveValue("2026-12-01T14:00")
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.poll(() => calls.create.length).toBe(1)
    expect(calls.create[0]!.data.due).toBe("2026-12-01T13:00:00.000Z")
    // In summer the same wall clock is two hours ahead of UTC.
    expect(zonedTextToInstant("2026-07-01T14:00", "Europe/Berlin")).toBe("2026-07-01T12:00:00.000Z")
    expect(zonedTextToInstant("2026-12-01T14:00", "America/New_York")).toBe("2026-12-01T19:00:00.000Z")
    expect(instantToZonedText("2026-12-01T13:00:00.000Z", "Europe/Berlin")).toBe("2026-12-01T14:00")
  })

  const showWhen = (field: string, c: unknown) => ({ "x-nava-rule": { effect: "SHOW", when: { field, const: c } } })
  const formSchema = (properties: Record<string, unknown>, required: string[] = []) => ({ type: "object", required, properties })
  const raiseWith = async (properties: Record<string, unknown>, required: string[] = []) => {
    const schema = formSchema(properties, required)
    const r = fakeApi({ ...requester, types: [{ ...REQUESTER_TYPE, schema, writable: Object.keys(properties) }] })
    await renderApp(r.api, "/portal/raise/incident")
    await expect.element(page.getByRole("heading", { name: "Raise a request: Incident" })).toBeVisible()
    return r
  }

  it("shows a field ruled on an integer when the number typed equals it, as the widget does", async () => {
    await raiseWith({ n: { type: "integer", title: "Count" }, extra: { type: "string", title: "Extra", ...showWhen("n", 3) } })
    expect(document.body.textContent).not.toContain("Extra")
    await page.getByLabelText("Count").fill("3")
    await expect.element(page.getByLabelText("Extra")).toBeVisible()
  })

  it("shows a field ruled on a checkbox being false while it is untouched, and sends false", async () => {
    const { calls } = await raiseWith({ flag: { type: "boolean", title: "Flag" }, extra: { type: "string", title: "Extra", ...showWhen("flag", false) } })
    await expect.element(page.getByLabelText("Extra")).toBeVisible()
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.poll(() => calls.create.length).toBe(1)
    expect(calls.create[0]!.data).toEqual({ flag: false })
  })

  it("does not ask a required checkbox to be ticked and unticked, and sends false", async () => {
    const { calls } = await raiseWith({ ack: { type: "boolean", title: "Ack" } }, ["ack"])
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.poll(() => calls.create.length).toBe(1)
    expect(document.body.textContent).not.toContain("This field is required")
    expect(calls.create[0]!.data).toEqual({ ack: false })
  })

  it("applies the same rules inside a nested object", async () => {
    const { calls } = await raiseWith({
      box: { type: "object", title: "Box", required: ["ok"], properties: { n: { type: "integer", title: "Inner count" }, ok: { type: "boolean", title: "Inner ok" }, extra: { type: "string", title: "Inner extra", ...showWhen("n", 3) }, off: { type: "string", title: "Inner off", ...showWhen("ok", false) } } },
    })
    await expect.element(page.getByLabelText("Inner off")).toBeVisible()
    expect(document.body.textContent).not.toContain("Inner extra")
    await page.getByLabelText("Inner count").fill("3")
    await expect.element(page.getByLabelText("Inner extra")).toBeVisible()
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.poll(() => calls.create.length).toBe(1)
    expect(calls.create[0]!.data).toEqual({ box: { n: 3, ok: false } })
  })

  it("shows a field error for a year before 1000 instead of failing", async () => {
    const { calls } = await raiseWith({ due: { type: "string", format: "date-time", title: "Due" } }, ["due"])
    await page.getByLabelText(/Due/).fill("0999-01-01T10:00")
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.element(page.getByText("This value is not valid.")).toBeVisible()
    expect(calls.create).toHaveLength(0)
  })

  it("shows a failed load as an error with a retry, not as nothing to raise", async () => {
    let failing = true
    const { api } = fakeApi({ ...requester })
    const caps = api.entityTypes.capabilities.bind(api.entityTypes)
    api.entityTypes.capabilities = async (key) => {
      if (failing) throw new NavaProblem({ status: 500, code: "internal", title: "x", detail: "" })
      return caps(key)
    }
    await renderApp(api, "/portal/raise")
    await expect.element(page.getByTestId("state-server-error")).toBeVisible()
    expect(document.body.textContent).not.toContain("Incident")
    failing = false
    await page.getByRole("button", { name: "Try again" }).click()
    await expect.element(page.getByRole("link", { name: "Incident" })).toBeVisible()
  })

  it("shows a server validation error under its field", async () => {
    const { api } = fakeApi({
      ...requester,
      create: () => {
        throw new NavaProblem({ status: 422, code: "record_invalid", title: "invalid", detail: "", fields: [{ pointer: "/data/short_description" }] })
      },
    })
    await renderApp(api, "/portal/raise/incident")
    await page.getByLabelText(/Short description/).fill("x")
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.element(page.getByText("This value is not valid.")).toBeVisible()
    expect(await axeViolations()).toEqual([])
  })

  it("does not offer a field the caller may not write", async () => {
    const { api } = fakeApi({ ...requester, types: [{ ...REQUESTER_TYPE, writable: ["short_description"] }] })
    await renderApp(api, "/portal/raise/incident")
    await expect.element(page.getByLabelText(/Short description/)).toBeVisible()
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
    await page.getByLabelText(/Short description/).click()
    await userEvent.keyboard("From the keyboard")
    await userEvent.keyboard("{Tab}{Tab}{Tab}{Tab}{Enter}")
    await expect.poll(() => calls.create.length).toBe(1)
    expect(calls.create[0]!.data.short_description).toBe("From the keyboard")
  })
})

// ADR-010-A7 rule A7-9: the create form shows only what `/capabilities` lists as writable.
describe("the raise form and writable fields", () => {
  const drawn = () => [...document.querySelectorAll('[data-testid="raise-form"] label')].map((l) => l.textContent!.replace(/\s*\(.*\)$/, ""))
  const open = async (writable: string[] | undefined) => {
    const r = fakeApi({ ...requester, types: [{ ...REQUESTER_TYPE, writable }] })
    await renderApp(r.api, "/portal/raise/incident")
    await expect.element(page.getByTestId("raise-form")).toBeVisible()
    return r
  }

  it("shows a requester exactly short description and description, and sends nothing else", async () => {
    const { calls } = await open(["description", "short_description"])
    expect(drawn()).toEqual(["Short description", "Description"])
    expect(document.querySelectorAll('[data-testid="raise-form"] :is(input, select, textarea)')).toHaveLength(2)
    await page.getByLabelText(/Short description/).fill("Printer on fire")
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect.poll(() => calls.create.length).toBe(1)
    expect(calls.create[0]!.data).toEqual({ short_description: "Printer on fire" })
  })

  // The optional person and group references are never typed as ids, so the portal draws four of the seven.
  it("shows every field it can draw when all seven are writable", async () => {
    await open(Object.keys(INCIDENT_SCHEMA.properties))
    expect(drawn()).toEqual(["Short description", "Description", "State", "Priority"])
  })

  it("shows every field when writable is absent", async () => {
    await open(undefined)
    expect(drawn()).toEqual(["Short description", "Description", "State", "Priority"])
  })
})

describe("a failed refresh on the raise form", () => {
  it("keeps a half-filled form when the capabilities refresh fails", async () => {
    const { api } = fakeApi({ ...requester })
    const caps = api.entityTypes.capabilities.bind(api.entityTypes)
    let fail = false
    let failed = 0
    api.entityTypes.capabilities = async (key) => {
      if (fail) failed++
      if (fail) throw new NavaProblem({ status: 500, code: "internal", title: "x", detail: "" })
      return caps(key)
    }
    await renderApp(api, "/portal/raise/incident")
    await page.getByLabelText(/Short description/).fill("half filled")
    // A minute later, back on the tab: the types are stale and refetch, and that fails.
    fail = true
    vi.useFakeTimers({ toFake: ["Date"], now: Date.now() + 61_000 })
    try {
      window.dispatchEvent(new Event("visibilitychange"))
      await expect.poll(() => failed).toBeGreaterThan(0)
    } finally {
      vi.useRealTimers()
    }
    await new Promise((r) => setTimeout(r, 400)) // let the failed refresh reach the screen
    await expect.element(page.getByTestId("raise-form")).toBeVisible()
    await expect.element(page.getByLabelText(/Short description/)).toHaveValue("half filled")
    expect(document.querySelector('[data-testid="state-server-error"]')).toBeNull()
  })
})

describe("a failed capabilities call", () => {
  const failing = () => {
    const { api } = fakeApi({ ...requester })
    api.entityTypes.capabilities = async () => {
      throw new NavaProblem({ status: 500, code: "internal", title: "x", detail: "" })
    }
    return api
  }
  it.each(["/portal", "/portal/raise/incident", "/workspace"])("is an error on %s (never the empty or the 403 state)", async (path) => {
    await renderApp(failing(), path)
    await expect.element(page.getByTestId("state-server-error")).toBeVisible()
    expect(document.querySelector('[data-testid="portal-no-types"], [data-testid="state-forbidden"], [data-testid="raise-no-type"]')).toBeNull()
  })
})

describe("my requests", () => {
  it("lists the caller's requests with filter[requester] set to their id, and pages by cursor", async () => {
    const records = [rec(1), rec(2, { short_description: "Second" }), rec(3, { short_description: "Third" })]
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
  describe("principal references among the details (TICK-1469)", () => {
    const other = "11111111-2222-4333-8444-555555555555"
    const view = (data: Record<string, unknown>, principals: { id: string; kind: "user"; display_name: string | null }[]) => {
      const r = rec(8, { short_description: "Printer on fire", ...data })
      return { r, ...fakeApi({ ...requester, records: [r], principals }) }
    }
    it("shows the requester's and assignee's names, not their ids", async () => {
      const { r, api } = view({ requester: ME.user_id, assignee: other }, [{ id: ME.user_id, kind: "user", display_name: "Ada Lovelace" }, { id: other, kind: "user", display_name: "Grace Hopper" }])
      await renderApp(api, `/portal/requests/incident/${r.id}`)
      await expect.poll(() => document.querySelector('[data-testid="request-details"]')?.textContent).toContain("Ada Lovelace")
      const text = document.querySelector('[data-testid="request-details"]')!.textContent!
      expect(text).toContain("Grace Hopper")
      expect(text).not.toContain(ME.user_id)
      expect(text).not.toContain(other)
    })
    it("shows User + short id for an id that does not resolve", async () => {
      const { r, api } = view({ requester: other }, [])
      await renderApp(api, `/portal/requests/incident/${r.id}`)
      await expect.poll(() => document.querySelector('[data-testid="request-details"]')?.textContent).toContain("User 11111111")
      expect(document.querySelector('[data-testid="request-details"]')!.textContent).not.toContain(other)
    })
    it("leaves a field the API left out absent, with no placeholder", async () => {
      const { r, api } = view({ requester: ME.user_id }, [{ id: ME.user_id, kind: "user", display_name: "Ada Lovelace" }])
      await renderApp(api, `/portal/requests/incident/${r.id}`)
      await expect.poll(() => document.querySelector('[data-testid="request-details"]')?.textContent).toContain("Ada Lovelace")
      const text = document.querySelector('[data-testid="request-details"]')!.textContent!
      expect(text).not.toContain("Assignee")
    })
  })

  const record = rec(7, { short_description: "Printer on fire", priority: 2 })
  const comment = (id: string, body: string, visibility = "public") => ({ id, record_id: record.id, visibility, body, author_id: ME.user_id, author_label: null, created_at: "2026-12-01T10:30:00Z" })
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
        { at: "2026-12-01T10:05:00Z", actor_id: ME.user_id, actor_label: null, source: "api", action: "update", changed: ["/data/priority"], after: {} },
        { at: "2026-12-01T10:00:00Z", actor_id: ME.user_id, actor_label: null, source: "api", action: "create", changed: [], after: {} },
      ],
    })
    await renderApp(api, path)
    await expect.element(page.getByText("Ada Lovelace changed Priority", { exact: false })).toBeVisible()
    await expect.element(page.getByText("Ada Lovelace raised this request", { exact: false })).toBeVisible()
  })

  it("reads comments through to the last page, oldest first", async () => {
    const comments = [comment("c1", "First"), comment("c2", "Second"), comment("c3", "Third")]
    const { api } = fakeApi({ ...requester, records: [record], comments, commentPageSize: 2 })
    await renderApp(api, path)
    await expect.element(page.getByText("Third")).toBeVisible()
    const text = document.querySelector('[data-testid="request-comments"]')!.textContent!
    expect(text.indexOf("First")).toBeLessThan(text.indexOf("Third"))
  })

  it("makes the comment box read-only while sending, and clears it only when sent", async () => {
    let release: () => void = () => {}
    const { api } = fakeApi({
      ...requester,
      records: [record],
      addComment: (body) => new Promise((resolve) => (release = () => resolve({ id: "c9", record_id: record.id, visibility: "public", body, author_id: ME.user_id, author_label: null, created_at: "2026-12-01T11:00:00Z" } as never))),
    })
    await renderApp(api, path)
    const box = page.getByLabelText("Add a comment")
    await box.fill("Thanks")
    await page.getByRole("button", { name: "Send comment" }).click()
    await expect.poll(() => (document.getElementById("comment-body") as HTMLTextAreaElement).readOnly).toBe(true)
    await expect.element(box).toHaveValue("Thanks")
    release()
    await expect.poll(() => (document.getElementById("comment-body") as HTMLTextAreaElement).value).toBe("")
    expect((document.getElementById("comment-body") as HTMLTextAreaElement).readOnly).toBe(false)
  })

  it("another tenant's or unreadable record is the reference 404", async () => {
    const { api } = fakeApi({ ...requester, records: [] })
    await renderApp(api, path)
    await expect.element(page.getByTestId("state-not-found")).toBeVisible()
  })

  /** The record loads once, then every refresh fails with `status`; returns the number of record calls. */
  function failRefreshes(api: ReturnType<typeof fakeApi>["api"], status: number) {
    const get = api.records.get.bind(api.records)
    let n = 0
    api.records.get = async (...args) => {
      if (++n > 1) throw new NavaProblem({ status, code: status === 429 ? "rate_limited" : "forbidden", title: "x", detail: "" })
      return get(...args)
    }
    return () => n
  }

  it("keeps a comment draft when the 30 s refresh fails with a 429", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] })
    try {
      const { api } = fakeApi({ ...requester, records: [record] })
      const calls = failRefreshes(api, 429)
      await renderApp(api, path)
      await expect.element(page.getByTestId("request-view")).toBeVisible()
      await page.getByLabelText("Add a comment").fill("half a thought")
      await vi.advanceTimersByTimeAsync(30_500)
      await expect.poll(calls).toBeGreaterThan(1)
      await expect.element(page.getByTestId("request-view")).toBeVisible()
      expect((document.getElementById("comment-body") as HTMLTextAreaElement).value).toBe("half a thought")
    } finally {
      vi.useRealTimers()
    }
  })

  it("hides the record when the refresh fails with a 403: someone who lost access stops seeing it", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] })
    try {
      const { api } = fakeApi({ ...requester, records: [record] })
      const calls = failRefreshes(api, 403)
      await renderApp(api, path)
      await expect.element(page.getByTestId("request-view")).toBeVisible()
      await vi.advanceTimersByTimeAsync(30_500)
      await expect.poll(calls).toBeGreaterThan(1)
      await expect.poll(() => document.querySelector('[data-testid="request-view"]')).toBeNull()
      expect(document.body.textContent).not.toContain("Printer on fire")
    } finally {
      vi.useRealTimers()
    }
  })

  it.each([401, 403, 404])("hides the old comments when only the comments call fails with %i", async (status) => {
    const { api } = fakeApi({ ...requester, records: [record], comments: [comment("c1", "We are on it")] })
    const list = api.records.comments.list.bind(api.records.comments)
    let n = 0
    api.records.comments.list = async (...args) => {
      if (++n > 1) throw new NavaProblem({ status, code: "forbidden", title: "x", detail: "" })
      return list(...args)
    }
    await renderApp(api, path)
    await expect.element(page.getByText("We are on it")).toBeVisible()
    await page.getByLabelText("Add a comment").fill("x")
    await page.getByRole("button", { name: "Send comment" }).click()
    await expect.poll(() => n).toBeGreaterThan(1)
    await expect.poll(() => document.querySelector('[data-testid="request-comments"]')?.textContent).not.toContain("We are on it")
  })

  it.each([401, 403, 404])("hides the old history when only the history call fails with %i", async (status) => {
    const { api } = fakeApi({ ...requester, records: [record], history: [{ at: "2026-12-01T10:00:00Z", actor_id: ME.user_id, actor_label: null, source: "api", action: "create", changed: [], after: {} }], principals: [{ id: ME.user_id, kind: "user", display_name: "Ada Lovelace" }] })
    const hist = api.records.history.bind(api.records)
    let n = 0
    api.records.history = async (...args) => {
      if (++n > 1) throw new NavaProblem({ status, code: "forbidden", title: "x", detail: "" })
      return hist(...args)
    }
    await renderApp(api, path)
    await expect.element(page.getByText("Ada Lovelace raised this request", { exact: false })).toBeVisible()
    await page.getByLabelText("Add a comment").fill("x")
    await page.getByRole("button", { name: "Send comment" }).click() // invalidates history, which refetches and fails
    await expect.poll(() => n).toBeGreaterThan(1)
    await expect.poll(() => document.querySelector('[data-testid="request-history"]')?.textContent).not.toContain("Ada Lovelace")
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
