// Company sign-in on the support page (ADR-017-E3; TICK-1635's spec). Every answer the page can get has a case.
import { afterEach, beforeEach, describe, expect, it } from "vitest"
import { page, userEvent } from "vitest/browser"
import { cleanup } from "vitest-browser-react"

import { CONFIG, ME, problem, signedIn, signedOut, type Route } from "./fake"
import { expectAccessible, open, text } from "./harness"

const h1 = (name: string) => page.getByRole("heading", { level: 1, name })
const email = () => page.getByLabelText("Email address")
const agree = () => page.getByLabelText("I agree")
const button = (name: string) => page.getByRole("button", { name })
const link = (name: string) => page.getByRole("link", { name })
const describedBy = (el: Element) => (el.getAttribute("aria-describedby") ?? "").split(" ").filter(Boolean).map((id) => document.getElementById(id)!.textContent)

const ID = "44444444-4444-4444-8444-444444444444"
const START = `/portal/sso/start?connection=${ID}`
const BUTTONS = [{ id: ID, label: "Acme account" }]
const ON = { ...CONFIG, company_sign_in: true }
const OFF = { ...ON, emailed_code: false }
const CONSENT = { ...ON, consent: { version: "1", text: "Acme uses your address." } }
const UNUSABLE = "This address can't be used to sign in here. Check it, or contact support."
const LATER = "We can't sign you in right now. Try again in a few minutes."
const network: Route = () => {
  throw new TypeError("Failed to fetch")
}
const at = (name: string, query = "") => `/portal/company/${name}${query}`
const consentAt = at("consent", `?connection=${ID}`)
const tab = () => expect.poll(() => document.title)

beforeEach(() => window.localStorage.clear())
afterEach(async () => {
  await cleanup()
})

const config = (body: unknown, over: Record<string, Route> = {}) => signedOut({ "GET /portal/config": { body }, ...over })

async function submitAddress(label: "Send code" | "Continue", address = "pat@customer.example") {
  await userEvent.fill(email(), address)
  await userEvent.click(button(label))
}

describe("sign in", () => {
  it.each([
    ["on", "on", ON, "Send code"],
    ["on", "off", CONFIG, "Send code"],
    ["off", "on", OFF, "Continue"],
  ] as const)("emailed code %s, company sign-in %s: the email field and its button", async (_, __, cfg, label) => {
    await open(config(cfg))
    await expect.element(email()).toBeVisible()
    await expect.element(button(label)).toBeVisible()
    await expectAccessible()
  })

  it("is not available with both off", async () => {
    await open(config({ ...CONFIG, emailed_code: false }))
    await expect.element(h1("This page isn't available")).toBeVisible()
  })

  it("offers a link for each connection, in the order given, under the word or", async () => {
    const long = "A".repeat(60)
    await page.viewport(320, 800)
    try {
      await open(config({ ...ON, sign_in_buttons: [...BUTTONS, { id: "b", label: long }] }))
      await expect.element(link("Sign in with Acme account")).toHaveAttribute("href", START)
      await expect.element(link(`Sign in with ${long}`)).toBeVisible()
      expect([...document.querySelectorAll("a[href^='/portal/sso/']")].map((a) => a.textContent)).toEqual(["Sign in with Acme account", `Sign in with ${long}`])
      expect(text()).toContain("orSign in with Acme account")
      expect(link("Sign in with Acme account").element().getBoundingClientRect().height).toBeGreaterThanOrEqual(44)
      expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(320)
      await expectAccessible()
    } finally {
      await page.viewport(1280, 800)
    }
  })

  it("reads email, button, sign-in buttons, contact, Terms, Privacy by keyboard", async () => {
    await open(config({ ...ON, sign_in_buttons: BUTTONS }))
    await expect.element(h1("Sign in to support")).toHaveFocus()
    for (const next of [email(), button("Send code"), link("Sign in with Acme account"), link("support@acme.example"), link("Terms"), link("Privacy")]) {
      await userEvent.tab()
      await expect.element(next).toHaveFocus()
    }
  })

  it("shows Sending you after a sign-in button, when there is no consent text", async () => {
    const { leave } = await open(config({ ...ON, sign_in_buttons: BUTTONS }))
    await userEvent.click(link("Sign in with Acme account"))
    await expect.element(h1("Taking you to your sign-in page")).toHaveFocus()
    await expect.element(page.getByRole("status")).toHaveTextContent("Opening the page…")
    expect(text()).toContain("This account signs in on its own page. You'll come back here when you're done.")
    expect(leave.mock.calls).toEqual([[START, false]])
    await tab().toBe("Taking you to your sign-in page - Acme")
    await expectAccessible()
  })

  it("leaves a sign-in button to the browser when there is a consent text: the answer is the consent page", async () => {
    const { leave } = await open(config({ ...CONSENT, sign_in_buttons: BUTTONS }))
    await userEvent.click(link("Sign in with Acme account"))
    expect(leave.mock.calls).toEqual([[START, false]])
    expect(text()).not.toContain("Taking you")
  })

  it.each([
    ["on", ON, "Send code"],
    ["off", OFF, "Continue"],
  ] as const)("emailed code %s: a 200 for a typed address goes to the company, with no code screen", async (_, cfg, label) => {
    const { leave } = await open(config(cfg, { "POST /portal/code": { status: 200, body: { connection: ID } } }))
    await submitAddress(label)
    await expect.element(h1("Taking you to your sign-in page")).toBeVisible()
    expect(leave.mock.calls).toEqual([[START, false]])
    expect(text()).not.toContain("we sent a code")
  })

  it("shows the page left, not Sending you, on the way back from the company", async () => {
    await open(config({ ...ON, sign_in_buttons: BUTTONS }))
    await userEvent.fill(email(), "pat@customer.example")
    await userEvent.click(link("Sign in with Acme account"))
    await expect.element(h1("Taking you to your sign-in page")).toBeVisible()
    window.dispatchEvent(new PageTransitionEvent("pageshow", { persisted: true }))
    await expect.element(h1("Sign in to support")).toBeVisible()
    await expect.element(email()).toHaveValue("pat@customer.example")
  })
})

describe("sign in with emailed code off", () => {
  it("never mentions a code, also while checking and on an invalid address", async () => {
    let release = () => {}
    await open(config(OFF, { "GET /portal/puzzle": () => new Promise((r) => (release = () => r({ body: { puzzle: "p", bits: 1 } }))) }))
    await expect.element(h1("Sign in to support")).toBeVisible()
    expect(text()).toContain("Enter your email address to continue.")
    expect(text()).not.toMatch(/code/i)
    await userEvent.fill(email(), "pat")
    await userEvent.click(button("Continue"))
    await expect.element(page.getByRole("alert")).toHaveTextContent("Enter an email address, like name@example.com.")
    await submitAddress("Continue")
    await expect.element(button("Checking…")).toHaveAttribute("aria-disabled", "true")
    expect(text()).not.toMatch(/code/i)
    release()
  })

  it("says after a 202 that the address can't be used, keeping it and the buttons", async () => {
    await open(config({ ...OFF, sign_in_buttons: BUTTONS }))
    await submitAddress("Continue")
    await expect.element(page.getByRole("alert")).toHaveTextContent(UNUSABLE)
    await expect.element(email()).toHaveFocus()
    await expect.element(email()).toHaveValue("pat@customer.example")
    await expect.element(email()).toHaveAttribute("aria-invalid", "true")
    expect(describedBy(email().element())).toEqual([UNUSABLE])
    await expect.element(link("Sign in with Acme account")).toBeVisible()
    expect(text()).not.toMatch(/code|company|domain|invit/i)
    await expectAccessible()
  })

  it.each([
    ["400", problem(400, "invalid_request")],
    ["403", problem(403, "origin_not_allowed")],
    ["429", problem(429, "rate_limited")],
    ["500", problem(500, "internal_error")],
    ["503", problem(503, "retry_later")],
    ["no network", network],
  ])("says to try again later on %s", async (_, answer) => {
    await open(config({ ...OFF, sign_in_buttons: BUTTONS }, { "POST /portal/code": answer }))
    await submitAddress("Continue")
    await expect.element(page.getByRole("alert")).toHaveTextContent(LATER)
    await expect.element(button("Continue")).toHaveFocus()
    await expect.element(email()).toHaveValue("pat@customer.example")
    await expect.element(link("Sign in with Acme account")).toBeVisible()
    await expectAccessible()
  })

  it.each([500, 403])("keeps S70's words with emailed code on, on %i", async (status) => {
    await open(config(ON, { "POST /portal/code": problem(status, "internal_error") }))
    await submitAddress("Send code")
    await expect.element(page.getByRole("alert")).toHaveTextContent("We can't send codes right now. Try again in a few minutes.")
  })

  it.each(["POST /portal/code", "GET /portal/puzzle"])("shows Not available when %s answers 404 and the settings do too", async (call) => {
    let gone = false
    await open(
      signedOut({
        "GET /portal/config": () => (gone ? problem(404, "not_found") : { body: OFF }),
        [call]: () => {
          gone = true
          return problem(404, "not_found")
        },
      }),
    )
    await submitAddress("Continue")
    await expect.element(h1("This page isn't available")).toBeVisible()
  })

  it("asks for one new puzzle when the proof is refused, then says to try again", async () => {
    const { server } = await open(config(OFF, { "POST /portal/code": problem(403, "bot_proof_refused") }))
    await submitAddress("Continue")
    await expect.element(page.getByRole("alert")).toHaveTextContent(LATER)
    expect(server.of("GET /portal/puzzle")).toHaveLength(2)
    expect(server.of("POST /portal/code")).toHaveLength(2)
  })
})

describe("enter code", () => {
  it("keeps the code and the tick on 503, and doesn't send again by itself", async () => {
    const { server } = await open(config(CONSENT, { "POST /portal/code/verify": { ...problem(503, "retry_later"), headers: { "Retry-After": "1" } } }))
    await submitAddress("Send code")
    await userEvent.fill(page.getByLabelText("Code", { exact: true }), "K7MP2XQ4")
    await userEvent.click(agree())
    await userEvent.click(button("Sign in"))
    await expect.element(page.getByRole("alert")).toHaveTextContent("We can't check your code right now. Try again in a few minutes.")
    await expect.element(agree()).toBeChecked()
    await expect.element(page.getByLabelText("Code", { exact: true })).toHaveValue("K7MP2XQ4")
    await new Promise((r) => setTimeout(r, 1500))
    expect(server.of("POST /portal/code/verify")).toHaveLength(1)
  })
})

describe("consent", () => {
  const start = (answer: Route, cfg: unknown = CONSENT) => config(cfg, { "POST /portal/sso/start": answer })
  async function accept() {
    await userEvent.click(agree())
    await userEvent.click(button("Continue"))
  }

  it("shows the text and an unticked box, whatever the address holds, and asks nothing about a session", async () => {
    const { server, leave } = await open(start({ body: {} }), `${consentAt}&agreed=1&consent_version=1&checked=true`)
    await expect.element(h1("Before you sign in")).toHaveFocus()
    expect(text()).toContain("Read this and tick the box. Next, you'll go to your sign-in page.")
    expect(text()).toContain("Acme uses your address.")
    await expect.element(agree()).not.toBeChecked()
    expect(describedBy(agree().element())).toEqual(["Acme uses your address."])
    expect(server.of("GET /api/v1/me")).toHaveLength(0)
    expect(leave).not.toHaveBeenCalled()
    await tab().toBe("Before you sign in - Acme")
    for (const next of [agree(), button("Continue"), link("support@acme.example"), link("Terms"), link("Privacy")]) {
      await userEvent.tab()
      await expect.element(next).toHaveFocus()
    }
    await expectAccessible()
  })

  it("sends nothing without the tick", async () => {
    const { server } = await open(start({ body: {} }), consentAt)
    await userEvent.click(button("Continue"))
    await expect.element(page.getByRole("alert")).toHaveTextContent("Tick the box to continue.")
    await expect.element(agree()).toHaveFocus()
    await expect.element(agree()).toHaveAttribute("aria-invalid", "true")
    expect(describedBy(agree().element())).toEqual(["Tick the box to continue.", "Acme uses your address."])
    expect(agree().element().closest("label")!.getBoundingClientRect().height).toBeGreaterThanOrEqual(44)
    expect(server.of("POST /portal/sso/start")).toHaveLength(0)
    await expectAccessible()
  })

  it("shows Sending you until the answer, then goes where it says", async () => {
    let release = () => {}
    const { server, leave } = await open(start(() => new Promise((r) => (release = () => r({ body: { location: "https://login.example/authorize?state=s" } })))), consentAt)
    await accept()
    await expect.element(h1("Taking you to your sign-in page")).toHaveFocus()
    await expect.poll(() => server.of("POST /portal/sso/start")[0]?.body).toEqual({ connection: ID, consent_version: "1" })
    expect(leave).not.toHaveBeenCalled()
    release()
    await expect.poll(() => leave.mock.calls).toEqual([["https://login.example/authorize?state=s", false]])
    window.dispatchEvent(new PageTransitionEvent("pageshow", { persisted: true }))
    await expect.element(h1("Before you sign in")).toBeVisible()
  })

  it("shows the new text, the box cleared and red, on 422 consent_required", async () => {
    let cfg = CONSENT
    await open(
      signedOut({
        "GET /portal/config": () => ({ body: cfg }),
        "POST /portal/sso/start": () => {
          cfg = { ...ON, consent: { version: "2", text: "Acme also keeps your words." } }
          return problem(422, "consent_required")
        },
      }),
      consentAt,
    )
    await accept()
    await expect.element(page.getByRole("alert")).toHaveTextContent("This text has changed. Read it and tick the box to continue.")
    expect(text()).toContain("Acme also keeps your words.")
    await expect.element(agree()).not.toBeChecked()
    await expect.element(agree()).toHaveFocus()
    await expect.element(agree()).toHaveAttribute("aria-invalid", "true")
    expect(describedBy(agree().element())).toEqual(["This text has changed. Read it and tick the box to continue.", "Acme also keeps your words."])
    await expectAccessible()
  })

  it.each([
    ["400", problem(400, "invalid_request")],
    ["403", problem(403, "origin_not_allowed")],
    ["404", problem(404, "not_found")],
    ["429", problem(429, "rate_limited")],
    ["500", problem(500, "internal_error")],
    ["no network", network],
  ])("keeps the tick and offers Continue again on %s", async (_, answer) => {
    const { server } = await open(start(answer), consentAt)
    await accept()
    await expect.element(page.getByRole("alert")).toHaveTextContent(LATER)
    await expect.element(button("Continue")).toHaveFocus()
    await expect.element(agree()).toBeChecked()
    await expectAccessible()
    await userEvent.click(button("Continue"))
    await expect.poll(() => server.of("POST /portal/sso/start")).toHaveLength(2)
  })

  it("says to try again when the new settings can't be loaded after a 422", async () => {
    let broken = false
    await open(
      signedOut({
        "GET /portal/config": () => (broken ? problem(500, "internal_error") : { body: CONSENT }),
        "POST /portal/sso/start": () => {
          broken = true
          return problem(422, "consent_required")
        },
      }),
      consentAt,
    )
    await accept()
    await expect.element(page.getByRole("alert")).toHaveTextContent(LATER)
    await expect.element(agree()).toBeChecked()
  })

  it("goes on to the start address when the text is now empty", async () => {
    let cfg = CONSENT
    const { leave } = await open(
      signedOut({
        "GET /portal/config": () => ({ body: cfg }),
        "POST /portal/sso/start": () => {
          cfg = ON
          return problem(422, "consent_required")
        },
      }),
      consentAt,
    )
    await accept()
    await expect.element(h1("Taking you to your sign-in page")).toBeVisible()
    await expect.poll(() => leave.mock.calls).toEqual([[START, true]])
  })

  it("goes straight on when there is no text, leaving no page to go back to", async () => {
    const { leave } = await open(config(ON), consentAt)
    await expect.element(h1("Taking you to your sign-in page")).toBeVisible()
    expect(leave.mock.calls).toEqual([[START, true]])
  })

  it("sends only the connection from its address, encoded", async () => {
    const { leave } = await open(config(ON), at("consent", "?connection=a%26next%3Dhttps%3A%2F%2Fevil.example&next=x"))
    await expect.poll(() => leave.mock.calls).toEqual([["/portal/sso/start?connection=a%26next%3Dhttps%3A%2F%2Fevil.example", true]])
  })

  it("does not scroll sideways at 320 px with a long text", async () => {
    await page.viewport(320, 800)
    try {
      await open(config({ ...ON, consent: { version: "1", text: `${"x".repeat(200)} ${"Words. ".repeat(200)}` } }), consentAt)
      await expect.element(agree()).toBeVisible()
      expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(320)
    } finally {
      await page.viewport(1280, 800)
    }
  })
})

describe("finishing", () => {
  const done = (me: Route) => signedIn({ "GET /portal/config": { body: ON }, "GET /api/v1/me": me })

  it("waits on Finishing", async () => {
    await open(done(() => new Promise(() => {})), at("done"))
    await expect.element(h1("Finishing sign-in")).toHaveFocus()
    await expect.element(page.getByRole("status")).toHaveTextContent("Signing in…")
    expect(text()).toContain("This takes a few seconds. Keep this page open.")
    await tab().toBe("Finishing sign-in - Acme")
    await expectAccessible()
  })

  it("goes to My tickets on 200, remembering the sign-in and replacing the address", async () => {
    const before = window.history.length
    await open(done({ body: ME }), at("done"))
    await expect.element(h1("My tickets")).toBeVisible()
    expect(window.location.pathname).toBe("/portal/")
    expect(window.history.length).toBe(before)
    expect(window.localStorage.length).toBe(1)
  })

  it("shows Could not sign in on 401, never the session-ended notice, also after Start again", async () => {
    window.localStorage.setItem("nava.portal.signed-in", "1")
    await open(done(problem(401, "invalid_token")), at("done"))
    await expect.element(h1("We couldn't sign you in")).toBeVisible()
    expect(window.location.pathname).toBe(at("failed"))
    expect(text()).not.toContain("session has ended")
    await userEvent.click(link("Start again"))
    await expect.element(h1("Sign in to support")).toBeVisible()
    expect(text()).not.toContain("session has ended")
  })

  it.each([
    ["403", problem(403, "forbidden")],
    ["404", problem(404, "not_found")],
    ["500", problem(500, "internal_error")],
    ["no network", network],
  ])("shows My tickets / Error on %s, and Try again asks once more", async (_, answer) => {
    let fail = true
    const { server } = await open(done((c) => (fail ? (typeof answer === "function" ? answer(c) : answer) : { body: ME })), at("done"))
    await expect.element(h1("My tickets")).toBeVisible()
    await expect.element(page.getByRole("alert")).toBeVisible()
    expect(text()).toContain("We couldn't load your tickets")
    await expect.element(button("Sign out")).toBeVisible()
    expect(server.of("GET /api/v1/records/delivery")).toHaveLength(0)
    await expectAccessible()
    fail = false
    await userEvent.click(button("Try again"))
    await expect.element(link("CASE-0412")).toBeVisible()
  })
})

describe("refusals and waiting", () => {
  // A session cookie may be there: these pages neither ask nor care.
  const signedInHere = () => signedIn({ "GET /portal/config": { body: ON } })

  it("shows one Could not sign in, with the reason read with its heading, and Start again to an empty field", async () => {
    const { server } = await open(config(ON), at("failed", "?reason=domain"))
    await expect.element(h1("We couldn't sign you in")).toHaveFocus()
    const reason = "The sign-in wasn't finished, or this account can't be used here. Start again, or contact support if it keeps happening."
    expect(describedBy(h1("We couldn't sign you in").element())).toEqual([reason])
    expect(document.querySelector("[role=alert]")).toBeNull()
    expect(text()).not.toContain("domain")
    expect(server.of("GET /api/v1/me")).toHaveLength(0)
    await tab().toBe("We couldn't sign you in - Acme")
    await expectAccessible()
    await userEvent.click(link("Start again"))
    await expect.element(email()).toHaveValue("")
  })

  it("shows Page unreachable with a plain link that tries again", async () => {
    const { server } = await open(signedInHere(), at("unreachable", `?connection=${ID}`))
    await expect.element(h1("We can't reach your sign-in page")).toHaveFocus()
    expect(describedBy(h1("We can't reach your sign-in page").element())).toEqual(["Try again in a few minutes. If it keeps happening, contact support."])
    await expect.element(link("Try again")).toHaveAttribute("href", START)
    await expect.element(link("Back to sign in")).toHaveAttribute("href", "/portal/")
    expect(server.of("GET /api/v1/me")).toHaveLength(0)
    expect(window.localStorage.length).toBe(0)
    await expectAccessible()
  })

  it("shows Waiting for approval without saying the address is confirmed or promising mail", async () => {
    const { server } = await open(signedInHere(), at("pending"))
    await expect.element(h1("Waiting for approval")).toHaveFocus()
    expect(text()).toContain("Acme needs to approve your access before you can sign in.Come back later and sign in again to check.")
    expect(text()).not.toMatch(/confirmed|email you/i)
    expect(server.of("GET /api/v1/me")).toHaveLength(0)
    await expectAccessible()
  })

  it.each(["consent", "failed", "pending", "unreachable", "done"])("on %s, shows Not available or the load error as every page does", async (name) => {
    await open(signedOut({ "GET /portal/config": problem(404, "not_found") }), at(name))
    await expect.element(h1("This page isn't available")).toBeVisible()
    await cleanup()
    await open(signedOut({ "GET /portal/config": problem(500, "internal_error") }), at(name))
    await expect.element(button("Try again")).toBeVisible()
  })
})
