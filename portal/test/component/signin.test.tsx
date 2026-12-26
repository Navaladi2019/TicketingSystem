import { afterEach, beforeEach, describe, expect, it } from "vitest"
import { page, userEvent } from "vitest/browser"
import { cleanup } from "vitest-browser-react"

import { CONFIG, problem, signedIn, signedOut } from "./fake"
import { expectAccessible, open, text } from "./harness"

const h1 = (name: string) => page.getByRole("heading", { level: 1, name })
const email = () => page.getByLabelText("Email address")
const code = () => page.getByLabelText("Code", { exact: true })
const button = (name: string) => page.getByRole("button", { name })

beforeEach(() => window.localStorage.clear())
afterEach(async () => {
  await cleanup()
})

async function askForCode(address = "pat@customer.example") {
  await userEvent.fill(email(), address)
  await userEvent.click(button("Send code"))
  await expect.element(h1("Enter your code")).toBeVisible()
}

describe("not available", () => {
  it.each([
    ["the address is no portal", problem(404, "not_found")],
    ["no sign-in method is on", { body: { ...CONFIG, emailed_code: false } }],
  ])("says the same when %s: no tenant name, contact or link", async (_, config) => {
    await open(signedOut({ "GET /portal/config": config }))
    await expect.element(h1("This page isn't available")).toBeVisible()
    expect(document.querySelector("main")!.textContent).toBe("This page isn't availableCheck the address, or contact the organisation that gave it to you.")
    expect(document.querySelectorAll("a")).toHaveLength(0)
    await expectAccessible()
  })
})

describe("sign in", () => {
  it("shows the tenant's page, with no session-ended notice on a first visit", async () => {
    await open(signedOut({ "GET /portal/config": { body: { ...CONFIG, banner: "Closed on 25 December." } } }))
    await expect.element(h1("Sign in to support")).toHaveFocus()
    expect(text()).toContain("Closed on 25 December.")
    expect(text()).not.toContain("Your session has ended")
    await expect.element(page.getByRole("link", { name: "support@acme.example" })).toHaveAttribute("href", "mailto:support@acme.example")
    await expect.element(page.getByRole("link", { name: "Terms" })).toHaveAttribute("href", "https://acme.example/terms")
    await expectAccessible()
  })

  it("checks the address in the browser and sends nothing", async () => {
    const { server } = await open(signedOut())
    await userEvent.fill(email(), "pat")
    await userEvent.click(button("Send code"))
    await expect.element(page.getByRole("alert")).toHaveTextContent("Enter an email address, like name@example.com.")
    await expect.element(email()).toHaveFocus()
    await expect.element(email()).toHaveAttribute("aria-invalid", "true")
    expect(server.of("GET /portal/puzzle")).toHaveLength(0)
    await expectAccessible()
  })

  it("shows Checking while the puzzle is solved and ignores a second press", async () => {
    let release = () => {}
    const { server } = await open(signedOut({ "GET /portal/puzzle": () => new Promise((r) => (release = () => r({ body: { puzzle: "p", bits: 1 } }))) }))
    await userEvent.fill(email(), "pat@customer.example")
    await userEvent.keyboard("{Enter}")
    await expect.element(button("Checking…")).toHaveAttribute("aria-disabled", "true")
    await expect.element(email()).toHaveAttribute("readonly")
    await expect.element(page.getByRole("status")).toHaveTextContent("This takes a few seconds.")
    await userEvent.click(button("Checking…"), { force: true })
    expect(server.of("GET /portal/puzzle")).toHaveLength(1)
    release()
    await expect.element(h1("Enter your code")).toHaveFocus()
    expect(server.of("POST /portal/code")[0]!.body).toEqual({ email: "pat@customer.example", puzzle: "p", solution: "1" })
  })

  it.each([429, 503])("says to try again on %i and keeps the address", async (status) => {
    await open(signedOut({ "POST /portal/code": problem(status, "retry_later") }))
    await userEvent.fill(email(), "pat@customer.example")
    await userEvent.click(button("Send code"))
    await expect.element(page.getByRole("alert")).toHaveTextContent("We can't send codes right now. Try again in a few minutes.")
    await expect.element(email()).toHaveValue("pat@customer.example")
    await expectAccessible()
  })
})

describe("enter code", () => {
  it("has the fixed copy, and Change goes back with the address filled in", async () => {
    await open(signedOut())
    await askForCode()
    expect(text()).toContain("If this address can use this portal, we sent a code")
    expect(text()).toContain("No code after a few minutes? Try again later or contact support.")
    await expect.element(code()).toHaveAttribute("autocomplete", "one-time-code")
    await expect.element(code()).toHaveAttribute("autocapitalize", "characters")
    await expectAccessible()
    await userEvent.click(button("Change"))
    await expect.element(email()).toHaveValue("pat@customer.example")
  })

  it("keeps pat@customer.example on one line beside Change at 320 px", async () => {
    await page.viewport(320, 800)
    try {
      await open(signedOut())
      await askForCode()
      expect(page.getByText("pat@customer.example").element().getClientRects()).toHaveLength(1)
      expect(page.getByText("pat@customer.example").element().getBoundingClientRect().height).toBeLessThan(30)
    } finally {
      await page.viewport(1280, 800)
    }
  })

  it("gives one message for every refused code", async () => {
    await open(signedOut({ "POST /portal/code/verify": problem(401, "code_refused") }))
    await askForCode()
    await userEvent.fill(code(), "k7mp2xq4")
    await userEvent.click(button("Sign in"))
    await expect.element(page.getByRole("alert")).toHaveTextContent("This code is wrong or has expired. Check it, or go back and ask for a new one.")
    await expect.element(code()).toHaveFocus()
    expect(text()).not.toContain("Your session has ended")
    await expectAccessible()
  })

  it("says to try again when the code can't be checked", async () => {
    await open(signedOut({ "POST /portal/code/verify": problem(503, "retry_later") }))
    await askForCode()
    await userEvent.fill(code(), "K7MP2XQ4")
    await userEvent.click(button("Sign in"))
    await expect.element(page.getByRole("alert")).toHaveTextContent("We can't check your code right now. Try again in a few minutes.")
  })

  it("requires the consent box, and asks again when the text changed", async () => {
    let config = { ...CONFIG, consent: { version: "1", text: "We use your address." } }
    const { server } = await open(
      signedOut({
        "GET /portal/config": () => ({ body: config }),
        "POST /portal/code/verify": () => {
          config = { ...CONFIG, consent: { version: "2", text: "We use your address and your words." } }
          return problem(422, "consent_required")
        },
      }),
    )
    await askForCode()
    await userEvent.fill(code(), "K7MP2XQ4")
    await userEvent.click(button("Sign in"))
    await expect.element(page.getByRole("alert")).toHaveTextContent("Tick the box to continue.")
    expect(server.of("POST /portal/code/verify")).toHaveLength(0)
    await expectAccessible()
    await userEvent.click(page.getByLabelText("I agree"))
    await userEvent.click(button("Sign in"))
    await expect.element(page.getByRole("alert")).toHaveTextContent("This text has changed. Read it and tick the box to continue.")
    expect(server.of("POST /portal/code/verify")[0]!.body).toEqual({ email: "pat@customer.example", code: "K7MP2XQ4", consent_version: "1" })
    await expect.element(page.getByLabelText("I agree")).not.toBeChecked()
    await expect.element(page.getByLabelText("I agree")).toHaveFocus()
    await expect.element(code()).toHaveValue("K7MP2XQ4")
    expect(text()).toContain("We use your address and your words.")
  })

  it("shows Waiting for approval after pending", async () => {
    await open(signedOut({ "POST /portal/code/verify": { body: { status: "pending" } } }))
    await askForCode()
    await userEvent.fill(code(), "K7MP2XQ4")
    await userEvent.click(button("Sign in"))
    await expect.element(h1("Waiting for approval")).toHaveFocus()
    expect(text()).toContain("Acme needs to approve your access")
    expect(text()).not.toContain("email you")
    await expectAccessible()
  })

  it("goes to My tickets after signed_in", async () => {
    let ok = false
    const routes = signedIn({
      ...signedOut(),
      "GET /api/v1/me": () => (ok ? signedIn()["GET /api/v1/me"] as { body: unknown } : problem(401, "invalid_token")),
      "POST /portal/code/verify": () => {
        ok = true
        return { body: { status: "signed_in" } }
      },
    })
    await open(routes)
    await askForCode()
    await userEvent.fill(code(), "K7MP2XQ4")
    await userEvent.click(button("Sign in"))
    await expect.element(h1("My tickets")).toHaveFocus()
    expect(window.localStorage.length).toBe(1)
    expect(JSON.stringify(window.localStorage)).not.toContain("K7MP2XQ4")
  })
})

describe("sessions", () => {
  it("sends no Authorization header, and a 401 anywhere says the session has ended", async () => {
    const { server } = await open(signedIn({ "GET /api/v1/records/delivery": problem(401, "invalid_token") }))
    await expect.element(h1("Sign in to support")).toBeVisible()
    expect(text()).toContain("Your session has ended. Sign in again to continue.")
    expect(text()).not.toContain("CASE-0412")
    expect(server.calls.every((c) => !c.headers.has("Authorization"))).toBe(true)
    await expectAccessible()
  })

  it("says the session has ended when an earlier sign-in is gone", async () => {
    await open(signedIn())
    await expect.element(h1("My tickets")).toBeVisible()
    await cleanup()
    await open(signedOut())
    await expect.element(h1("Sign in to support")).toBeVisible()
    expect(text()).toContain("Your session has ended")
  })

  it("signs out to an empty Sign in without that notice", async () => {
    const { server } = await open(signedIn({ "POST /portal/logout": { status: 204 } }))
    await expect.element(page.getByRole("link", { name: "CASE-0412" })).toBeVisible()
    await userEvent.click(button("Sign out"))
    await expect.element(h1("Sign in to support")).toHaveFocus()
    expect(server.of("POST /portal/logout")).toHaveLength(1)
    await expect.element(email()).toHaveValue("")
    expect(text()).not.toContain("Your session has ended")
    expect(text()).not.toContain("CASE-0412")
    expect(window.localStorage.length).toBe(0)
  })
})
