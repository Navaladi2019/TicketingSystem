// TICK-1429 security re-review: where guard.forbidValue could miss the value. Each test serves the canary, so each must turn red.
/* eslint-disable no-restricted-properties -- raw fetch calls: these tests make the responses the guard has to catch */
import { createServer, type Server, type ServerResponse } from "node:http"
import type { AddressInfo } from "node:net"

import { test, type Guard } from "./guards/fixture.ts"

const CANARY = "424242"
let server: Server | undefined
test.afterEach(() => {
  server?.closeAllConnections()
  server?.close()
})

/** Opens a page on a real server whose /api/v1/groups is answered by `api` (a routed answer is never cut or late). */
async function open(guard: Guard, api: (res: ServerResponse) => void) {
  server = createServer((req, res) => {
    if (req.url?.startsWith("/api/")) return api(res)
    res.writeHead(200, { "content-type": "text/html" })
    res.end("<!doctype html><title>x</title><p>ok</p>")
  })
  await new Promise<void>((ok) => server!.listen(0, "127.0.0.1", ok))
  const origin = `http://127.0.0.1:${(server.address() as AddressInfo).port}`
  guard.setOrigins(origin, "http://issuer.test/realms/nava")
  guard.forbidValue(CANARY)
  await guard.page.goto(`${origin}/admin`)
}

test("a body the guard cannot read turns the run red (the page read the value from it)", async ({ guard }) => {
  test.fail()
  await open(guard, (res) => {
    res.writeHead(200, { "content-type": "application/json", "content-length": "100000" })
    res.write(`{"salary":${CANARY},`, () => setTimeout(() => res.destroy(), 200))
  })
  const got = await guard.page.evaluate(async () => {
    const r = await window.fetch("/api/v1/groups")
    return new TextDecoder().decode((await r.body!.getReader().read()).value)
  })
  if (!got.includes(CANARY)) {
    test.fail(false)
    throw new Error("setup: the page never saw the canary")
  }
  await guard.page.waitForTimeout(500)
})

test("a response that arrives after the last check turns the run red", async ({ guard }) => {
  test.fail()
  await open(guard, (res) => void setTimeout(() => res.writeHead(200, { "content-type": "application/json" }).end(`{"salary":${CANARY}}`), 500))
  await guard.page.evaluate(() => void window.fetch("/api/v1/groups").catch(() => {}))
})

test("the value in a console log line turns the run red", async ({ guard }) => {
  test.fail()
  await open(guard, (res) => void res.end("{}"))
  await guard.page.evaluate((v) => console.log(`salary ${v}`), CANARY)
})

test("the value in a URL turns the run red", async ({ guard }) => {
  test.fail()
  await open(guard, (res) => void res.end("{}"))
  await guard.page.evaluate(async (v) => void (await window.fetch(`/api/v1/groups?q=${v}`)), CANARY)
})

test("the value in a form field turns the run red", async ({ guard }) => {
  test.fail()
  await open(guard, (res) => void res.end("{}"))
  await guard.page.evaluate((v) => {
    const i = document.createElement("input")
    i.value = v
    document.body.append(i)
  }, CANARY)
})
