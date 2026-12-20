// TICK-1429 security review (criterion 2): the guard must fail a run when a response BODY carries a forbidden
// value, not only a URL or a log line. No stack needed: the routes are answered here.
import { expect } from "@playwright/test"

import { test } from "./guards/fixture.ts"

const CANARY = "424242"

test("a masked value in an API response turns the run red", async ({ guard }) => {
  test.fail() // The fixture must report the canary below; "expected to fail, but passed" means the guard is blind.
  const origin = "http://console.test"
  guard.setOrigins(origin, "http://issuer.test/realms/nava")
  guard.forbidValue(CANARY)
  await guard.context.route("**/*", (r) =>
    r.request().url().includes("/api/v1/") ? r.fulfill({ json: { impact: { leaked: Number(CANARY) } } }) : r.fulfill({ contentType: "text/html", body: "<!doctype html><title>x</title>" }),
  )
  const res = await guard.page.goto(`${origin}/api/v1/groups`)
  const got = (await res?.text()) ?? ""
  if (!got.includes(CANARY)) throw new Error("setup: the canary was not served")
  expect(got).toContain(CANARY)
})

test("a masked value on a screen turns the run red, also with a thousands separator", async ({ guard }) => {
  test.fail()
  const origin = "http://console.test"
  guard.setOrigins(origin, "http://issuer.test/realms/nava")
  guard.forbidValue(CANARY)
  await guard.context.route("**/*", (r) => r.fulfill({ contentType: "text/html", body: "<!doctype html><title>x</title><p>Salary: 424,242</p>" }))
  await guard.page.goto(`${origin}/admin`)
  await guard.a11y(guard.page, "the screen")
})
