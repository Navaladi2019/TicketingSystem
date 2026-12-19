// TICK-1429: guard.forbidValue also checks what the console sends. The SDK calls fetch() with a Request object, for which
// Playwright's postData() is null, so the guard once looked at nothing here and said nothing.
import type { IncomingMessage } from "node:http"
import { fileURLToPath } from "node:url"

import { expect, test, type Guard } from "./guards/fixture.ts"
import { startStub, type Stub } from "./stub-server.ts"

const dist = fileURLToPath(new URL("../dist", import.meta.url))
const CANARY = "424242"

/** A broken setup must not count as the expected red. `test.fail(false)` does not undo `test.fail()`; this does. */
const notExpectedRed = () => void (test.info().expectedStatus = "passed")

/**
 * Raises a request titled `title` in the built console. The answer does not repeat the title and the form is gone
 * afterwards, so the request body is the only place the guard can find it.
 */
async function raise(guard: Guard, title: string, { forbid = true, beforeClose }: { forbid?: boolean; beforeClose?: (arrived: () => string) => Promise<void> } = {}) {
  const sent: unknown[] = []
  const stub: Stub = await startStub({
    dist,
    api: (path, _query, req) => {
      if (path !== "/api/v1/records/incident" || req.method !== "POST") return undefined
      sent.push(req.body)
      return { status: 201, body: { id: "00000000-0000-4000-8000-000000000001", type: "incident", number: "INC1", version: 1, state: "new", data: {}, created_at: "2026-12-01T10:00:00Z", updated_at: "2026-12-01T10:00:00Z" } }
    },
  })
  // Every byte of a request body that reaches the stub, also of a call it refuses (401).
  let arrived = ""
  stub.server.on("request", (req: IncomingMessage) => void req.on("data", (chunk: Buffer) => void (arrived += chunk.toString())))
  guard.setOrigins(stub.url, `${stub.url}/realms/nava`)
  if (forbid) guard.forbidValue(CANARY)
  // The stub stops after the guard closed the context: an afterEach would run before it.
  const close = guard.context.close.bind(guard.context)
  guard.context.close = async () => {
    await beforeClose?.(() => arrived)
    await close()
    stub.server.close()
  }
  const { page } = guard
  await page.goto(`${stub.url}/portal/raise/incident`)
  await page.getByLabel("Title").fill(title)
  await page.getByRole("button", { name: "Submit request" }).click()
  await expect(page.getByTestId("state-not-found")).toBeVisible()
  await page.waitForLoadState("networkidle")
  return sent
}

// The control for the next test: the guard can read this body, so the next one is red for the value and nothing else.
test("a form submit without the value stays green", async ({ guard }) => {
  expect(await raise(guard, "A broken screen")).toEqual([{ data: { title: "A broken screen" } }])
})

test("the value in a form submit turns the run red", async ({ guard }) => {
  test.fail()
  const sent = await raise(guard, `Salary ${CANARY}`)
  if (!JSON.stringify(sent).includes(CANARY)) {
    notExpectedRed()
    throw new Error("setup: the value was not sent")
  }
})

test("a request body the guard cannot read turns the run red", async ({ guard }) => {
  test.fail()
  await raise(guard, "A broken screen")
  // Not sent with fetch(), and a Blob: neither the page's report nor postData() has it. It does not hold the value.
  await guard.page.evaluate(
    () =>
      new Promise<void>((ok) => {
        // eslint-disable-next-line no-restricted-globals -- the call the guard has to refuse
        const x = new XMLHttpRequest()
        x.open("POST", "/api/v1/records/incident")
        x.onloadend = () => ok()
        x.send(new Blob(["{}"], { type: "application/json" }))
      }),
  )
})

test("the value in a request the page sends during the last check turns the run red", async ({ guard }) => {
  test.fail()
  await raise(guard, "A broken screen", {
    beforeClose: async (arrived) => {
      for (let i = 0; i < 100 && !arrived().includes(CANARY); i++) await new Promise((ok) => setTimeout(ok, 50))
      if (!arrived().includes(CANARY)) notExpectedRed()
    },
  })
  // The guard's last read of the page starts the call, so it comes after the wait for open calls.
  await guard.page.evaluate((value) => {
    const text = document.body.innerText
    const send = () => void window.fetch(new Request("/api/v1/records/incident", { method: "POST", body: JSON.stringify({ late: value }) })).catch(() => {}) // eslint-disable-line no-restricted-properties -- the call the guard has to catch
    Object.defineProperty(document.body, "innerText", { get: () => (setTimeout(send, 15), text) })
  }, CANARY)
})

test("the value in a request sent before forbidValue was called turns the run red", async ({ guard }) => {
  test.fail()
  const sent = await raise(guard, `Salary ${CANARY}`, { forbid: false })
  if (!JSON.stringify(sent).includes(CANARY)) {
    notExpectedRed()
    throw new Error("setup: the value was not sent")
  }
  guard.forbidValue(CANARY)
})
