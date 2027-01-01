// A guest's code when the session or the screen changes hands (TICK-1727, ADR-017 D12, E4). Each test is a way to
// save a ticket whose code nobody gets, to start a guest nobody asked for, or to show one person what was read for
// another.
import { afterEach, beforeEach, expect, it } from "vitest"
import { page, userEvent } from "vitest/browser"
import { cleanup } from "vitest-browser-react"

import { ticket } from "./fake"
import { CODES, DASHED, world } from "./guest-world"
import { open, text } from "./harness"

const CREATE = "POST /api/v1/records/delivery"
const START = "POST /portal/guest"
const h1 = (name: string) => page.getByRole("heading", { level: 1, name })
const settle = () => new Promise((done) => setTimeout(done, 500))

beforeEach(() => {
  window.localStorage.clear()
  window.sessionStorage.clear()
})
afterEach(async () => {
  await cleanup()
})

/** A guest's form, sent, with the answer held back until `answer` is called. */
async function saving() {
  const w = world()
  const { server } = await open(w.routes)
  await userEvent.click(page.getByRole("link", { name: "Continue without email" }))
  await userEvent.fill(page.getByLabelText(/Summary/), "Parcel arrived with a broken lid")
  await userEvent.fill(page.getByLabelText(/Description/), "The lid was cracked.")
  let answer = () => {}
  w.once(CREATE, (call) => {
    const saved = w.real(CREATE, call)
    return new Promise((done) => (answer = () => done(saved)))
  })
  await userEvent.click(page.getByRole("button", { name: "Submit ticket" }))
  await expect.poll(() => w.saved()).toBe(1)
  return { w, server, answer: () => answer() }
}

it.each([
  ["Back to sign in", () => userEvent.click(page.getByRole("link", { name: "Back to sign in" }))],
  ["the browser's Back", async () => window.history.back()],
])("starts no second guest when the person leaves by %s while the ticket is being saved", async (_, leave) => {
  const { w, server, answer } = await saving()
  await leave()
  await settle()
  answer()
  await settle()
  expect(server.of(START)).toHaveLength(1)
  // The browser is still the guest who raised the ticket, so they can still reach it.
  expect(w.state.session).toBe(w.guests[0])
})

it("still gives the code of a ticket that was saved while the person was leaving", async () => {
  const { answer } = await saving()
  await userEvent.click(page.getByRole("link", { name: "Back to sign in" }))
  await settle()
  answer()
  await expect.element(h1("Keep your ticket code")).toBeVisible()
  expect(text()).toContain(DASHED(CODES[0]!))
})

it("lets the person leave once a save they left has failed, and starts no other guest", async () => {
  const w = world()
  const { server } = await open(w.routes)
  await userEvent.click(page.getByRole("link", { name: "Continue without email" }))
  await userEvent.fill(page.getByLabelText(/Summary/), "Parcel arrived with a broken lid")
  await userEvent.fill(page.getByLabelText(/Description/), "The lid was cracked.")
  let answer = () => {}
  w.once(CREATE, () => new Promise((done) => (answer = () => done({ status: 503, body: { code: "retry_later" } }))))
  await userEvent.click(page.getByRole("button", { name: "Submit ticket" }))
  await expect.poll(() => server.of(CREATE).length).toBe(1)
  await userEvent.click(page.getByRole("link", { name: "Back to sign in" }))
  await settle()
  answer()
  await expect.element(h1("Sign in to support")).toBeVisible()
  expect(server.of(START)).toHaveLength(1)
})

it("shows nothing of a customer once a code replaced their session, by the browser's Back either", async () => {
  const w = world({ session: "customer" })
  w.guests.push({ id: "88888888-8888-4888-8888-888888888888", code: CODES[0]!, ticket: ticket({ id: "44444444-4444-4444-8444-444444444444", number: "CASE-0999", data: { summary: "The guest's ticket", description: "x" } }) })
  w.routes["GET /api/v1/records/delivery/44444444-4444-4444-8444-444444444444"] = () => ({ body: w.guests[0]!.ticket })
  w.routes["GET /api/v1/records/delivery/44444444-4444-4444-8444-444444444444/comments"] = { body: { items: [] } }
  await open(w.routes)
  await expect.element(page.getByRole("link", { name: ticket().number })).toBeVisible()
  window.history.pushState(null, "", "/portal/guest/open")
  window.dispatchEvent(new PopStateEvent("popstate"))
  await userEvent.fill(page.getByLabelText("Ticket code", { exact: true }), CODES[0]!)
  await userEvent.click(page.getByRole("button", { name: "Open ticket" }))
  await expect.element(h1("The guest's ticket")).toBeVisible()
  window.history.back()
  await settle()
  await expect.element(h1("The guest's ticket")).toBeVisible()
  expect(text()).not.toContain(ticket().number)
})

/** Presses "Continue without email" with the answer to `key` held back, and leaves once it was asked for. */
async function leftWhileStarting(key: string) {
  const w = world()
  const own = { id: "88888888-8888-4888-8888-888888888888", code: CODES[2]!, ticket: ticket() }
  w.guests.push(own)
  let answer = () => {}
  w.once(key, (call) => new Promise((done) => (answer = () => done(w.real(key, call)))))
  const { server } = await open(w.routes)
  await userEvent.click(page.getByRole("link", { name: "Continue without email" }))
  await expect.poll(() => server.of(key).length).toBe(1)
  window.history.back()
  await expect.element(h1("Sign in to support")).toBeVisible()
  return { w, own, server, answer: () => answer() }
}

it("starts no guest when the person leaves before the start is sent", async () => {
  const { server, answer } = await leftWhileStarting("GET /portal/puzzle")
  answer()
  await settle()
  expect(server.of(START)).toHaveLength(0)
})

it("keeps the ticket opened by its code when a start the person left is answered late", async () => {
  const { w, own, answer } = await leftWhileStarting(START)
  await userEvent.click(page.getByRole("link", { name: "I have a ticket code" }))
  await userEvent.fill(page.getByLabelText("Ticket code", { exact: true }), own.code)
  await userEvent.click(page.getByRole("button", { name: "Open ticket" }))
  await settle()
  // The late answer's cookie replaces the browser's session, so the sign-in has to come after it.
  answer()
  await settle()
  await expect.element(h1("Parcel arrived with a broken lid")).toBeVisible()
  expect(w.state.session).toBe(own)
})
