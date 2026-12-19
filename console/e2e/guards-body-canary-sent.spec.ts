// TICK-1429: guard.forbidValue also checks what the console sends. The SDK calls fetch() with a Request object, for which
// Playwright's postData() is null, so the guard once looked at nothing here and said nothing.
import { fileURLToPath } from "node:url"

import { expect, test, type Guard } from "./guards/fixture.ts"
import { startStub, type Stub } from "./stub-server.ts"

const dist = fileURLToPath(new URL("../dist", import.meta.url))
const CANARY = "424242"
let stub: Stub | undefined
test.afterEach(() => void stub?.server.close())

/**
 * Raises a request titled `title` in the built console. The answer does not repeat the title and the form is gone
 * afterwards, so the request body is the only place the guard can find it.
 */
async function raise(guard: Guard, title: string) {
  const sent: unknown[] = []
  stub = await startStub({
    dist,
    api: (path, _query, req) => {
      if (path !== "/api/v1/records/incident" || req.method !== "POST") return undefined
      sent.push(req.body)
      return { status: 201, body: { id: "00000000-0000-4000-8000-000000000001", type: "incident", number: "INC1", version: 1, state: "new", data: {}, created_at: "2026-12-01T10:00:00Z", updated_at: "2026-12-01T10:00:00Z" } }
    },
  })
  guard.setOrigins(stub.url, `${stub.url}/realms/nava`)
  guard.forbidValue(CANARY)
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
    test.fail(false)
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
