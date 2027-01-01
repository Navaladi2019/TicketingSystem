// Guest tickets on the support page (TICK-1727, ADR-017 D12, E4): the screens of guest-tickets-spec.md.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { page, userEvent } from "vitest/browser"
import { cleanup } from "vitest-browser-react"

import { CONFIG, problem, signedOut, ticket, type Route } from "./fake"
import { CODES, DASHED, world } from "./guest-world"
import { expectAccessible, open, text } from "./harness"

const h1 = (name: string) => page.getByRole("heading", { level: 1, name })
const button = (name: string) => page.getByRole("button", { name })
const link = (name: string) => page.getByRole("link", { name })
const codeField = () => page.getByLabelText("Ticket code", { exact: true })
const storages = () => JSON.stringify([{ ...window.localStorage }, { ...window.sessionStorage }, window.location.href])
const NUMBER = ticket().number
const CODE = CODES[0]!
const CREATE = "POST /api/v1/records/delivery"
const LOOKUP = "POST /portal/guest/lookup"
const START = "POST /portal/guest"
const FAILED = "We couldn't save your ticket, so you don't have a ticket code yet. Nothing you typed is lost. Try again."
const LATE = "This page was open for more than an hour, so your ticket wasn't saved. Nothing you typed is lost. Submit it again."
const lost = () => {
  throw new TypeError("network")
}

beforeEach(() => {
  window.localStorage.clear()
  window.sessionStorage.clear()
})
afterEach(async () => {
  await cleanup()
})

/** No form of the code, whole or part, anywhere a person or script could find it. */
function expectNoCode(code = CODE) {
  for (const form of [code, DASHED(code)]) {
    expect(text()).not.toContain(form)
    expect(storages()).not.toContain(form)
  }
}

async function toForm(w = world()) {
  const app = await open(w.routes)
  await userEvent.click(link("Continue without email"))
  await expect.element(h1("Raise a ticket")).toBeVisible()
  await expect.element(page.getByLabelText(/Summary/)).toBeVisible()
  return { ...app, w }
}

async function fillAndSubmit() {
  await userEvent.fill(page.getByLabelText(/Summary/), "Parcel arrived with a broken lid")
  await userEvent.fill(page.getByLabelText(/Description/), "The lid was cracked.")
  await userEvent.click(button("Submit ticket"))
}

async function shownCode(code = CODE) {
  await expect.element(h1("Keep your ticket code")).toHaveFocus()
  expect(text()).toContain(DASHED(code))
}

async function openWith(code: string) {
  await userEvent.fill(codeField(), code)
  await userEvent.click(button("Open ticket"))
}

describe("sign in", () => {
  it("offers both guest ways under the emailed code", async () => {
    await open(world().routes)
    await expect.element(h1("Sign in to support")).toBeVisible()
    await expect.element(page.getByRole("heading", { level: 2, name: "No email address?" })).toBeVisible()
    await expect.element(link("Continue without email")).toHaveAttribute("href", "/portal/guest/ticket")
    await expect.element(link("I have a ticket code")).toHaveAttribute("href", "/portal/guest/open")
    await expectAccessible()
  })

  it("is Get support when guests are the only way in", async () => {
    await open(world({ config: { emailed_code: false } }).routes)
    await expect.element(h1("Get support")).toHaveFocus()
    await expect.element(link("Raise a ticket")).toBeVisible()
    await expect.element(link("I have a ticket code")).toBeVisible()
    expect(document.querySelector("input")).toBeNull()
    await expectAccessible()
  })

  it("has no guest link, in the page or its code, with guests off", async () => {
    await open(signedOut())
    await expect.element(h1("Sign in to support")).toBeVisible()
    expect(document.body.innerHTML).not.toMatch(/guest|ticket code|without email/i)
  })

  it.each(["/portal/guest/ticket", "/portal/guest/open", "/portal/claim"])("with guests off, %s shows Sign in", async (path) => {
    const { server } = await open(signedOut(), path)
    await expect.element(h1("Sign in to support")).toBeVisible()
    expect(window.location.pathname).toBe("/portal/")
    expect(server.of(START)).toHaveLength(0)
  })

  it("starts no guest when the address is opened, and leaves a customer signed in", async () => {
    const w = world({ session: "customer" })
    const { server } = await open(w.routes, "/portal/guest/ticket")
    await expect.element(h1("My tickets")).toBeVisible()
    expect(window.location.pathname).toBe("/portal/")
    expect(server.of(START)).toHaveLength(0)
  })
})

describe("guest ticket", () => {
  it("raises one ticket, shows its code once it exists, and opens it", async () => {
    const { server, w } = await toForm()
    expect(window.location.pathname).toBe("/portal/guest/ticket")
    expect(server.of(START)[0]!.body).toEqual({ puzzle: "p", solution: "1" })
    expect(text()).toContain("You won't get any email about this ticket")
    await expect.element(link("Back to sign in")).toBeVisible()
    expect(page.getByRole("button", { name: "Cancel" }).query()).toBeNull()
    expectNoCode()
    await expectAccessible()

    await fillAndSubmit()
    await shownCode()
    expect(text()).toContain(`Ticket ${NUMBER} is saved. You need this code to open it again.`)
    expect(text()).toContain("We can't email this code to you")
    await expect.element(page.getByRole("img", { name: "K 7 M W, 4 Q X R, 9 T D H" })).toBeVisible()
    expect(document.title).toBe("Keep your ticket code - Acme")
    expect(storages()).not.toContain(CODE)
    expect(storages()).not.toContain(DASHED(CODE))
    await expectAccessible()

    const leave = new Event("beforeunload", { cancelable: true })
    window.dispatchEvent(leave)
    expect(leave.defaultPrevented).toBe(true)

    await userEvent.click(button("I've kept it, open my ticket"))
    await expect.element(h1("Parcel arrived with a broken lid")).toBeVisible()
    expect(window.location.pathname).toBe(`/portal/tickets/delivery/${ticket().id}`)
    expectNoCode()
    const after = new Event("beforeunload", { cancelable: true })
    window.dispatchEvent(after)
    expect(after.defaultPrevented).toBe(false)
    expect(w.saved()).toBe(1)
  })

  it("copies the code with its dashes, and says when it can't", async () => {
    const write = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValueOnce().mockRejectedValueOnce(new Error("no"))
    await toForm()
    await fillAndSubmit()
    await shownCode()
    await userEvent.click(button("Copy code"))
    await expect.element(page.getByRole("status")).toHaveTextContent("Code copied. Paste it somewhere you'll find it later.")
    expect(write).toHaveBeenCalledWith(DASHED(CODE))
    await userEvent.click(button("Copy code"))
    await expect.element(page.getByRole("alert")).toHaveTextContent("We couldn't copy the code. Select it and copy it, or write it down.")
    await expectAccessible()
    write.mockRestore()
  })

  it("is Saving, read only, until the answer, and a double click sends one create", async () => {
    const { server, w } = await toForm()
    let release = () => {}
    w.once(CREATE, (call) => new Promise((r) => (release = () => r(w.real(CREATE, call)))))
    await fillAndSubmit()
    await expect.element(button("Saving…")).toHaveAttribute("aria-disabled", "true")
    await expect.element(page.getByLabelText(/Summary/)).toHaveAttribute("readonly")
    expect(text()).toContain("Keep this page open. Your ticket code comes next.")
    expectNoCode()
    await userEvent.click(button("Saving…"), { force: true })
    release()
    await shownCode()
    expect(server.of(CREATE)).toHaveLength(1)
  })

  it.each([
    ["429", problem(429, "rate_limited")],
    ["503", problem(503, "retry_later")],
    ["no network", lost],
    ["the first send still running", problem(409, "idempotency_in_flight")],
  ])("could not save on %s: no code, everything typed stays, and the same key is sent again", async (_, answer) => {
    const { server, w } = await toForm()
    w.once(CREATE, answer)
    await fillAndSubmit()
    await expect.element(page.getByRole("alert")).toHaveTextContent(FAILED)
    await expect.element(page.getByLabelText(/Summary/)).toHaveValue("Parcel arrived with a broken lid")
    expectNoCode()
    await expectAccessible()
    await userEvent.click(button("Submit ticket"))
    await shownCode()
    const [first, second] = server.of(CREATE)
    expect(second!.headers.get("Idempotency-Key")).toBe(first!.headers.get("Idempotency-Key"))
    expect(w.saved()).toBe(1)
  })

  it("leads to the code when a save worked, its answer was lost and the fields were edited", async () => {
    const { w } = await toForm()
    w.once(CREATE, (call) => (w.real(CREATE, call), lost()))
    await fillAndSubmit()
    await expect.element(page.getByRole("alert")).toBeVisible()
    await userEvent.fill(page.getByLabelText(/Summary/), "Edited")
    await userEvent.click(button("Submit ticket"))
    await shownCode()
    expect(text()).toContain(`Ticket ${NUMBER} is saved.`)
    expect(w.saved()).toBe(1)
  })

  it("shows field errors on 422, and sending again works", async () => {
    const { w } = await toForm()
    w.once(CREATE, problem(422, "record_invalid", [{ pointer: "/data/summary" }]))
    await fillAndSubmit()
    await expect.element(page.getByLabelText(/Summary/)).toHaveAttribute("aria-invalid", "true")
    await userEvent.fill(page.getByLabelText(/Summary/), "Better")
    await userEvent.click(button("Submit ticket"))
    await shownCode()
  })

  describe("open too long", () => {
    async function expireAndSubmit() {
      const app = await toForm()
      app.w.expire()
      await fillAndSubmit()
      await expect.element(page.getByRole("alert")).toHaveTextContent(LATE)
      await expect.element(page.getByLabelText(/Summary/)).toHaveValue("Parcel arrived with a broken lid")
      expectNoCode()
      return app
    }

    it("starts a new guest on the next submit and shows the new code", async () => {
      const { server, w } = await expireAndSubmit()
      await expectAccessible()
      await userEvent.click(button("Submit ticket"))
      await shownCode(CODES[1])
      expect(server.of(START)).toHaveLength(2)
      expect(server.of(LOOKUP)).toHaveLength(0)
      expect(w.saved()).toBe(1)
    })

    it("handles a 401 from the create itself, without the page's session-ended handling", async () => {
      const { w } = await toForm()
      w.once(CREATE, problem(401, "invalid_token"))
      await fillAndSubmit()
      await expect.element(page.getByRole("alert")).toHaveTextContent(LATE)
      await expect.element(page.getByLabelText(/Summary/)).toHaveValue("Parcel arrived with a broken lid")
    })

    it.each([
      ["403", problem(403, "origin_not_allowed")],
      ["429", problem(429, "rate_limited")],
      ["500", problem(500, "internal_error")],
      ["no network", lost],
    ])("could not save when the new guest can't start (%s), and sending again repeats it", async (_, answer) => {
      const { w } = await expireAndSubmit()
      w.once(START, answer)
      await userEvent.click(button("Submit ticket"))
      await expect.element(page.getByRole("alert")).toHaveTextContent(FAILED)
      await expect.element(page.getByLabelText(/Summary/)).toHaveValue("Parcel arrived with a broken lid")
      await userEvent.click(button("Submit ticket"))
      await shownCode(CODES[1])
    })

    it("asks for the new consent text, then returns to the filled form", async () => {
      const w = world({ config: { consent: { version: "1", text: "We keep your tickets." } } })
      const { server } = await open(w.routes)
      await userEvent.click(link("Continue without email"))
      await userEvent.click(page.getByRole("checkbox"))
      await userEvent.click(button("Continue"))
      await expect.element(page.getByLabelText(/Summary/)).toBeVisible()
      w.expire()
      await fillAndSubmit()
      await expect.element(page.getByRole("alert")).toHaveTextContent(LATE)
      w.config.consent = { version: "2", text: "We keep them longer." }
      w.once(START, problem(422, "consent_required"))
      await userEvent.click(button("Submit ticket"))
      await expect.element(page.getByRole("alert")).toHaveTextContent("This text has changed. Read it and tick the box to continue.")
      await userEvent.click(page.getByRole("checkbox"))
      await userEvent.click(button("Continue"))
      await expect.element(page.getByLabelText(/Summary/)).toHaveValue("Parcel arrived with a broken lid")
      await userEvent.click(button("Submit ticket"))
      await shownCode(CODES[1])
      expect(server.of(START).at(-1)!.body).toMatchObject({ consent_version: "2" })
    })

    describe("after a save whose answer was lost", () => {
      async function lostThenExpired() {
        const app = await toForm()
        app.w.once(CREATE, (call) => (app.w.real(CREATE, call), lost()))
        await fillAndSubmit()
        await expect.element(page.getByRole("alert")).toHaveTextContent(FAILED)
        app.w.expire()
        await userEvent.click(button("Submit ticket"))
        await expect.element(page.getByRole("alert")).toHaveTextContent(LATE)
        return app
      }

      it("looks the held code up, and leaves one ticket and shows its code", async () => {
        const { server, w } = await lostThenExpired()
        await userEvent.click(button("Submit ticket"))
        await shownCode()
        expect(text()).toContain(`Ticket ${NUMBER} is saved.`)
        expect(server.of(LOOKUP)[0]!.body).toEqual({ code: CODE, puzzle: "p", solution: "1" })
        expect(server.of(START)).toHaveLength(1)
        expect(w.saved()).toBe(1)
      })

      it.each<[string, ...Route[]]>([
        ["refused once more", problem(403, "bot_proof_refused"), problem(403, "bot_proof_refused")],
        ["limited", problem(429, "rate_limited")],
        ["failing", problem(503, "retry_later")],
        ["unreachable", lost],
      ])("could not save while the lookup is %s, and repeats the lookup", async (_, ...answers: Route[]) => {
        const { server, w } = await lostThenExpired()
        w.once(LOOKUP, ...answers)
        await userEvent.click(button("Submit ticket"))
        await expect.element(page.getByRole("alert")).toHaveTextContent(FAILED)
        expectNoCode()
        await userEvent.click(button("Submit ticket"))
        await shownCode()
        expect(server.of(START)).toHaveLength(1)
        expect(w.saved()).toBe(1)
      })

      it("reads the settings again when the lookup answers 404", async () => {
        const { w } = await lostThenExpired()
        w.once(LOOKUP, () => ((w.config.guest = false), problem(404, "not_found")))
        await userEvent.click(button("Submit ticket"))
        await expect.element(h1("Sign in to support")).toBeVisible()
      })

      it("shows the code without the number when getMe fails twice", async () => {
        const { w } = await lostThenExpired()
        w.once("GET /api/v1/me", problem(500, "internal_error"), problem(500, "internal_error"))
        await userEvent.click(button("Submit ticket"))
        await shownCode()
        expect(text()).toContain("Your ticket is saved. You need this code to open it again.")
      })
    })

    it("starts a new guest when the lookup refuses the held code", async () => {
      const { w, server } = await toForm()
      w.once(CREATE, lost)
      await fillAndSubmit()
      await expect.element(page.getByRole("alert")).toBeVisible()
      w.expire()
      await userEvent.click(button("Submit ticket"))
      await expect.element(page.getByRole("alert")).toHaveTextContent(LATE)
      await userEvent.click(button("Submit ticket"))
      await shownCode(CODES[1])
      expect(w.saved()).toBe(1)
      const keys = server.of(CREATE).map((c) => c.headers.get("Idempotency-Key"))
      expect(keys.at(-1)).not.toBe(keys[0])
    })
  })

  it("never shows this tab's code for another guest's ticket", async () => {
    const { w, server } = await toForm()
    // Another tab starts a guest and raises a ticket: the browser's session is now that one.
    const other = { id: "88888888-8888-4888-8888-888888888888", code: CODES[2]!, ticket: ticket() }
    w.guests.push(other)
    w.state.session = other
    await fillAndSubmit()
    await expect.element(h1("You've already raised a ticket")).toHaveFocus()
    expect(server.of(CREATE)).toHaveLength(0)
    expectNoCode()
    await expectAccessible()
    await userEvent.click(button("Open my ticket"))
    await expect.element(h1("Parcel arrived with a broken lid")).toBeVisible()
  })

  it("asks for consent first, and needs the tick", async () => {
    const w = world({ config: { consent: { version: "1", text: "We keep your tickets." } } })
    const { server } = await open(w.routes)
    await userEvent.click(link("Continue without email"))
    await expect.element(h1("Before you raise a ticket")).toHaveFocus()
    await userEvent.click(button("Continue"))
    await expect.element(page.getByRole("alert")).toHaveTextContent("Tick the box to continue.")
    expect(server.of(START)).toHaveLength(0)
    await expectAccessible()
    await userEvent.click(page.getByRole("checkbox"))
    await userEvent.click(button("Continue"))
    await expect.element(page.getByLabelText(/Summary/)).toBeVisible()
    expect(server.of(START)[0]!.body).toEqual({ puzzle: "p", solution: "1", consent_version: "1" })
  })

  it("starts without a version when the consent text was removed", async () => {
    const w = world({ config: { consent: { version: "1", text: "We keep your tickets." } } })
    const { server } = await open(w.routes)
    await userEvent.click(link("Continue without email"))
    await userEvent.click(page.getByRole("checkbox"))
    w.once(START, () => ((w.config.consent = { version: "", text: "" }), problem(422, "consent_required")))
    await userEvent.click(button("Continue"))
    await expect.element(page.getByLabelText(/Summary/)).toBeVisible()
    expect(server.of(START).at(-1)!.body).toEqual({ puzzle: "p", solution: "1" })
  })

  it.each([
    ["429", [problem(429, "rate_limited")]],
    ["503", [problem(503, "retry_later")]],
    ["a refused bot check, twice", [problem(403, "bot_proof_refused"), problem(403, "bot_proof_refused")]],
    ["no network", [lost]],
  ])("could not start on %s, and Try again works", async (_, answers) => {
    const w = world()
    w.once(START, ...answers)
    await open(w.routes)
    await userEvent.click(link("Continue without email"))
    await expect.element(h1("We couldn't start your ticket")).toHaveFocus()
    await expect.element(link("Back to sign in")).toBeVisible()
    await expectAccessible()
    await userEvent.click(button("Try again"))
    await expect.element(page.getByLabelText(/Summary/)).toBeVisible()
  })

  it("reads the types again, and starts no other guest, when no type is open", async () => {
    const w = world()
    w.once("GET /api/v1/entity-types", { body: { items: [] } })
    const { server } = await open(w.routes)
    await userEvent.click(link("Continue without email"))
    await expect.element(h1("We couldn't start your ticket")).toBeVisible()
    await userEvent.click(button("Try again"))
    await expect.element(page.getByLabelText(/Summary/)).toBeVisible()
    expect(server.of(START)).toHaveLength(1)
  })

  it("hides the guest options when start answers 404", async () => {
    const w = world()
    w.once(START, () => ((w.config.guest = false), problem(404, "not_found")))
    await open(w.routes)
    await userEvent.click(link("Continue without email"))
    await expect.element(h1("Sign in to support")).toBeVisible()
    expect(link("Continue without email").query()).toBeNull()
  })

  it("shows Sign in, with no notice, to a guest who reloads the form; nothing is submitted", async () => {
    const w = world()
    w.guests.push({ id: "88888888-8888-4888-8888-888888888888", code: CODES[2]! })
    w.state.session = w.guests[0]
    const { server } = await open(w.routes, "/portal/guest/ticket")
    await expect.element(h1("Sign in to support")).toBeVisible()
    expect(text()).not.toContain("session has ended")
    expect(server.of(CREATE)).toHaveLength(0)
  })
})

describe("enter ticket code", () => {
  function withTicket() {
    const w = world()
    w.guests.push({ id: "88888888-8888-4888-8888-888888888888", code: CODE, ticket: ticket() })
    return w
  }

  it("shows at its address without waiting for getMe, with the field focused", async () => {
    const w = withTicket()
    const { server } = await open(w.routes, "/portal/guest/open")
    await expect.element(h1("Enter your ticket code")).toBeVisible()
    await expect.element(codeField()).toHaveFocus()
    await expect.element(codeField()).toHaveAttribute("autocomplete", "off")
    await expect.element(codeField()).toHaveAttribute("autocapitalize", "characters")
    await expect.element(codeField()).toHaveAttribute("spellcheck", "false")
    expect(server.of("GET /api/v1/me")).toHaveLength(0)
    expect(document.title).toBe("Enter your ticket code - Acme")
    await expectAccessible()
  })

  it.each(["k7mw 4qxr 9tdh", "K7MW-4QXR-9TDH", CODE])("opens the ticket for %s", async (typed) => {
    await open(withTicket().routes, "/portal/guest/open")
    await openWith(typed)
    await expect.element(h1("Parcel arrived with a broken lid")).toBeVisible()
    expect(window.location.pathname).toBe(`/portal/tickets/delivery/${ticket().id}`)
    expectNoCode()
  })

  it("sends nothing for an incomplete code", async () => {
    const { server } = await open(withTicket().routes, "/portal/guest/open")
    await openWith("K7MW-4QXR")
    await expect.element(page.getByRole("alert")).toHaveTextContent("Enter all 12 characters of the code.")
    await expect.element(codeField()).toHaveFocus()
    await expect.element(codeField()).toHaveAttribute("aria-invalid", "true")
    expect(server.of("GET /portal/puzzle")).toHaveLength(0)
    await expectAccessible()
  })

  it.each([
    [problem(401, "code_refused"), "We couldn't open a ticket with this code. Check it and try again."],
    [problem(429, "rate_limited"), "Too many tries. Wait an hour, then try again."],
    [problem(503, "retry_later"), "We can't check your code right now. Try again in a few minutes."],
    [problem(400, "bad_request"), "We can't check your code right now. Try again in a few minutes."],
    [lost, "We can't check your code right now. Try again in a few minutes."],
  ])("answers a refused lookup (%#)", async (answer, message) => {
    const w = withTicket()
    w.once(LOOKUP, answer)
    await open(w.routes, "/portal/guest/open")
    await openWith(CODE)
    await expect.element(page.getByRole("alert")).toHaveTextContent(message)
    await expect.element(codeField()).toHaveValue(CODE)
    await expectAccessible()
  })

  it("reads the settings again on 404, which takes the screen away when guests are off", async () => {
    const w = withTicket()
    w.once(LOOKUP, () => ((w.config.guest = false), problem(404, "not_found")))
    await open(w.routes, "/portal/guest/open")
    await openWith(CODE)
    await expect.element(h1("Sign in to support")).toBeVisible()
  })

  it("tries the bot check once more", async () => {
    const w = withTicket()
    w.once(LOOKUP, problem(403, "bot_proof_refused"))
    const { server } = await open(w.routes, "/portal/guest/open")
    await openWith(CODE)
    await expect.element(h1("Parcel arrived with a broken lid")).toBeVisible()
    expect(server.of(LOOKUP)).toHaveLength(2)
  })

  it("says the code no longer works when the lookup accepts it and getMe refuses", async () => {
    const w = withTicket()
    w.once("GET /api/v1/me", problem(401, "invalid_token"))
    await open(w.routes, "/portal/guest/open")
    await openWith(CODE)
    await expect.element(page.getByRole("alert")).toHaveTextContent("This code no longer works. If you still need help, contact support.")
  })

  it.each(["GET /api/v1/me", `GET /api/v1/records/delivery/${ticket().id}`])("says it can't check when %s fails", async (key) => {
    const w = withTicket()
    w.once(key, problem(500, "internal_error"))
    await open(w.routes, "/portal/guest/open")
    await openWith(CODE)
    await expect.element(page.getByRole("alert")).toHaveTextContent("We can't check your code right now. Try again in a few minutes.")
  })

  it("shows Checking while it runs", async () => {
    const w = withTicket()
    w.once(LOOKUP, () => new Promise(() => {}))
    await open(w.routes, "/portal/guest/open")
    await openWith(CODE)
    await expect.element(button("Checking…")).toHaveAttribute("aria-disabled", "true")
    await expect.element(codeField()).toHaveAttribute("readonly")
    await expect.element(page.getByRole("status")).toHaveTextContent("Checking… This takes a few seconds.")
  })

  it("replaces a signed-in customer's session and forgets what was read for them", async () => {
    const w = withTicket()
    w.state.session = "customer"
    await open(w.routes, "/portal/")
    await expect.element(h1("My tickets")).toBeVisible()
    window.history.pushState(null, "", "/portal/guest/open")
    window.dispatchEvent(new PopStateEvent("popstate"))
    await openWith(CODE)
    await expect.element(h1("Parcel arrived with a broken lid")).toBeVisible()
    expect(link("Back to my tickets").query()).toBeNull()
  })
})

describe("guest ticket view", () => {
  async function asGuest(path = `/portal/tickets/delivery/${ticket().id}`) {
    const w = world()
    w.guests.push({ id: "88888888-8888-4888-8888-888888888888", code: CODE, ticket: ticket() })
    w.state.session = w.guests[0]
    const app = await open(w.routes, path)
    await expect.element(h1("Parcel arrived with a broken lid")).toBeVisible()
    return { ...app, w }
  }

  it("has no list, raise or search, and says there is no email", async () => {
    await asGuest()
    expect(text()).toContain("We can't email you when there's a reply. Come back with your ticket code to check.")
    expect(document.querySelectorAll("a")).toHaveLength(1) // Skip to content
    expect(document.title).toBe(`${NUMBER} - Acme`)
    await expectAccessible()
  })

  it.each(["/portal/", "/portal/raise", "/portal/raise/delivery", "/portal/claim", "/portal/tickets/delivery/55555555-5555-4555-8555-555555555555"])(
    "takes a guest from %s to their ticket",
    async (path) => {
      const { server } = await asGuest(path)
      expect(window.location.pathname).toBe(`/portal/tickets/delivery/${ticket().id}`)
      expect(server.of("GET /api/v1/records/delivery")).toHaveLength(0)
    },
  )

  it("shows Enter ticket code, Session ended, on a later 401", async () => {
    const { w } = await asGuest()
    w.expire()
    await userEvent.fill(page.getByLabelText("Your reply"), "Any news?")
    w.once(`POST /api/v1/records/delivery/${ticket().id}/comments`, problem(401, "invalid_token"))
    await userEvent.click(button("Send reply"))
    await expect.element(h1("Enter your ticket code")).toBeVisible()
    expect(text()).toContain("Your session has ended. Enter your ticket code to open your ticket again.")
    await expect.element(codeField()).toHaveValue("")
    await expectAccessible()
  })

  it("signs out to Sign in with no notice", async () => {
    await asGuest()
    await userEvent.click(button("Sign out"))
    await expect.element(h1("Sign in to support")).toBeVisible()
    expect(text()).not.toContain("session has ended")
  })
})

describe("claim a ticket", () => {
  const CLAIM = "POST /api/v1/guest-tickets:claim"
  const claimed = { body: { entity_type: "delivery", id: ticket().id, number: NUMBER } }
  async function toClaim() {
    const w = world({ session: "customer" })
    const app = await open(w.routes)
    await userEvent.click(link("Add it with its ticket code"))
    await expect.element(h1("Add a ticket with its code")).toBeVisible()
    return { ...app, w }
  }
  async function move(code = CODE) {
    await userEvent.fill(codeField(), code)
    await userEvent.click(button("Move to my account"))
  }

  it("moves the ticket and offers to open it", async () => {
    const { server, w } = await toClaim()
    await expect.element(codeField()).toHaveFocus()
    expect(text()).toContain("After that, its ticket code stops working.")
    await expectAccessible()
    w.once(CLAIM, claimed)
    await move()
    await expect.element(h1("Ticket moved to your account")).toHaveFocus()
    expect(text()).toContain(`You'll find ${NUMBER} in My tickets from now on.`)
    expect(server.of(CLAIM)[0]!.body).toEqual({ code: CODE })
    expect(storages()).not.toContain(CODE)
    await expectAccessible()
    await userEvent.click(link("Open ticket"))
    await expect.element(h1("Parcel arrived with a broken lid")).toBeVisible()
  })

  it("is linked from an empty list too, and not with guests off", async () => {
    const w = world({ session: "customer" })
    w.once("GET /api/v1/records/delivery", { body: { items: [] } })
    await open(w.routes)
    await expect.element(page.getByRole("heading", { name: "You haven't raised a ticket yet" })).toBeVisible()
    await expect.element(link("Add it with its ticket code")).toBeVisible()
    await cleanup()
    const off = world({ session: "customer", config: { guest: false } })
    await open(off.routes)
    await expect.element(h1("My tickets")).toBeVisible()
    await expect.element(link(NUMBER)).toBeVisible()
    expect(document.body.innerHTML).not.toMatch(/ticket code|\/portal\/claim/i)
  })

  it.each([
    [problem(404, "not_found"), "We couldn't find a ticket with this code. Check it, or contact support."],
    [problem(429, "rate_limited"), "Too many tries. Wait an hour, then try again."],
    [problem(503, "retry_later"), "We can't check your code right now. Try again in a few minutes."],
    [problem(409, "conflict"), "We can't check your code right now. Try again in a few minutes."],
    [lost, "We can't check your code right now. Try again in a few minutes."],
  ])("answers a refused claim (%#), and a retry keeps the key", async (answer, message) => {
    const { server, w } = await toClaim()
    w.once(CLAIM, answer, claimed)
    await move()
    await expect.element(page.getByRole("alert")).toHaveTextContent(message)
    await expectAccessible()
    await userEvent.click(button("Move to my account"))
    await expect.element(h1("Ticket moved to your account")).toBeVisible()
    const [first, second] = server.of(CLAIM)
    expect(second!.headers.get("Idempotency-Key")).toBe(first!.headers.get("Idempotency-Key"))
  })

  it("sends nothing for an incomplete code, and shows Moving while it runs", async () => {
    const { server, w } = await toClaim()
    await move("K7MW")
    await expect.element(page.getByRole("alert")).toHaveTextContent("Enter all 12 characters of the code.")
    expect(server.of(CLAIM)).toHaveLength(0)
    w.once(CLAIM, () => new Promise(() => {}))
    await move()
    await expect.element(button("Moving…")).toHaveAttribute("aria-disabled", "true")
    await expect.element(page.getByRole("status")).toHaveTextContent("Moving the ticket")
  })

  it("shows Session ended on 401", async () => {
    const { w } = await toClaim()
    w.once(CLAIM, problem(401, "invalid_token"))
    await move()
    await expect.element(h1("Sign in to support")).toBeVisible()
    expect(text()).toContain("Your session has ended. Sign in again to continue.")
  })

  it("shows Sign in, with no notice, on 403", async () => {
    const { w } = await toClaim()
    w.once(CLAIM, problem(403, "external_not_allowed"))
    await move()
    await expect.element(h1("Sign in to support")).toBeVisible()
    expect(text()).not.toContain("session has ended")
  })
})

it("changes nothing on Sign in when guests are off", async () => {
  await open(signedOut({ "GET /portal/config": { body: CONFIG } }))
  await expect.element(h1("Sign in to support")).toBeVisible()
  expect(page.getByRole("heading", { level: 2 }).query()).toBeNull()
})

describe("at 320 px", () => {
  afterEach(async () => {
    await page.viewport(1280, 800)
  })

  /** Nothing scrolls sideways, and every control is at least 44 px high (the checkbox sits in a 44 px label). */
  function expectFits() {
    expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(320)
    const small = [...document.querySelectorAll<HTMLElement>('button, a, input:not([type="checkbox"]), textarea')]
      .filter((e) => e.checkVisibility() && !e.closest(".sr-only") && !e.classList.contains("sr-only"))
      // A link inside a sentence is the sentence's size.
      .filter((e) => e.getBoundingClientRect().height < 44)
      .map((e) => `${e.tagName} ${e.textContent || e.id}`)
    expect(small).toEqual([])
  }

  it("fits on sign in, the form, Your code and the ticket", async () => {
    await page.viewport(320, 700)
    const w = world()
    await open(w.routes)
    await expect.element(link("I have a ticket code")).toBeVisible()
    expectFits()
    await userEvent.click(link("Continue without email"))
    await expect.element(page.getByLabelText(/Summary/)).toBeVisible()
    expectFits()
    await fillAndSubmit()
    await shownCode()
    const code = page.getByRole("img", { name: "K 7 M W, 4 Q X R, 9 T D H" }).element()
    expect(code.scrollWidth).toBeLessThanOrEqual(code.clientWidth)
    expect(code.getBoundingClientRect().height).toBeLessThan(80)
    expectFits()
    await userEvent.click(button("I've kept it, open my ticket"))
    await expect.element(h1("Parcel arrived with a broken lid")).toBeVisible()
    expectFits()
  })

  it("fits on Enter ticket code and Claim a ticket", async () => {
    await page.viewport(320, 700)
    await open(world().routes, "/portal/guest/open")
    await expect.element(h1("Enter your ticket code")).toBeVisible()
    expectFits()
    await cleanup()
    await open(world({ session: "customer" }).routes, "/portal/claim")
    await expect.element(h1("Add a ticket with its code")).toBeVisible()
    expectFits()
  })
})

const PUZZLE = "GET /portal/puzzle"
const settle = () => new Promise((done) => setTimeout(done, 500))

/** Holds the next answer to `key`. The fake server acts, and sets its cookie, only when it answers. */
function holdBack(w: ReturnType<typeof world>, key: string) {
  let release = () => {}
  w.once(key, (call) => new Promise((done) => (release = () => done(w.real(key, call)))))
  return () => release()
}

/** A world in which another guest already saved a ticket, reachable with the first code. */
function withSavedTicket(over: Parameters<typeof world>[0] = {}) {
  const w = world(over)
  const theirs = ticket({ data: { summary: "The saved ticket", description: "x" } })
  w.guests.push({ id: "88888888-8888-4888-8888-888888888888", code: CODE, ticket: theirs })
  w.routes[`GET /api/v1/records/delivery/${theirs.id}`] = { body: theirs }
  return w
}

describe("leaving while a guest is starting", () => {
  /** Presses "Continue without email", then "Back to sign in" while `key` has no answer. */
  async function leaveDuring(key: string, w = world()) {
    const release = holdBack(w, key)
    const app = await open(w.routes)
    await userEvent.click(link("Continue without email"))
    await expect.poll(() => app.server.of(key).length).toBe(1)
    await userEvent.click(link("Back to sign in"))
    await expect.element(h1("Sign in to support")).toBeVisible()
    return { ...app, w, release }
  }

  it("never sends the start when they leave before it is sent", async () => {
    const { server, release } = await leaveDuring(PUZZLE)
    release()
    await settle()
    expect(server.of(START)).toHaveLength(0)
  })

  it("ignores the answer of a start that was sent, and keeps what they typed meanwhile", async () => {
    const { server, release } = await leaveDuring(START)
    await userEvent.fill(page.getByLabelText("Email address"), "dana@example.com")
    const reads = server.of("GET /api/v1/me").length
    release()
    await settle()
    await expect.element(page.getByLabelText("Email address")).toHaveValue("dana@example.com")
    expect(server.of("GET /api/v1/me")).toHaveLength(reads)
  })

  it("opens a ticket by its code only once the abandoned start is answered, and keeps it", async () => {
    const { server, w, release } = await leaveDuring(START, withSavedTicket())
    await userEvent.click(link("I have a ticket code"))
    await openWith(CODE)
    await expect.element(button("Checking…")).toBeVisible()
    await settle()
    expect(server.of(LOOKUP)).toHaveLength(0)
    release()
    await expect.element(h1("The saved ticket")).toBeVisible()
    await settle()
    await expect.element(h1("The saved ticket")).toBeVisible()
    expect(w.state.session).toBe(w.guests[0])
  })

  it("verifies an emailed code only once the abandoned start is answered", async () => {
    const w = world()
    w.routes["POST /portal/code"] = { status: 202, body: {} }
    w.routes["POST /portal/code/verify"] = () => ((w.state.session = "customer"), { body: { status: "signed_in" } })
    const { server, release } = await leaveDuring(START, w)
    await userEvent.fill(page.getByLabelText("Email address"), "dana@example.com")
    await userEvent.click(button("Send code"))
    await userEvent.fill(page.getByLabelText("Code", { exact: true }), "123456")
    await userEvent.click(page.getByRole("button", { name: /^Sign in/ }))
    await settle()
    expect(server.of("POST /portal/code/verify")).toHaveLength(0)
    release()
    await expect.element(h1("My tickets")).toBeVisible()
    expect(w.state.session).toBe("customer")
  })

  it("goes to the company's sign-in only once the abandoned start is answered", async () => {
    const w = world({ config: { company_sign_in: true, sign_in_buttons: [{ id: "c1", label: "Globex" }] } })
    const { leave, release } = await leaveDuring(START, w)
    await userEvent.click(link("Sign in with Globex"))
    await settle()
    expect(leave).not.toHaveBeenCalled()
    release()
    await expect.poll(() => leave.mock.calls.length).toBe(1)
  })

  it("starts another guest only once the abandoned start is answered, and saves under the new one", async () => {
    const { server, release } = await leaveDuring(START)
    await userEvent.click(link("Continue without email"))
    await settle()
    expect(server.of(START)).toHaveLength(1)
    release()
    await expect.element(page.getByLabelText(/Summary/)).toBeVisible()
    await fillAndSubmit()
    await shownCode(CODES[1]!)
  })
})

it("keeps the form while a submit starts a new guest, and then shows the code", async () => {
  const { server, w } = await toForm()
  w.expire()
  await fillAndSubmit()
  await expect.element(page.getByRole("alert")).toHaveTextContent(LATE)
  const release = holdBack(w, START)
  await userEvent.click(button("Submit ticket"))
  await expect.poll(() => server.of(START).length).toBe(2)
  await userEvent.click(link("Back to sign in"))
  await settle()
  release()
  await shownCode(CODES[1]!)
})

describe("what a screen reader is told", () => {
  const status = () => page.getByRole("status").element()

  it("has the status line for Code copied on the page before it is filled", async () => {
    const write = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue()
    await toForm()
    await fillAndSubmit()
    await shownCode()
    const line = status()
    expect(line.textContent).toBe("")
    await userEvent.click(button("Copy code"))
    await expect.poll(() => line.textContent).toBe("Code copied. Paste it somewhere you'll find it later.")
    const style = getComputedStyle(line)
    const success = document.body.appendChild(document.createElement("i"))
    success.style.color = "var(--nava-color-success)"
    expect([style.color, style.fontWeight]).toEqual([getComputedStyle(success).color, "500"])
    success.remove()
    write.mockRestore()
  })

  it("says Checking and the wait on a status line that was already there", async () => {
    const w = world()
    w.once(LOOKUP, () => new Promise(() => {}))
    await open(w.routes, "/portal/guest/open")
    await expect.element(codeField()).toHaveFocus()
    const line = status()
    expect(line.textContent).toBe("")
    await openWith(CODE)
    await expect.poll(() => line.textContent).toBe("Checking… This takes a few seconds.")
  })

  it("says to keep the page open with Saving", async () => {
    const { w } = await toForm()
    w.once(CREATE, () => new Promise(() => {}))
    await fillAndSubmit()
    await expect.poll(() => page.getByRole("status").elements().map((e) => e.textContent)).toContain("Saving… Keep this page open. Your ticket code comes next.")
  })

  it("describes the code field with the session-ended notice", async () => {
    const w = withSavedTicket()
    await open(w.routes)
    await userEvent.click(link("I have a ticket code"))
    await openWith(CODE)
    await expect.element(h1("The saved ticket")).toBeVisible()
    w.expire()
    await userEvent.fill(page.getByLabelText("Your reply"), "Any news?")
    await userEvent.click(button("Send reply"))
    await expect.element(h1("Enter your ticket code")).toBeVisible()
    await expect.element(codeField()).toHaveAccessibleDescription(/Your session has ended\. Enter your ticket code/)
  })
})

it("puts focus on Submit ticket after a changed consent text is accepted again", async () => {
  const w = world({ config: { consent: { version: "1", text: "We keep your tickets." } } })
  await open(w.routes)
  await userEvent.click(link("Continue without email"))
  await userEvent.click(page.getByRole("checkbox"))
  await userEvent.click(button("Continue"))
  await expect.element(page.getByLabelText(/Summary/)).toBeVisible()
  w.expire()
  await fillAndSubmit()
  await expect.element(page.getByRole("alert")).toHaveTextContent(LATE)
  w.once(START, () => ((w.config.consent = { version: "2", text: "We keep your tickets for a year." }), problem(422, "consent_required")))
  await userEvent.click(button("Submit ticket"))
  await expect.element(h1("Before you raise a ticket")).toBeVisible()
  await userEvent.click(page.getByRole("checkbox"))
  await userEvent.click(button("Continue"))
  await expect.element(button("Submit ticket")).toHaveFocus()
})

describe("as designed", () => {
  it("draws a line between the introduction and the consent text", async () => {
    await open(world({ config: { consent: { version: "1", text: "We keep your tickets." } } }).routes)
    await userEvent.click(link("Continue without email"))
    await expect.element(h1("Before you raise a ticket")).toBeVisible()
    expect(getComputedStyle(document.querySelector("form")!).borderTopWidth).toBe("1px")
  })

  it("draws Moved straight on the page, with a button as wide as its label", async () => {
    const w = world({ session: "customer" })
    await open(w.routes, "/portal/claim")
    w.once("POST /api/v1/guest-tickets:claim", { body: { entity_type: "delivery", id: ticket().id, number: NUMBER } })
    await userEvent.fill(codeField(), CODE)
    await userEvent.click(button("Move to my account"))
    await expect.element(h1("Ticket moved to your account")).toHaveFocus()
    expect(h1("Ticket moved to your account").element().closest("section")).toBeNull()
    expect(link("Open ticket").element().getBoundingClientRect().width).toBeLessThan(200)
  })

  it("fits the widest code in its box at 320 px", async () => {
    await page.viewport(320, 700)
    const wide = "HWMQ4GWN8DQW" // it stuck out at 24 px
    const w = world()
    w.once(START, (call) => (w.real(START, call), (w.guests[0]!.code = wide), { status: 201, body: { code: wide } }))
    await toForm(w)
    await fillAndSubmit()
    await shownCode(wide)
    const box = page.getByRole("img", { name: /^H W M Q/ }).element()
    expect(box.scrollWidth).toBeLessThanOrEqual(box.clientWidth)
    expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(320)
    await page.viewport(1280, 800)
  })
})
