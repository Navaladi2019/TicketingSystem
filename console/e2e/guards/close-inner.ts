// Run only by e2e/guards-close.spec.ts, which reads each result.
import { test as guarded, type Guard } from "./fixture.ts"

/** Automatic, so it is set up before the guard and cleaned up after it: the line marks the end of the guard's clean-up. */
const test = guarded.extend<{ clock: void }>({
  clock: [
    async ({}, use) => {
      await use()
      console.log(`guard-ended=${Date.now()}`)
    },
    { auto: true },
  ],
})

const ORIGIN = "http://console.test"

async function open(guard: Guard) {
  guard.setOrigins(ORIGIN, "http://issuer.test/realms/nava")
  const busy = "<script>document.addEventListener('DOMContentLoaded', () => { console.log('busy'); for (;;); })</script>"
  await guard.context.route("**/*", (r) => r.fulfill({ contentType: "text/html", body: `<!doctype html><title>x</title>${r.request().url().endsWith("/busy") ? busy : ""}` }))
  await guard.page.goto(`${ORIGIN}/`)
}

/** The first close, the fixture's, hangs; Playwright's own clean-up after the failure gets the real one. */
function hangClose(guard: Guard) {
  const real = guard.context.close.bind(guard.context)
  guard.context.close = () => {
    guard.context.close = real
    console.log(`close-started=${Date.now()}`)
    return new Promise<void>(() => {})
  }
}

test("close never finishes", async ({ guard }) => {
  await open(guard)
  hangClose(guard)
})

test("close never finishes after a breach", async ({ guard }) => {
  await open(guard)
  await guard.page.evaluate(() => console.error("[csp] script-src http://evil.test/x.js"))
  hangClose(guard)
})

test("close never finishes in a test that is meant to fail", async ({ guard }) => {
  test.fail()
  await open(guard)
  hangClose(guard)
})

/**
 * Makes Playwright's own wait for the recording endless, which is what hangs context.close(): as the close starts, the page
 * opens a document that never answers again, so the recorder never gets the page data it asks for.
 */
function stickRecording(guard: Guard) {
  const real = guard.context.close.bind(guard.context)
  guard.context.close = async () => {
    guard.context.close = real
    const busy = guard.page.waitForEvent("console", (m) => m.text() === "busy")
    await guard.page.evaluate(() => void setTimeout(() => (location.href = "/busy"), 0))
    await busy
    await new Promise((ok) => setTimeout(ok, 500))
    await real()
  }
}

test("stuck recording", async ({ guard }) => {
  await open(guard)
  stickRecording(guard)
})

test("stuck recording, forbidden text in a network call", async ({ guard }) => {
  await open(guard)
  guard.forbid("Acme Corp")
  await guard.page.evaluate(async () => {
    /* eslint-disable-next-line no-restricted-globals -- the leak CI-C1 exists to catch */
    await fetch("/api/v1/me?who=Acme%20Corp")
  })
  stickRecording(guard)
})

test("normal close", async ({ guard }) => {
  await open(guard)
})

test("normal close, forbidden text in a network call", async ({ guard }) => {
  await open(guard)
  guard.forbid("Acme Corp")
  await guard.page.evaluate(async () => {
    /* eslint-disable-next-line no-restricted-globals -- the leak CI-C1 exists to catch */
    await fetch("/api/v1/me?who=Acme%20Corp")
  })
})
