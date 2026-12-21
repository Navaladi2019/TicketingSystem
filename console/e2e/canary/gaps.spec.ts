// Security probes for the CI-C5 harness (TICK-1382 review). Each state must give at least one violation.
import { createServer } from "node:http"
import { gzipSync } from "node:zlib"
import { fileURLToPath } from "node:url"
import { expect, test, type Page } from "@playwright/test"
import { startStub, type StubOptions } from "../stub-server.ts"
import { checkScreen, isIdpRequest, issuerOrigin, registeredScreens, seedCanary, unreadRequest, type Canary } from "./harness.ts"
import "./screens.ts"
import { stubCanaryStack } from "./stub-stack.ts"

const dist = fileURLToPath(new URL("../../dist", import.meta.url))
const c: Canary = { type: "canary", recordId: "r1", maskedKey: "secret", visibleKey: "visible", masked: "CANARY-M-11111111-2222", visible: "CANARY-V-1" }
async function raw(kind: "direct" | "redirect" | "reset") {
  let n = 0
  const s = createServer((req, res) => {
    const leak = () => { res.writeHead(200, { "content-type": "application/json" }); res.end(JSON.stringify({ data: { secret: c.masked } })) }
    if (req.url === "/leak") return leak()
    if (req.url!.startsWith("/api/v1/records/")) {
      if (kind === "redirect") { res.writeHead(307, { location: "/leak" }); return void res.end() }
      if (kind === "reset" && n++ === 0) return void req.socket.destroy()
      return leak()
    }
    res.writeHead(200, { "content-type": "text/html" })
    res.end(`<p>${c.visible}</p><p id=d></p><script>fetch("/api/v1/records/canary/r1").then(r=>r.json()).then(j=>{d.textContent="len"+j.data.secret.length}).catch(e=>d.textContent="len-err"+e)</script>`)
  })
  await new Promise<void>((r) => s.listen(0, "127.0.0.1", r))
  return { s, url: `http://127.0.0.1:${(s.address() as { port: number }).port}` }
}
// TICK-1472 (left over from S49): only the Keycloak origin's realm paths skip the route handler.
test("a console page under /realms/ is not taken for the identity provider", () => {
  const idp = issuerOrigin('{"issuer":"http://localhost:18081/realms/nava"}')
  expect(isIdpRequest("http://localhost:18081/realms/nava/protocol/openid-connect/auth", idp)).toBe(true)
  expect(isIdpRequest("http://localhost:18080/realms/nava/anything", idp)).toBe(false)
  expect(isIdpRequest("http://localhost:18081/resources/x.js", idp)).toBe(false)
  expect(isIdpRequest("http://localhost:18081/realms/nava", undefined)).toBe(false)
  expect(issuerOrigin("not json")).toBeUndefined()
})

for (const kind of ["direct", "redirect", "reset"] as const)
  test(`leak: ${kind}`, async ({ page }) => {
    const { s, url } = await raw(kind)
    const v = await checkScreen(page, { name: kind, path: url + "/", steps: async (p) => { await expect(p.locator("#d")).toContainText("len") } }, c)
    s.close()
    expect(v.length).toBeGreaterThan(0)
  })

const boom = { status: 500, body: { type: "urn:nava:problem:internal", title: "internal", status: 500, code: "internal", detail: "" } }
for (const [screen, part] of [["portal: request view (S47)", "/history"], ["portal: request view (S47)", "/comments"]] as const)
  test(`failed ${part} on ${screen}`, async ({ page }) => {
    const stack = stubCanaryStack("masked")
    const k = await seedCanary(stack)
    const api: NonNullable<StubOptions["api"]> = (p, q, r) => (p.endsWith(part) ? boom : stack.api(p, q, r))
    const stub = await startStub({ dist, api })
    await page.goto(stub.url + "/")
    await expect(page.getByTestId("account-menu")).toBeVisible()
    const sc = registeredScreens().find((x) => x.name === screen)!
    const v = await checkScreen(page, { ...sc, path: stub.url + (typeof sc.path === "function" ? sc.path(k) : sc.path) }, k)
    stub.server.close()
    expect(v.length).toBeGreaterThan(0)
  })

// TICK-1429: what the console sends is checked too. The raise form is submitted through the SDK with the value in its
// title; the answer does not repeat it, so only the request body carries it. The control sends the same without it.
for (const leak of [false, true])
  test(`sent: the raise form ${leak ? "with CANARY-M in its title is caught in the request body" : "without it stays green"}`, async ({ page }) => {
    const stack = stubCanaryStack("masked")
    const k = await seedCanary(stack)
    const sent: string[] = []
    const stub = await startStub({ dist, api: (p, q, r) => (r.method === "POST" && sent.push(JSON.stringify(r.body)), stack.api(p, q, r)) })
    await page.goto(stub.url + "/")
    await expect(page.getByTestId("account-menu")).toBeVisible()
    const steps = async (p: Page) => {
      await p.getByLabel("Title").fill(leak ? k.masked : "canary request")
      await p.getByLabel(k.visible).fill(k.visible)
      await p.getByRole("button", { name: "Submit request" }).click()
      await expect(p.getByTestId("request-view")).toBeVisible()
    }
    const v = await checkScreen(page, { name: "sent", path: `${stub.url}/portal/raise/${k.type}`, steps }, k)
    stub.server.close()
    expect(sent.join().includes(k.masked)).toBe(leak) // the stub got it: the setup did what it says
    if (leak) expect(v).toEqual([expect.stringContaining("CANARY-M in a request: POST")])
    else expect(v).toEqual([])
  })

test("sent: a write whose body cannot be read is a violation", async ({ page }) => {
  expect(unreadRequest({ method: "GET", body: null })).toBe(false)
  expect(unreadRequest({ method: "POST", body: "" })).toBe(false)
  const { s, url } = await raw("direct")
  // eslint-disable-next-line no-restricted-globals -- the call the harness has to refuse
  const steps = (p: Page) => p.evaluate(async () => void (await fetch("/api/v1/other", { method: "POST" })))
  const v = await checkScreen(page, { name: "sent", path: url + "/", steps }, c)
  s.close()
  expect(v).toContainEqual(expect.stringMatching(/request body of POST \S+\/api\/v1\/other unreadable/))
})

// TICK-1389 (TICK-1382 review): a download the walk cannot read is a violation, never dropped. Each kind is served
// by a raw server behind a link the steps click: a file cut off mid-transfer, a binary file, and a gzip that hides
// CANARY-M (caught after it is unpacked).
async function file(kind: "cut" | "binary" | "gzip") {
  const s = createServer((req, res) => {
    if (req.url === "/file") {
      res.writeHead(200, { "content-type": "application/octet-stream", "content-disposition": "attachment; filename=export.bin", ...(kind === "cut" ? { "content-length": "100000" } : {}) })
      if (kind === "cut") {
        res.write("x".repeat(1000))
        return void setTimeout(() => req.socket.destroy(), 100)
      }
      return void res.end(kind === "binary" ? Buffer.from([0xff, 0xfe, 0x00, 0xd8, 0x00, 0x81]) : gzipSync(Buffer.from(`{"secret":"${c.masked}"}`)))
    }
    res.writeHead(200, { "content-type": "text/html" })
    res.end(`<p>${c.visible}</p><a id=f href="/file" download>file</a>`)
  })
  await new Promise<void>((r) => s.listen(0, "127.0.0.1", r))
  return { s, url: `http://127.0.0.1:${(s.address() as { port: number }).port}` }
}
for (const [kind, want] of [["cut", /download export\.bin unread \(not read/], ["binary", /download export\.bin unread \(binary/], ["gzip", /CANARY-M in the download export\.bin/]] as const)
  test(`download: ${kind}`, async ({ page }) => {
    const { s, url } = await file(kind)
    const v = await checkScreen(page, { name: kind, path: url + "/", steps: async (p) => { const d = p.waitForEvent("download"); await p.locator("#f").click(); await d } }, c)
    s.close()
    expect(v.some((x) => want.test(x)), v.join("\n")).toBe(true)
  })
