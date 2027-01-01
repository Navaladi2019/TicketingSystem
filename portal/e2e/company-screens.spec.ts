// Pictures of the 15 states of company sign-in, at desktop and 320 px, for the review against the design. The built
// page runs against a fake API, so each state can be reached and held. What the states do is tested elsewhere.
import { createServer, type Server } from "node:http"
import type { AddressInfo } from "node:net"
import { expect, test, type Page } from "@playwright/test"

import { CONFIG, problem, type Answer } from "../test/component/fake"
import { sendPage } from "./built-page"

const OUT = `${process.env.S71_EVIDENCE ?? "test-results/evidence"}/screens`
const ID = "44444444-4444-4444-8444-444444444444"
const BUTTONS = ["Acme account", "Globex staff", "Initech sign-in"].map((label, i) => ({ id: ID.replace(/.$/, String(i)), label }))
const CONSENT = { version: "1", text: "Acme keeps your tickets and your email address for two years." }

let server: Server
let base = ""
let config: unknown
/** What each path answers in the state at hand. "never" holds the request open. */
let answers: Record<string, Answer | "never"> = {}

test.beforeAll(async () => {
  server = createServer((req, res) => {
    const path = new URL(req.url!, "http://localhost").pathname
    const known: Record<string, Answer | "never"> = {
      "/portal/config": { body: config },
      "/portal/puzzle": { body: { puzzle: "p", bits: 8 } },
      "/api/v1/me": problem(401, "invalid_token"),
      "/api/v1/tenant/settings/theme": { body: { light: {} } },
      ...answers,
    }
    const answer = known[path]
    if (answer === "never") return
    if (!answer) return sendPage(res, path)
    res.writeHead(answer.status ?? 200, { "Content-Type": "application/json" })
    res.end(JSON.stringify(answer.body ?? {}))
  })
  await new Promise<void>((done) => server.listen(0, "127.0.0.1", done))
  base = `http://localhost:${(server.address() as AddressInfo).port}`
})

test.afterAll(() => {
  server.closeAllConnections()
  server.close()
})

type State = {
  name: string
  config?: object
  answers?: typeof answers
  path?: string
  act?: (page: Page) => Promise<unknown>
  /** Text on the screen once the state is reached. */
  shows: string
}

const send = async (page: Page) => {
  await page.getByLabel("Email address").fill("pat@customer.example")
  await page.getByRole("button", { name: "Continue" }).click()
}
const carryOn = (page: Page) => page.getByRole("button", { name: "Continue" }).click()
const accept = async (page: Page) => {
  await page.getByLabel("I agree").check()
  await carryOn(page)
}
const consentAt = `company/consent?connection=${ID}`

const STATES: State[] = [
  { name: "sign-in-one-button", config: { sign_in_buttons: BUTTONS.slice(0, 1) }, shows: "Sign in with Acme account" },
  { name: "sign-in-several-buttons", config: { sign_in_buttons: BUTTONS }, shows: "Sign in with Initech sign-in" },
  { name: "emailed-code-off", config: { emailed_code: false }, shows: "Enter your email address to continue." },
  { name: "emailed-code-off-with-buttons", config: { emailed_code: false, sign_in_buttons: BUTTONS }, shows: "Sign in with Initech sign-in" },
  { name: "address-cannot-be-used", config: { emailed_code: false }, answers: { "/portal/code": { status: 202, body: {} } }, act: send, shows: "This address can't be used" },
  { name: "emailed-code-off-try-again-later", config: { emailed_code: false }, answers: { "/portal/code": problem(500, "internal_error") }, act: send, shows: "We can't sign you in right now." },
  { name: "consent", config: { consent: CONSENT }, path: consentAt, shows: CONSENT.text },
  { name: "consent-missing", config: { consent: CONSENT }, path: consentAt, act: carryOn, shows: "Tick the box to continue." },
  {
    name: "consent-text-changed",
    config: { consent: CONSENT },
    answers: { "/portal/sso/start": problem(422, "consent_required") },
    path: consentAt,
    act: accept,
    shows: "changed",
  },
  { name: "consent-try-again-later", config: { consent: CONSENT }, answers: { "/portal/sso/start": problem(500, "internal_error") }, path: consentAt, act: accept, shows: "We can't sign you in right now." },
  { name: "sending-you", config: { consent: CONSENT }, answers: { "/portal/sso/start": "never" }, path: consentAt, act: accept, shows: "Opening the page" },
  { name: "finishing", answers: { "/api/v1/me": "never" }, path: "company/done", shows: "Finishing sign-in" },
  { name: "could-not-sign-in", path: "company/failed", shows: "We couldn't sign you in" },
  { name: "page-unreachable", path: `company/unreachable?connection=${ID}`, shows: "We can't reach your sign-in page" },
  { name: "waiting-for-approval", path: "company/pending", shows: "Waiting for approval" },
]

test("the 15 states at desktop and 320 px", async ({ browser }) => {
  test.setTimeout(300_000)
  expect(STATES).toHaveLength(15)
  for (const [i, state] of STATES.entries()) {
    config = { ...CONFIG, company_sign_in: true, sign_in_buttons: [], ...state.config }
    answers = state.answers ?? {}
    for (const width of [1280, 320]) {
      const context = await browser.newContext({ viewport: { width, height: 800 } })
      const page = await context.newPage()
      await page.goto(`${base}/portal/${state.path ?? ""}`)
      await state.act?.(page)
      // The bot puzzle takes a random number of tries, so a sent address can take some seconds.
      await expect(page.getByRole("main").getByText(state.shows).first(), state.name).toBeVisible({ timeout: 60_000 })
      await page.screenshot({ path: `${OUT}/${String(i + 1).padStart(2, "0")}-${state.name}-${width}.png`, fullPage: true, animations: "disabled" })
      await context.close()
    }
  }
})
