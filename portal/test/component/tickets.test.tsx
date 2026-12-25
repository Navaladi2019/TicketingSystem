import { afterEach, beforeEach, describe, expect, it } from "vitest"
import { page, userEvent } from "vitest/browser"
import { cleanup } from "vitest-browser-react"

import { problem, signedIn, ticket } from "./fake"
import { expectAccessible, open, text } from "./harness"

const h1 = (name: string) => page.getByRole("heading", { level: 1, name })
const button = (name: string) => page.getByRole("button", { name })
const link = (name: string) => page.getByRole("link", { name })
const at = `/portal/tickets/delivery/${ticket().id}`
const commentsPath = `/api/v1/records/delivery/${ticket().id}/comments`
const STAFF = "99999999-9999-4999-8999-999999999999"
const comment = (over: Record<string, unknown>) => ({ id: crypto.randomUUID(), record_id: ticket().id, visibility: "public", author_id: null, author_label: "Acme", created_at: "2026-12-21T10:02:00Z", body: "", ...over })

beforeEach(() => window.localStorage.clear())
afterEach(async () => {
  await cleanup()
  await page.viewport(1280, 800)
})

const noSidewaysScroll = () => expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(window.innerWidth)

describe("My tickets", () => {
  it("lists own tickets with a skip link, the header and the zone", async () => {
    const { server } = await open(signedIn())
    await expect.element(h1("My tickets")).toHaveFocus()
    await expect.element(link("CASE-0412")).toBeVisible()
    expect(text()).toContain("Parcel arrived with a broken lid")
    expect(text()).toContain("In progress")
    expect(text()).toContain("Times are shown in Europe/London.")
    await expect.element(link("Skip to content")).toBeInTheDocument()
    await expect.element(link("Acme")).toHaveAttribute("href", "/portal/")
    expect([...server.of("GET /api/v1/records/delivery")[0]!.search.keys()]).not.toContain("filter[requester]")
    await expectAccessible()
  })

  it("stacks each row at 320 px", async () => {
    await page.viewport(320, 800)
    await open(signedIn())
    await expect.element(link("CASE-0412")).toBeVisible()
    await expect.element(page.getByText(/^Updated 21 Dec 2026/)).toBeVisible()
    noSidewaysScroll()
    await expectAccessible()
  })

  it("leaves out the columns the customer may not see", async () => {
    await open(
      signedIn({
        "GET /api/v1/entity-types/delivery": { body: { key: "delivery", version: 1, schema: { type: "object", properties: {} } } },
        "GET /api/v1/records/delivery": { body: { items: [ticket({ state: "", data: {} })] } },
      }),
    )
    await expect.element(link("CASE-0412")).toBeVisible()
    expect([...document.querySelectorAll("th")].map((e) => e.textContent)).toEqual(["Number", "Updated"])
  })

  it("shows more when there is another page", async () => {
    const second = ticket({ id: "44444444-4444-4444-8444-444444444444", number: "CASE-0001", updated_at: "2026-12-01T00:00:00Z" })
    await open(signedIn({ "GET /api/v1/records/delivery": (c) => ({ body: c.search.get("cursor") ? { items: [second] } : { items: [ticket()], next_cursor: "n" } }) }))
    await userEvent.click(button("Show more"))
    await expect.element(link("CASE-0001")).toBeVisible()
    await expect.element(button("Show more")).not.toBeInTheDocument()
  })

  it("has an empty state, a loading state and an error state", async () => {
    let fail = true
    let release = () => {}
    const { server } = await open(
      signedIn({
        "GET /api/v1/records/delivery": async () => {
          if (!fail) return { body: { items: [] } }
          await new Promise<void>((r) => (release = r))
          return problem(500, "internal_error")
        },
      }),
    )
    await expect.element(page.getByRole("status")).toHaveTextContent("Loading your tickets")
    await expectAccessible()
    await expect.poll(() => server.of("GET /api/v1/records/delivery").length).toBe(1)
    release()
    await expect.element(page.getByRole("heading", { name: "We couldn't load your tickets" })).toBeVisible()
    await expect.element(page.getByRole("alert")).toBeVisible()
    await expectAccessible()
    fail = false
    await userEvent.click(button("Try again"))
    await expect.element(page.getByRole("heading", { name: "You haven't raised a ticket yet" })).toBeVisible()
    expect(text()).toContain("When you raise one, you can follow it here.")
    await expectAccessible()
  })

  it("hides Raise a ticket, and why, when no type is open", async () => {
    const routes = signedIn({
      "GET /api/v1/entity-types/delivery/capabilities": { body: { ops: ["read"], readable: ["summary"], writable: [] } },
      "GET /api/v1/records/delivery": { body: { items: [] } },
    })
    await open(routes, "/portal/raise")
    await expect.element(h1("My tickets")).toBeVisible()
    await expect.element(page.getByRole("heading", { name: "You haven't raised a ticket yet" })).toBeVisible()
    expect(text()).not.toContain("Raise a ticket")
    expect(text()).not.toContain("When you raise one")
    expect(window.location.pathname).toBe("/portal/")
  })
})

describe("Raise", () => {
  const fill = async () => {
    await userEvent.fill(page.getByLabelText(/^Summary/), "Broken lid")
    await userEvent.fill(page.getByLabelText(/^Description/), "Cracked.")
  }

  it("asks which type when more than one is open", async () => {
    await open(
      signedIn({
        "GET /api/v1/entity-types": { body: { items: [{ key: "delivery", name: "Delivery problem" }, { key: "billing", name: "Billing question" }] } },
        "GET /api/v1/entity-types/billing": { body: { key: "billing", version: 1, schema: { type: "object", properties: {} } } },
        "GET /api/v1/entity-types/billing/capabilities": { body: { ops: ["read", "create"], readable: [], writable: [] } },
        "GET /api/v1/records/billing": { body: { items: [] } },
      }),
      "/portal/raise",
    )
    await expect.element(h1("Raise a ticket")).toHaveFocus()
    await expect.element(link("Billing question")).toBeVisible()
    expect([...document.querySelectorAll("ul a")].map((a) => a.textContent)).toEqual(["Delivery problem", "Billing question"])
    await expectAccessible()
  })

  it("opens the only type's form with only writable fields", async () => {
    await open(signedIn({ "GET /api/v1/entity-types/delivery/capabilities": { body: { ops: ["create"], readable: ["summary", "description", "order_number"], writable: ["summary", "description"] } } }), "/portal/raise")
    await expect.element(page.getByRole("textbox", { name: "Summary (required)" })).toBeVisible()
    expect(text()).not.toContain("Order number")
    await expect.element(button("Submit ticket")).toBeVisible()
    await expect.element(button("Cancel")).toBeVisible()
    await expectAccessible()
  })

  it("lists the missing fields in a focused summary with links", async () => {
    await open(signedIn(), "/portal/raise/delivery")
    await userEvent.click(button("Submit ticket"))
    const summary = page.getByTestId("error-summary")
    await expect.element(summary).toHaveFocus()
    expect(text()).toContain("Fix the 2 fields marked below.")
    expect(text()).toContain("Enter a summary.")
    expect(text()).toContain("Enter a description.")
    await expectAccessible()
    await userEvent.click(summary.getByRole("link", { name: "Description" }))
    await expect.element(page.getByLabelText(/^Description/)).toHaveFocus()
    expect(window.location.hash).toBe("")
  })

  it("locks while submitting, keeps one key across a retry, then opens the ticket", async () => {
    let release = () => {}
    let n = 0
    const { server } = await open(
      signedIn({
        "POST /api/v1/records/delivery": async () => {
          if (n++) return { status: 201, body: ticket() }
          await new Promise<void>((r) => (release = r))
          return problem(500, "internal_error")
        },
      }),
      "/portal/raise/delivery",
    )
    await fill()
    await userEvent.click(button("Submit ticket"))
    await expect.element(button("Submitting…")).toHaveFocus()
    await expect.element(page.getByLabelText(/^Summary/)).toHaveAttribute("readonly")
    await expect.element(button("Cancel")).toBeDisabled()
    await expect.element(page.getByRole("status").filter({ hasText: "Submitting…" })).toBeInTheDocument()
    await userEvent.click(button("Submitting…"), { force: true })
    release()
    await expect.element(page.getByRole("alert")).toHaveTextContent("We couldn't submit your ticket. Nothing you typed is lost. Try again.")
    await expect.element(page.getByLabelText(/^Summary/)).toHaveValue("Broken lid")
    await expectAccessible()
    await userEvent.click(button("Submit ticket"))
    await expect.element(h1("Parcel arrived with a broken lid")).toBeVisible()
    const posts = server.of("POST /api/v1/records/delivery")
    expect(posts).toHaveLength(2)
    expect(posts[1]!.headers.get("Idempotency-Key")).toBe(posts[0]!.headers.get("Idempotency-Key"))
    expect(posts[0]!.body).toEqual({ data: { summary: "Broken lid", description: "Cracked." } })
  })

  it("has a loading state and a load error", async () => {
    let release = () => {}
    const { server } = await open(
      signedIn({
        "GET /api/v1/entity-types/delivery": async () => {
          await new Promise<void>((r) => (release = r))
          return problem(500, "internal_error")
        },
      }),
      "/portal/raise/delivery",
    )
    await expect.element(page.getByRole("status")).toHaveTextContent("Loading the form")
    await expect.poll(() => server.of("GET /api/v1/entity-types/delivery").length).toBe(1)
    release()
    await expect.element(h1("We couldn't load this page")).toBeVisible()
    await expectAccessible()
  })
})

describe("Ticket", () => {
  it("shows replies under the support name, never a staff id or a hidden field", async () => {
    const { server } = await open(
      signedIn({
        [`GET /api/v1/records/delivery/${ticket().id}`]: { body: ticket({ data: { ...ticket().data, requester: "11111111-1111-4111-8111-111111111111" } }) },
        [`GET ${commentsPath}`]: {
          body: { items: [comment({ body: "Could you tell us the order number?" }), comment({ author_id: "11111111-1111-4111-8111-111111111111", author_label: null, body: "It's 20418." }), comment({ visibility: "internal", author_id: STAFF, body: "work note" })] },
        },
      }),
      at,
    )
    await expect.element(h1("Parcel arrived with a broken lid")).toHaveFocus()
    await expect.element(page.getByText("It's 20418.")).toBeVisible()
    expect(text()).toContain("CASE-0412 · Raised 21 Dec 2026")
    expect([...document.querySelectorAll("ol li")].map((li) => li.querySelector("span")!.textContent)).toEqual(["Acme", "You"])
    expect(text()).not.toContain("work note")
    expect(document.body.innerHTML).not.toContain(STAFF)
    expect(text()).not.toContain("11111111-1111")
    expect([...document.querySelectorAll("dt")].map((d) => d.textContent)).toEqual(["Status", "Order number", "Description"])
    expect(server.calls.some((c) => c.path.startsWith("/api/v1/principals") || c.path.endsWith("/history"))).toBe(false)
    await expectAccessible()
  })

  it("has no replies yet, then sends one, keeping the text and key when it fails", async () => {
    let release = () => {}
    let n = 0
    const { server } = await open(
      signedIn({
        [`POST ${commentsPath}`]: async () => {
          if (n++) return { status: 201, body: comment({ body: "hello" }) }
          await new Promise<void>((r) => (release = r))
          return problem(500, "internal_error")
        },
      }),
      at,
    )
    await expect.element(page.getByText("No replies yet. We'll show them here.")).toBeVisible()
    await expectAccessible()
    const box = page.getByLabelText("Your reply")
    await userEvent.fill(box, "hello")
    await userEvent.click(button("Send reply"))
    await expect.element(button("Sending…")).toHaveFocus()
    await expect.element(box).toHaveAttribute("readonly")
    await expect.element(page.getByRole("status").filter({ hasText: "Sending…" })).toBeInTheDocument()
    await userEvent.click(button("Sending…"), { force: true })
    release()
    await expect.element(page.getByRole("alert")).toHaveTextContent("Your reply wasn't sent. Try again.")
    await expect.element(box).toHaveValue("hello")
    await expectAccessible()
    await userEvent.click(button("Send reply"))
    await expect.element(box).toHaveValue("")
    const posts = server.of(`POST ${commentsPath}`)
    expect(posts).toHaveLength(2)
    expect(posts[1]!.headers.get("Idempotency-Key")).toBe(posts[0]!.headers.get("Idempotency-Key"))
    expect(posts[0]!.body).toEqual({ visibility: "public", body: "hello" })
  })

  it("says the same for a ticket that does not exist or is someone else's", async () => {
    await open(signedIn(), "/portal/tickets/delivery/55555555-5555-4555-8555-555555555555")
    await expect.element(h1("We couldn't find this ticket")).toBeVisible()
    expect(text()).toContain("Check the ticket number, or go back to your tickets.")
    await expectAccessible()
  })

  it("has a loading and an error state", async () => {
    let release = () => {}
    const { server } = await open(
      signedIn({
        [`GET /api/v1/records/delivery/${ticket().id}`]: async () => {
          await new Promise<void>((r) => (release = r))
          return problem(500, "internal_error")
        },
      }),
      at,
    )
    await expect.element(page.getByRole("status")).toHaveTextContent("Loading this ticket")
    await expectAccessible()
    await expect.poll(() => server.of(`GET /api/v1/records/delivery/${ticket().id}`).length).toBe(1)
    release()
    await expect.element(h1("We couldn't load this ticket")).toBeVisible()
    await expectAccessible()
  })

  it("uses the number as the heading without a summary, and fits 320 px", async () => {
    await page.viewport(320, 800)
    await open(signedIn({ [`GET /api/v1/records/delivery/${ticket().id}`]: { body: ticket({ data: {} }) } }), at)
    await expect.element(h1("CASE-0412")).toBeVisible()
    noSidewaysScroll()
  })
})
