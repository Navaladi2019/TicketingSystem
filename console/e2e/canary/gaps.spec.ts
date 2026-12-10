// Security probes for the CI-C5 harness (TICK-1382 review). Each state must give at least one violation.
import { createServer } from "node:http"
import { fileURLToPath } from "node:url"
import { expect, test } from "@playwright/test"
import { startStub, type StubOptions } from "../stub-server.ts"
import { checkScreen, registeredScreens, seedCanary, type Canary } from "./harness.ts"
import "./screens.ts"
import { stubCanaryStack } from "./stub-stack.ts"

const distCanary = fileURLToPath(new URL("../../dist-canary", import.meta.url))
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
    const stub = await startStub({ dist: distCanary, api })
    await page.goto(stub.url + "/")
    await expect(page.getByTestId("account-menu")).toBeVisible()
    const sc = registeredScreens().find((x) => x.name === screen)!
    const v = await checkScreen(page, { ...sc, path: stub.url + (typeof sc.path === "function" ? sc.path(k) : sc.path) }, k)
    stub.server.close()
    expect(v.length).toBeGreaterThan(0)
  })
