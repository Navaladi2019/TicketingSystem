import { afterEach, beforeEach, expect, it } from "vitest"
import { page, userEvent } from "vitest/browser"
import { cleanup } from "vitest-browser-react"
import { CONFIG, ME, problem, signedIn, signedOut, ticket } from "./fake"
import { open, text } from "./harness"

const ID = "44444444-4444-4444-8444-444444444444"
const ON = { ...CONFIG, company_sign_in: true }
const CONSENT = { ...ON, consent: { version: "1", text: "Acme uses your address." } }
const h1 = (name: string) => page.getByRole("heading", { level: 1, name })
beforeEach(() => { window.localStorage.clear(); window.sessionStorage.clear() })
afterEach(async () => { await cleanup() })

it("a company sign-in shows the next person nothing of the last one's", async () => {
  let who = "a"
  const second = ticket({ id: "55555555-4444-4444-8444-444444444444", number: "CASE-0001" })
  await open(signedIn({
    "GET /portal/config": { body: ON },
    "GET /api/v1/me": () => ({ body: who === "a" ? ME : { ...ME, user_id: "55555555-5555-4555-8555-555555555555" } }),
    "GET /api/v1/records/delivery": () => ({ body: { items: [who === "a" ? ticket() : second] } }),
  }))
  await expect.element(page.getByRole("link", { name: "CASE-0412" })).toBeVisible()
  who = "b"
  const seen: string[] = []
  window.history.pushState(null, "", "/portal/company/done")
  window.dispatchEvent(new PopStateEvent("popstate"))
  await expect.element(h1("Finishing sign-in")).toBeVisible()
  const watch = new MutationObserver(() => seen.push(text()))
  watch.observe(document.body, { subtree: true, childList: true, characterData: true })
  await expect.element(page.getByRole("link", { name: "CASE-0001" })).toBeVisible()
  watch.disconnect()
  expect(seen.some((s) => s.includes("CASE-0412"))).toBe(false)
})

it.each(["?connection=" + ID + "&agreed=true&agreedTo=1&consent_version=1&version=1#agreed=1", "?agreedTo=1", "?connection=" + ID + "&connection=x"])("consent stays unticked and unsent for %s", async (q) => {
  const { server, leave } = await open(signedOut({ "GET /portal/config": { body: CONSENT }, "POST /portal/sso/start": { body: { location: "https://c.example/" } } }), "/portal/company/consent" + q)
  await expect.element(page.getByLabelText("I agree")).not.toBeChecked()
  await userEvent.click(page.getByRole("button", { name: "Continue" }))
  await expect.element(page.getByRole("alert")).toBeVisible()
  expect(server.of("POST /portal/sso/start")).toHaveLength(0)
  expect(leave).not.toHaveBeenCalled()
})

it.each(["javascript:alert(1)", "//evil.example", "../../logout", "\"><img src=x onerror=alert(1)>"])("the address can't send the browser elsewhere: %s", async (v) => {
  await open(signedOut({ "GET /portal/config": { body: ON } }), "/portal/company/unreachable?connection=" + encodeURIComponent(v))
  await expect.element(page.getByRole("link", { name: "Try again" })).toBeVisible()
  const a = page.getByRole("link", { name: "Try again" }).element() as HTMLAnchorElement
  const u = new URL(a.href)
  expect([u.origin, u.pathname, [...u.searchParams.keys()].join()]).toEqual([window.location.origin, "/portal/sso/start", "connection"])
  expect(document.querySelector("main img")).toBeNull()
})

it.each(["failed", "pending", "unreachable", "consent", "done"])("%s echoes nothing from its address and stores nothing", async (name) => {
  await open(signedOut({ "GET /portal/config": { body: CONSENT }, "GET /api/v1/me": problem(401, "invalid_token") }), `/portal/company/${name}?connection=${ID}&reason=SECRETCO&error_description=SECRETCO&email=SECRETCO`)
  await expect.element(page.getByRole("heading", { level: 1 })).toBeVisible()
  if (name === "done") await expect.element(h1("We couldn't sign you in")).toBeVisible()
  expect(text() + document.title).not.toContain("SECRETCO")
  expect(window.localStorage.length + window.sessionStorage.length).toBe(0)
  if (name === "done") expect(window.location.search).toBe("")
})
