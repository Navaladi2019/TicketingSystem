// TICK-1429 security re-review: where guard.forbidValue could miss the value. Each test serves the canary, so each must turn red.
/* eslint-disable no-restricted-properties -- raw fetch calls: these tests make the responses the guard has to catch */
import { createServer, type Server, type ServerResponse } from "node:http"
import type { AddressInfo } from "node:net"

import { test, type Guard } from "./guards/fixture.ts"

const CANARY = "424242"

/** A broken setup must not count as the expected red. `test.fail(false)` does not undo `test.fail()`; this does. */
const notExpectedRed = () => void (test.info().expectedStatus = "passed")

/** Opens a page on a real server whose /api/v1/groups is answered by `api` (a routed answer is never cut or late). */
async function open(guard: Guard, api: (res: ServerResponse) => void, { beforeClose, forbid = true }: { beforeClose?: () => Promise<void>; forbid?: boolean } = {}) {
  const server: Server = createServer((req, res) => {
    if (req.url?.startsWith("/api/")) return api(res)
    res.writeHead(200, { "content-type": "text/html" })
    res.end("<!doctype html><title>x</title><p>ok</p>")
  })
  await new Promise<void>((ok) => server.listen(0, "127.0.0.1", ok))
  const origin = `http://127.0.0.1:${(server.address() as AddressInfo).port}`
  guard.setOrigins(origin, "http://issuer.test/realms/nava")
  if (forbid) guard.forbidValue(CANARY)
  // The server stops after the guard closed the context. An afterEach runs before that, and cuts the answers the guard still waits for.
  const close = guard.context.close.bind(guard.context)
  guard.context.close = async () => {
    await beforeClose?.()
    await close()
    server.closeAllConnections()
    server.close()
  }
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
    notExpectedRed()
    throw new Error("setup: the page never saw the canary")
  }
  await guard.page.waitForTimeout(500)
})

test("a response that arrives after the last check turns the run red", async ({ guard }) => {
  test.fail()
  await open(guard, (res) => void setTimeout(() => res.writeHead(200, { "content-type": "application/json" }).end(`{"salary":${CANARY}}`), 500))
  await guard.page.evaluate(() => void window.fetch("/api/v1/groups").catch(() => {}))
})

test("a body still open when the context closes turns the run red (the page has the value)", async ({ guard }) => {
  test.fail()
  let got = ""
  await guard.context.exposeBinding("__got", (_source, text: string) => void (got += text))
  await open(
    guard,
    (res) => {
      res.writeHead(200, { "content-type": "application/json", "content-length": "100000" })
      res.write(`{"salary":${CANARY},`)
    },
    {
      beforeClose: async () => {
        for (let i = 0; i < 100 && !got.includes(CANARY); i++) await new Promise((ok) => setTimeout(ok, 50))
        if (!got.includes(CANARY)) notExpectedRed()
      },
    },
  )
  // The guard's last read of the page starts the call, so it comes after the wait for open calls.
  await guard.page.evaluate(() => {
    const text = document.body.innerText
    const call = async () => {
      const r = await window.fetch("/api/v1/groups")
      const { value } = await r.body!.getReader().read()
      ;(window as unknown as { __got: (t: string) => void }).__got(new TextDecoder().decode(value))
    }
    Object.defineProperty(document.body, "innerText", { get: () => (setTimeout(() => void call().catch(() => {}), 15), text) })
  })
})

test("a body read before forbidValue was called turns the run red", async ({ guard }) => {
  test.fail()
  await open(guard, (res) => void res.writeHead(200, { "content-type": "application/json" }).end(`{"salary":${CANARY}}`), { forbid: false })
  const got = await guard.page.evaluate(async () => (await window.fetch("/api/v1/groups")).text())
  if (!got.includes(CANARY)) {
    notExpectedRed()
    throw new Error("setup: the page never saw the canary")
  }
  await guard.page.waitForTimeout(200)
  guard.forbidValue(CANARY)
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
