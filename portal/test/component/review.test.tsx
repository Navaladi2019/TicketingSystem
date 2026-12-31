// The behaviour the reviews of PR #1437 asked to have proved (code, security and design).
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"
import { cleanup } from "vitest-browser-react"

import { CONFIG, ME, problem, SCHEMA, signedIn, signedOut, ticket, type Answer, type Route } from "./fake"
import { expectAccessible, open, text } from "./harness"

const h1 = (name: string) => page.getByRole("heading", { level: 1, name })
const button = (name: string) => page.getByRole("button", { name })
const link = (name: string) => page.getByRole("link", { name })
const email = () => page.getByLabelText("Email address")
const code = () => page.getByLabelText("Code", { exact: true })
const alert = () => page.getByRole("alert")
const at = `/portal/tickets/delivery/${ticket().id}`
const commentsPath = `/api/v1/records/delivery/${ticket().id}/comments`
const second = ticket({ id: "44444444-4444-4444-8444-444444444444", number: "CASE-0001", updated_at: "2026-12-01T00:00:00Z" })
const reply = (over: Record<string, unknown>) => ({ id: crypto.randomUUID(), record_id: ticket().id, visibility: "public", author_id: null, author_label: "Acme Help", created_at: "2026-12-21T10:02:00Z", body: "", ...over })

// The app reads only a few things at a time (`inTurn`), and every test in this file shares that limit: a read that is
// never answered keeps its turn for good. So a held read is answered when its test ends.
const releases: (() => void)[] = []
/** A route that waits for `answer()` or for the end of the test. A request that arrives later is answered at once. */
function held(reply: Answer = problem(404, "not_found")) {
  let answer = () => {}
  const replied = new Promise<Answer>((done) => (answer = () => done(reply)))
  releases.push(answer)
  return { route: () => replied, answer }
}

beforeEach(() => window.localStorage.clear())
afterEach(async () => {
  vi.restoreAllMocks()
  await cleanup()
  releases.splice(0).forEach((answer) => answer())
  await page.viewport(1280, 800)
})

/** As if the tab came back after `later` ms: what is stale by then is read again. */
function refocus(later = 120_000) {
  const now = Date.now()
  vi.spyOn(Date, "now").mockReturnValue(now + later)
  window.dispatchEvent(new Event("visibilitychange"))
}

async function askForCode() {
  await userEvent.fill(email(), "pat@customer.example")
  await userEvent.click(button("Send code"))
  await expect.element(h1("Enter your code")).toBeVisible()
}

async function signInWith(typed: string) {
  await userEvent.fill(code(), typed)
  await userEvent.click(button("Sign in"))
}

const oneType = (schema: object, writable: string[], extra: object = {}): Record<string, Route> => ({
  "GET /api/v1/entity-types/delivery": { body: { key: "delivery", version: 1, schema, ...extra } },
  "GET /api/v1/entity-types/delivery/capabilities": { body: { ops: ["read", "create", "write"], readable: writable, writable } },
})

const background = (el: Element) => getComputedStyle(el).backgroundColor
const fontSize = (el: Element) => getComputedStyle(el).fontSize

describe("sessions", () => {
  it("shows the next person in the same browser nothing of the last one's", async () => {
    let who: "a" | "none" | "b" = "a"
    const other = { ...ME, user_id: "55555555-5555-4555-8555-555555555555" }
    await open(
      signedIn({
        ...signedOut(),
        "GET /api/v1/me": () => (who === "none" ? problem(401, "invalid_token") : { body: who === "a" ? ME : other }),
        "GET /api/v1/records/delivery": () => (who === "a" ? { body: { items: [ticket()] } } : { body: { items: [second] } }),
        "POST /portal/logout": () => {
          who = "none"
          return { status: 204 }
        },
        "POST /portal/code/verify": () => {
          who = "b"
          return { body: { status: "signed_in" } }
        },
      }),
    )
    await expect.element(link("CASE-0412")).toBeVisible()
    await userEvent.click(button("Sign out"))
    const seen: string[] = []
    const watch = new MutationObserver(() => seen.push(text()))
    watch.observe(document.body, { subtree: true, childList: true, characterData: true })
    await askForCode()
    await signInWith("K7MP2XQ4")
    await expect.element(link("CASE-0001")).toBeVisible()
    watch.disconnect()
    expect(seen.some((s) => s.includes("CASE-0412"))).toBe(false)
  })

  it("keeps the person signed in, and says so, when sign-out fails", async () => {
    let refuse = true
    const { server } = await open(signedIn({ "POST /portal/logout": () => (refuse ? problem(500, "internal_error") : { status: 204 }) }))
    await expect.element(link("CASE-0412")).toBeVisible()
    expect(text()).not.toContain("sign you out")
    await userEvent.click(button("Sign out"))
    await expect.element(alert()).toHaveTextContent("We couldn't sign you out. You're still signed in. Try again.")
    await expect.element(button("Sign out")).toHaveFocus()
    expect(document.querySelector("main")!.firstElementChild!.getAttribute("role")).toBe("alert")
    await expect.element(link("CASE-0412")).toBeVisible()
    expect(window.localStorage.length).toBe(1)
    await expectAccessible()
    // The box goes when the screen changes.
    await userEvent.click(link("CASE-0412"))
    await expect.element(h1("Parcel arrived with a broken lid")).toBeVisible()
    expect(text()).not.toContain("sign you out")
    await userEvent.click(button("Sign out"))
    await expect.element(alert()).toBeVisible()
    refuse = false
    await userEvent.click(button("Sign out"))
    await expect.element(h1("Sign in to support")).toBeVisible()
    expect(server.of("POST /portal/logout")).toHaveLength(3)
  })
})

describe("sign in", () => {
  it("gets one fresh puzzle when the bot proof is refused", async () => {
    let n = 0
    const { server } = await open(signedOut({ "POST /portal/code": () => (n++ ? { status: 202, body: {} } : problem(400, "bot_proof_refused")) }))
    await askForCode()
    expect(server.of("GET /portal/puzzle")).toHaveLength(2)
    expect(server.of("POST /portal/code")).toHaveLength(2)
  })

  it("stops after that one", async () => {
    const { server } = await open(signedOut({ "POST /portal/code": problem(400, "bot_proof_refused") }))
    await userEvent.fill(email(), "pat@customer.example")
    await userEvent.click(button("Send code"))
    await expect.element(alert()).toBeVisible()
    expect(alert().element().textContent).toContain("We can't send codes right now.")
    expect(server.of("GET /portal/puzzle")).toHaveLength(2)
  })

  it("shows the address message for a 422", async () => {
    await open(signedOut({ "POST /portal/code": problem(422, "validation_failed") }))
    await userEvent.fill(email(), "pat@customer.example")
    await userEvent.click(button("Send code"))
    await expect.element(alert()).toHaveTextContent("Enter an email address, like name@example.com.")
    await expect.element(email()).toHaveFocus()
  })

  it.each(["/portal/code", "/portal/code/verify"])("shows Not available when %s says the address is no portal", async (path) => {
    let gone = false
    await open(
      signedOut({
        "GET /portal/config": () => (gone ? problem(404, "not_found") : { body: CONFIG }),
        [`POST ${path}`]: () => {
          gone = true
          return problem(404, "not_found")
        },
      }),
    )
    if (path === "/portal/code") {
      await userEvent.fill(email(), "pat@customer.example")
      await userEvent.click(button("Send code"))
    } else {
      await askForCode()
      await signInWith("K7MP2XQ4")
    }
    await expect.element(h1("This page isn't available")).toBeVisible()
    expect(document.title).toBe("Support")
  })

  it("asks for the code when none is typed", async () => {
    const { server } = await open(signedOut())
    await askForCode()
    await userEvent.click(button("Sign in"))
    await expect.element(alert()).toHaveTextContent("Enter the 8-character code.")
    await expect.element(code()).toHaveFocus()
    await expect.element(code()).toHaveAttribute("aria-invalid", "true")
    expect(server.of("POST /portal/code/verify")).toHaveLength(0)
  })

  it("unticks the consent box when the text changes under it", async () => {
    let config = { ...CONFIG, consent: { version: "1", text: "We use your address." } }
    const { server } = await open(signedOut({ "GET /portal/config": () => ({ body: config }), "POST /portal/code/verify": { body: { status: "pending" } } }))
    await askForCode()
    await userEvent.click(page.getByLabelText("I agree"))
    config = { ...CONFIG, consent: { version: "2", text: "We also sell your address." } }
    refocus()
    await expect.element(page.getByText("We also sell your address.")).toBeVisible()
    await expect.element(page.getByLabelText("I agree")).not.toBeChecked()
    await expect.element(alert()).toHaveTextContent("This text has changed. Read it and tick the box to continue.")
    await signInWith("K7MP2XQ4")
    expect(server.of("POST /portal/code/verify")).toHaveLength(0)
    await userEvent.click(page.getByLabelText("I agree"))
    await userEvent.click(button("Sign in"))
    await expect.element(h1("Waiting for approval")).toBeVisible()
    expect(server.of("POST /portal/code/verify")[0]!.body).toMatchObject({ consent_version: "2" })
  })

  it("keeps Change beside a short address at 320 px", async () => {
    await page.viewport(320, 800)
    await open(signedOut())
    await askForCode()
    const address = page.getByText("pat@customer.example").element().getBoundingClientRect()
    const change = button("Change").element().getBoundingClientRect()
    expect(change.top).toBeLessThan(address.bottom)
    expect(change.left).toBeGreaterThanOrEqual(address.right)
  })
})

describe("Raise", () => {
  const unavailable = async (contact = "support@acme.example") => {
    await expect.element(h1("This form isn't available")).toHaveFocus()
    expect(document.querySelector("main section")!.textContent).toBe(`This form isn't availableTo raise this ticket, contact ${contact}.`)
    expect(text()).not.toContain("Try again")
    await expect.element(link("Back to my tickets")).toBeVisible()
    expect(document.querySelector("form")).toBeNull()
  }
  const fill = async () => {
    await userEvent.fill(page.getByLabelText(/^Summary/), "Broken lid")
    await userEvent.fill(page.getByLabelText(/^Description/), "Cracked.")
  }

  it.each<[string, object, string[]]>([
    ["a required field it can't draw", { type: "object", properties: { summary: { type: "string" }, photos: { type: "array", items: { type: "string" } } }, required: ["photos"] }, ["summary", "photos"]],
    ["a required internal id", { type: "object", properties: { summary: { type: "string" }, site: { type: "string", format: "uuid" } }, required: ["site"] }, ["summary", "site"]],
    ["a required internal id inside a group", { type: "object", properties: { place: { type: "object", properties: { site: { type: "string", format: "uuid" } }, required: ["site"] } } }, ["place"]],
    ["no field to fill in", SCHEMA, []],
  ])("says the form isn't available for %s", async (_, schema, writable) => {
    await open(signedIn(oneType(schema, writable)), "/portal/raise/delivery")
    await unavailable()
    await expect.element(link("support@acme.example")).toHaveAttribute("href", "mailto:support@acme.example")
    await expectAccessible()
  })

  it("names the tenant when there is no support contact", async () => {
    await open(signedIn({ ...oneType(SCHEMA, []), "GET /portal/config": { body: { ...CONFIG, support_contact: "" } } }), "/portal/raise/delivery")
    await unavailable("Acme")
  })

  it("marks the fields a 422 names", async () => {
    await open(signedIn({ "POST /api/v1/records/delivery": problem(422, "validation_failed", [{ pointer: "/data/order_number", code: "pattern" }]) }), "/portal/raise/delivery")
    await fill()
    await userEvent.click(button("Submit ticket"))
    await expect.element(page.getByTestId("error-summary")).toHaveFocus()
    await expect.element(page.getByLabelText(/^Order number/)).toHaveAttribute("aria-invalid", "true")
    await expect.element(page.getByLabelText(/^Summary/)).not.toHaveAttribute("aria-invalid")
    expect(text()).not.toContain("Nothing you typed is lost")
  })

  it.each(["validation_failed", "field_not_writable"])("keeps the form and names no retry when a %s is about a field not on it", async (refusal) => {
    await open(signedIn({ "POST /api/v1/records/delivery": problem(422, refusal, [{ pointer: "/data/region", code: "required" }]) }), "/portal/raise/delivery")
    await fill()
    await userEvent.click(button("Submit ticket"))
    await expect.element(alert()).toBeVisible()
    expect(alert().element().textContent).toContain("To raise this ticket, contact support@acme.example.")
    await expect.element(alert()).toBeVisible()
    expect(alert().element().textContent).toContain("This form isn't available")
    expect(text()).not.toContain("Try again")
    await expect.element(page.getByLabelText(/^Summary/)).toHaveValue("Broken lid")
    await expectAccessible()
  })

  it("uses a new key once the person has edited after a failure", async () => {
    let n = 0
    const { server } = await open(signedIn({ "POST /api/v1/records/delivery": () => (n++ ? { status: 201, body: ticket() } : problem(500, "internal_error")) }), "/portal/raise/delivery")
    await fill()
    await userEvent.click(button("Submit ticket"))
    await expect.element(alert()).toBeVisible()
    await userEvent.fill(page.getByLabelText(/^Summary/), "Broken lid again")
    await userEvent.click(button("Submit ticket"))
    await expect.element(h1("Parcel arrived with a broken lid")).toBeVisible()
    const [first, again] = server.of("POST /api/v1/records/delivery")
    expect(again!.headers.get("Idempotency-Key")).not.toBe(first!.headers.get("Idempotency-Key"))
  })

  it("draws a type's layout in steps", async () => {
    const layout = { pinned: [], sections: [{ key: "what", title: "What happened", fields: ["summary"] }, { key: "more", title: "More detail", fields: ["description"] }], portal: { fields: ["summary", "description"], steps: ["what", "more"] } }
    await open(signedIn(oneType(SCHEMA, ["summary", "order_number", "description"], { layout })), "/portal/raise/delivery")
    await expect.element(page.getByRole("heading", { level: 2, name: "What happened" })).toBeVisible()
    await expect.element(page.getByTestId("step-of")).toHaveTextContent("Step 1 of 2")
    expect(document.querySelector("textarea")).toBeNull()
    await userEvent.fill(page.getByLabelText(/^Summary/), "Broken lid")
    await userEvent.click(button("Next: More detail"))
    await expect.element(page.getByLabelText(/^Description/)).toBeVisible()
    expect(text()).not.toContain("Order number")
    await expectAccessible()
  })

  it("draws the fields of the chosen category", async () => {
    const schema = {
      type: "object",
      properties: {
        kind: { type: "string", title: "Kind", enum: ["damaged", "late"] },
        summary: { type: "string", title: "Summary" },
        damage: { type: "string", title: "Damage", "x-nava-rule": { effect: "SHOW", when: { field: "kind", const: "damaged" } } },
      },
      required: ["summary"],
    }
    const categories = { field: "kind", items: { damaged: { required: ["damage"] }, late: { required: [] } } }
    await open(signedIn(oneType(schema, ["kind", "summary", "damage"], { form_schema: schema, categories })), "/portal/raise/delivery")
    await expect.element(page.getByLabelText(/^Summary/)).toBeVisible()
    expect(text()).not.toContain("Damage")
    await userEvent.selectOptions(page.getByLabelText("Kind"), "damaged")
    await expect.element(page.getByRole("textbox", { name: "Damage (required)" })).toBeVisible()
    await expectAccessible()
  })

  it("greys the busy button, keeps a normal space before (required) and 24px above the form", async () => {
    await open(signedIn({ "POST /api/v1/records/delivery": held().route }), "/portal/raise/delivery")
    await fill()
    const label = document.querySelector("label")!
    const mark = label.querySelector("span")!
    const words = document.createRange()
    words.selectNodeContents(label.firstChild!)
    expect(mark.getBoundingClientRect().left - words.getBoundingClientRect().right).toBeLessThanOrEqual(5)
    expect(document.querySelector("form")!.getBoundingClientRect().top - document.querySelector("h1")!.getBoundingClientRect().bottom).toBe(24)
    const before = background(button("Submit ticket").element())
    const ink = getComputedStyle(button("Submit ticket").element()).color
    await userEvent.click(button("Submit ticket"))
    await expect.element(button("Submitting…")).toBeVisible()
    await expect.poll(() => background(button("Submitting…").element())).not.toBe(before)
    await expect.poll(() => getComputedStyle(button("Submitting…").element()).color).not.toBe(ink)
    await expectAccessible()
  })

  it("types in 16px on a wide screen", async () => {
    await open(signedIn(), "/portal/raise/delivery")
    await expect.element(page.getByLabelText(/^Summary/)).toBeVisible()
    for (const el of document.querySelectorAll("input, textarea")) expect(fontSize(el)).toBe("16px")
  })
})

describe("Ticket", () => {
  it("reads every page of replies and names staff by author_label", async () => {
    await open(
      signedIn({ [`GET ${commentsPath}`]: (c) => ({ body: c.search.get("cursor") ? { items: [reply({ body: "the newest" })] } : { items: [reply({ body: "the oldest" })], next_cursor: "n" } }) }),
      at,
    )
    await expect.element(page.getByText("the newest")).toBeVisible()
    expect([...document.querySelectorAll("ol li")].map((li) => li.querySelector("span")!.textContent)).toEqual(["Acme Help", "Acme Help"])
  })

  it("takes a ticket the person lost access to off the screen on the next refresh", async () => {
    let lost = false
    await open(signedIn({ [`GET /api/v1/records/delivery/${ticket().id}`]: () => (lost ? problem(404, "not_found") : { body: ticket() }) }), at)
    await expect.element(h1("Parcel arrived with a broken lid")).toBeVisible()
    lost = true
    refocus()
    await expect.element(h1("We couldn't find this ticket")).toBeVisible()
    expect(text()).not.toContain("broken lid")
    expect(text()).not.toContain("20418")
  })

  it("takes a ticket off the screen when a refresh answers 403", async () => {
    let lost = false
    await open(signedIn({ [`GET /api/v1/records/delivery/${ticket().id}`]: () => (lost ? problem(403, "forbidden") : { body: ticket() }) }), at)
    await expect.element(h1("Parcel arrived with a broken lid")).toBeVisible()
    lost = true
    refocus()
    await expect.element(h1("We couldn't load this ticket")).toBeVisible()
    expect(text()).not.toContain("broken lid")
    expect(text()).not.toContain("20418")
  })

  it("never names the tab after the summary: the number once shown, Ticket while loading", async () => {
    const titles: string[] = []
    const observer = new MutationObserver(() => titles.push(document.title))
    observer.observe(document.head, { subtree: true, childList: true, characterData: true })
    const read = held({ body: second })
    await open(
      signedIn({
        [`GET /api/v1/records/delivery/${second.id}`]: read.route,
        [`GET /api/v1/records/delivery/${second.id}/comments`]: { body: { items: [] } },
      }),
      at,
    )
    await expect.poll(() => document.title).toBe("CASE-0412 - Acme")
    window.history.pushState(null, "", `/portal/tickets/delivery/${second.id}`)
    window.dispatchEvent(new PopStateEvent("popstate"))
    await expect.poll(() => document.title).toBe("Ticket - Acme")
    read.answer()
    await expect.poll(() => document.title).toBe("CASE-0001 - Acme")
    observer.disconnect()
    expect(titles).toContain("Ticket - Acme")
    expect(titles.join()).not.toMatch(/broken lid/)
  })

  it("keeps the key when the first send of a reply is still being worked on", async () => {
    let n = 0
    const { server } = await open(signedIn({ [`POST ${commentsPath}`]: () => (n++ ? { status: 201, body: reply({}) } : problem(409, "idempotency_in_flight")) }), at)
    const box = page.getByLabelText("Your reply")
    await userEvent.fill(box, "hello")
    await userEvent.click(button("Send reply"))
    await expect.element(alert()).toHaveTextContent("Your reply wasn't sent. Try again.")
    await userEvent.click(button("Send reply"))
    await expect.element(box).toHaveValue("")
    const [first, again] = server.of(`POST ${commentsPath}`)
    expect(again!.headers.get("Idempotency-Key")).toBe(first!.headers.get("Idempotency-Key"))
  })

  it("asks for a reply when the box is empty", async () => {
    const { server } = await open(signedIn(), at)
    const box = page.getByLabelText("Your reply")
    await userEvent.click(button("Send reply"))
    await expect.element(alert()).toHaveTextContent("Enter a reply.")
    await expect.element(box).toHaveFocus()
    await expect.element(box).toHaveAttribute("aria-invalid", "true")
    expect(server.of(`POST ${commentsPath}`)).toHaveLength(0)
    await userEvent.fill(box, "x")
    expect(text()).not.toContain("Enter a reply.")
  })

  it("does not carry text typed on one ticket to another", async () => {
    await open(
      signedIn({
        [`GET /api/v1/records/delivery/${second.id}`]: { body: second },
        [`GET /api/v1/records/delivery/${second.id}/comments`]: { body: { items: [] } },
      }),
      at,
    )
    const go = async (id: string, number: RegExp) => {
      window.history.pushState(null, "", `/portal/tickets/delivery/${id}`)
      window.dispatchEvent(new PopStateEvent("popstate"))
      await expect.element(page.getByText(number)).toBeVisible()
    }
    // Both are read once, so the next visit draws at once, with no loading screen in between.
    await expect.element(page.getByText(/CASE-0412 · Raised/)).toBeVisible()
    await go(second.id, /CASE-0001 · Raised/)
    await go(ticket().id, /CASE-0412 · Raised/)
    await userEvent.fill(page.getByLabelText("Your reply"), "only for the first")
    await go(second.id, /CASE-0001 · Raised/)
    await expect.element(page.getByLabelText("Your reply")).toHaveValue("")
  })
})

describe("every screen", () => {
  it.each(["/portal/", "/portal/raise/delivery", at])("wears the tenant's theme on %s", async (path) => {
    await open(signedIn({ "GET /api/v1/tenant/settings/theme": { body: { light: { "radius-md": "3px" } } } }), path)
    await expect.poll(() => getComputedStyle(document.documentElement).getPropertyValue("--nava-radius-md").trim()).toBe("3px")
  })

  it.each([
    ["/portal/", "My tickets - Acme"],
    ["/portal/raise/delivery", "Raise a ticket - Acme"],
    [at, "CASE-0412 - Acme"],
  ])("names the tab after %s", async (path, title) => {
    await open(signedIn(), path)
    await expect.poll(() => document.title).toBe(title)
  })
})

describe("My tickets", () => {
  const paged: Record<string, Route> = { "GET /api/v1/records/delivery": (c) => ({ body: c.search.get("cursor") ? { items: [second] } : { items: [ticket()], next_cursor: "n" } }) }

  it("draws the screen's layout while loading, in blocks that show against the page", async () => {
    await open(signedIn({ "GET /api/v1/records/delivery": held().route }))
    await expect.element(page.getByRole("status")).toHaveTextContent("Loading your tickets")
    const blocks = document.querySelectorAll('[data-slot="skeleton"]')
    expect(blocks).toHaveLength(16)
    expect(background(blocks[0]!)).not.toBe(background(document.documentElement))
  })

  it.each([
    ["/portal/raise/delivery", "/api/v1/entity-types/delivery", 6],
    [at, `/api/v1/records/delivery/${ticket().id}`, 10],
  ])("draws the layout of %s while loading", async (path, slow, count) => {
    await open(signedIn({ [`GET ${slow}`]: held().route }), path)
    await expect.element(page.getByRole("status")).toBeInTheDocument()
    expect(document.querySelectorAll('[data-slot="skeleton"]')).toHaveLength(count)
  })

  it("draws three rows of three lines while loading on a narrow screen", async () => {
    await page.viewport(320, 800)
    await open(signedIn({ "GET /api/v1/records/delivery": held().route }))
    await expect.element(page.getByRole("status")).toBeInTheDocument()
    const shown = [...document.querySelectorAll('[data-slot="skeleton"]')].filter((b) => b.getClientRects().length)
    expect(shown).toHaveLength(9)
    expect(new Set(shown.map((b) => Math.round(b.getBoundingClientRect().top))).size).toBe(9)
  })

  it("says when more tickets can't be loaded, above the button", async () => {
    await open(signedIn({ "GET /api/v1/records/delivery": (c) => (c.search.get("cursor") ? problem(500, "internal_error") : { body: { items: [ticket()], next_cursor: "n" } }) }))
    await userEvent.click(button("Show more"))
    await expect.element(alert()).toHaveTextContent("We couldn't load more tickets. Try again.")
    await expect.element(link("CASE-0412")).toBeVisible()
    expect(alert().element().getBoundingClientRect().bottom).toBeLessThanOrEqual(button("Show more").element().getBoundingClientRect().top)
    await expectAccessible()
  })

  it("moves focus to the first new ticket after the last Show more", async () => {
    await open(signedIn(paged))
    await userEvent.click(button("Show more"))
    await expect.element(link("CASE-0001")).toHaveFocus()
  })

  it("moves focus to the heading after Try again", async () => {
    let fail = true
    await open(signedIn({ "GET /api/v1/records/delivery": () => (fail ? problem(500, "internal_error") : { body: { items: [ticket()] } }) }))
    await expect.element(button("Try again")).toBeVisible()
    fail = false
    await userEvent.click(button("Try again"))
    await expect.element(link("CASE-0412")).toBeVisible()
    await expect.element(h1("My tickets")).toHaveFocus()
  })

  it("has the design's text sizes and padding", async () => {
    await open(signedIn(paged))
    await expect.element(link("CASE-0412")).toBeVisible()
    const cells = [...document.querySelectorAll("tbody td")]
    expect(cells.map(fontSize)).toEqual(["16px", "16px", "16px", "14px"])
    expect(fontSize(link("CASE-0412").element())).toBe("16px")
    for (const cell of [...cells, ...document.querySelectorAll("th")]) expect(getComputedStyle(cell).paddingLeft).toBe("16px")
    const more = button("Show more").element()
    expect(getComputedStyle(more).paddingLeft).toBe("20px")
    // White, as the table's card is.
    expect(background(more)).toBe(background(document.querySelector("table")!.closest(".rounded-xl")!))
  })

  it("loads only a few ticket types at a time and waits out a 429", async () => {
    const keys = Array.from({ length: 10 }, (_, i) => `t${i}`)
    let running = 0
    let most = 0
    let refused = false
    const slow = (answer: { status?: number; body?: unknown }) => async () => {
      most = Math.max(most, ++running)
      await new Promise((r) => setTimeout(r, 20))
      running--
      return answer
    }
    const routes = signedIn({ "GET /api/v1/entity-types": { body: { items: keys.map((key) => ({ key, name: key })) } } })
    for (const [i, key] of keys.entries()) {
      routes[`GET /api/v1/entity-types/${key}`] = slow({ body: { key, version: 1, schema: SCHEMA } })
      routes[`GET /api/v1/entity-types/${key}/capabilities`] = slow({ body: { ops: ["read", "create"], readable: ["summary"], writable: [] } })
      routes[`GET /api/v1/records/${key}`] = slow({ body: { items: i ? [] : [ticket()] } })
    }
    const list = routes["GET /api/v1/records/t3"] as () => Promise<{ status?: number; body?: unknown }>
    let asked = 0
    routes["GET /api/v1/records/t3"] = async (c) => {
      if (refused) {
        asked = Date.now() - asked
        return list()
      }
      refused = true
      asked = Date.now()
      return { ...problem(429, "rate_limited"), headers: { "Retry-After": "1" } }
    }
    await open(routes)
    await expect.element(link("CASE-0412"), { timeout: 10_000 }).toBeVisible()
    expect(most).toBeLessThanOrEqual(4)
    expect(asked).toBeGreaterThanOrEqual(1000)
  })
})
