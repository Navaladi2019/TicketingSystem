// TICK-1429 security review of 4dc74f53e: ways a test that calls guard.forbidValue could pass with a body nobody checked.
/* eslint-disable no-restricted-properties -- raw fetch calls: these tests make the responses the guard has to catch */
import { createServer, type Server, type ServerResponse } from "node:http"
import type { AddressInfo } from "node:net"

import { test, type Guard } from "./guards/fixture.ts"

const CANARY = "424242"
let server: Server | undefined
let served = 0
test.afterEach(() => {
  server?.closeAllConnections()
  server?.close()
  if (served === 0) test.fail(false) // the canary never left the server: a red run would prove nothing
})

async function open(guard: Guard, api: (res: ServerResponse) => void) {
  served = 0
  server = createServer((req, res) => {
    if (req.url?.startsWith("/api/")) {
      served++
      return api(res)
    }
    res.writeHead(200, { "content-type": "text/html" })
    res.end("<!doctype html><title>x</title><p>ok</p>")
  })
  await new Promise<void>((ok) => server!.listen(0, "127.0.0.1", ok))
  const origin = `http://127.0.0.1:${(server.address() as AddressInfo).port}`
  guard.setOrigins(origin, "http://issuer.test/realms/nava")
  await guard.page.goto(`${origin}/admin`)
}

test("a body still open when the context closes turns the run red (a call the page made during the last check)", async ({ guard }) => {
  test.fail()
  guard.forbidValue(CANARY)
  await open(guard, (res) => {
    res.writeHead(200, { "content-type": "application/json", "content-length": "100000" })
    res.write(`{"salary":${CANARY},`)
  })
  // The close waits a little, so the answer's first bytes (the canary) always reach the page before it.
  const close = guard.context.close.bind(guard.context)
  guard.context.close = async () => {
    await new Promise((ok) => setTimeout(ok, 500))
    await close()
  }
  // The guard's last read of the page starts the call, so it lands after the wait for open calls.
  await guard.page.evaluate(() => {
    const text = document.body.innerText
    Object.defineProperty(document.body, "innerText", { get: () => (setTimeout(() => void window.fetch("/api/v1/groups").catch(() => {}), 15), text) })
  })
})

test("a body read before forbidValue was called turns the run red", async ({ guard }) => {
  test.fail()
  await open(guard, (res) => void res.writeHead(200, { "content-type": "application/json" }).end(`{"salary":${CANARY}}`))
  await guard.page.evaluate(async () => void (await (await window.fetch("/api/v1/groups")).text()))
  await guard.page.waitForTimeout(200)
  guard.forbidValue(CANARY)
})
