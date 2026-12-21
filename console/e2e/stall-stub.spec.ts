// TICK-1597: the guarded fixture's WebKit page-load retry (e2e/guards/stall.ts), in Chromium, Firefox and
// WebKit. A small server holds the HTML request of a page load without ever answering it, which is
// what WebKit 327297 looks like from the test: the request is sent and no response ever arrives.
// The wait is 2 s here instead of 15 s so the suite stays quick; the behaviour is the same.
import { createServer, type ServerResponse } from "node:http"
import { readFileSync } from "node:fs"
import type { AddressInfo } from "node:net"

import { expect, SPEC, test } from "./guards/fixture.ts"
import { checkHar, loadContractFile, type Har } from "./guards/har.ts"
import { retryStalledLoads, withoutAbandoned } from "./guards/stall.ts"

const STALL = 2_000
test.use({ stallMs: STALL })

interface PageServer {
  url: string
  /** How many times each path was asked for. */
  hits: (path: string) => number
  close: () => Promise<void>
}

/**
 * /held-first holds the first request and answers the next; /held-always never answers; /fail answers
 * 500; /slow answers at once with a script that takes twice the stall time, so its load event is late.
 */
async function pageServer(): Promise<PageServer> {
  const hits = new Map<string, number>()
  const held: ServerResponse[] = []
  const html = (res: ServerResponse, status: number, body: string) => void res.writeHead(status, { "content-type": "text/html" }).end(`<!doctype html><title>page</title>${body}`)
  const server = createServer((req, res) => {
    const path = new URL(req.url ?? "/", "http://x").pathname
    const n = (hits.get(path) ?? 0) + 1
    hits.set(path, n)
    if (path === "/assets/slow.js") return void setTimeout(() => res.writeHead(200, { "content-type": "text/javascript" }).end(""), STALL * 2)
    if (path === "/held-always" || (path === "/held-first" && n === 1)) return void held.push(res)
    if (path === "/fail") return html(res, 500, "<p>boom</p>")
    if (path === "/slow") return html(res, 200, '<script src="/assets/slow.js"></script><p>loaded</p>')
    if (path === "/held-first") return html(res, 200, "<p>loaded</p>")
    res.writeHead(404).end()
  })
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve))
  return {
    url: `http://127.0.0.1:${(server.address() as AddressInfo).port}`,
    hits: (path) => hits.get(path) ?? 0,
    close: async () => {
      for (const r of held) r.destroy()
      server.closeAllConnections()
      await new Promise<void>((resolve) => server.close(() => resolve()))
    },
  }
}

let srv: PageServer | undefined
test.afterEach(async () => void (await srv?.close()))

async function start(guard: { setOrigins(o: string, i: string): void }) {
  srv = await pageServer()
  guard.setOrigins(srv.url, `${srv.url}/realms/nava`)
  return srv
}

test("a page load whose HTML never answers is opened once more in WebKit, and nowhere else", async ({ guard, browserName }) => {
  const s = await start(guard)
  if (browserName === "webkit") {
    await guard.page.goto(`${s.url}/held-first?code=one-time-secret&state=x`)
    await expect(guard.page.getByText("loaded")).toBeVisible()
    expect(s.hits("/held-first")).toBe(2)
    expect(guard.stalls).toHaveLength(1)
    expect(guard.stalls[0]).toContain("a page load whose HTML never answers")
    expect(guard.stalls[0]).toContain("/held-first")
    expect(guard.stalls[0]).not.toContain("?")
    expect(guard.stalls[0]).not.toContain("one-time-secret")
  } else {
    // Chromium and Firefox: no retry, the load runs into its own timeout.
    await expect(guard.page.goto(`${s.url}/held-first`, { timeout: STALL * 3 })).rejects.toThrow(/Timeout/)
    expect(s.hits("/held-first")).toBe(1)
    expect(guard.stalls).toEqual([])
  }
})

test.describe("WebKit only", () => {
  test.skip(({ browserName }) => browserName !== "webkit", "the retry is WebKit only")

  test("a page load that stalls twice fails with a message that says so", async ({ guard }) => {
    const s = await start(guard)
    const started = Date.now()
    await expect(guard.page.goto(`${s.url}/held-always?code=x`)).rejects.toThrow(/stalled twice/)
    expect(Date.now() - started).toBeLessThan(STALL * 2 + 5_000)
    expect(s.hits("/held-always")).toBe(2)
    expect(guard.stalls).toHaveLength(1)
  })

  test("a 500 and a slow page whose HTML arrived are not retried", async ({ guard }) => {
    const s = await start(guard)
    expect((await guard.page.goto(`${s.url}/fail`))?.status()).toBe(500)
    expect(s.hits("/fail")).toBe(1)
    const started = Date.now()
    await guard.page.goto(`${s.url}/slow`)
    expect(Date.now() - started).toBeGreaterThan(STALL) // the load event really waited past the stall time
    expect(s.hits("/slow")).toBe(1)
    expect(guard.stalls).toEqual([])
  })

  // Not through the guard: a refused port is another origin, which CI-C1 rightly refuses.
  test("a refused connection is not retried", async ({ page }) => {
    const gone = await pageServer()
    await gone.close()
    const lines: string[] = []
    retryStalledLoads(page, { stallMs: STALL, test: "refused", log: (l) => void lines.push(l), abandoned: [] })
    const err = await page.goto(`${gone.url}/held-first`).catch((e: Error) => e)
    expect(err).toBeInstanceOf(Error)
    expect(String(err)).not.toMatch(/stalled/)
    expect(lines).toEqual([])
  })

  test("the HAR check skips only the abandoned request: a retried load passes it, an off-contract call still fails it", async ({ browser }, info) => {
    srv = await pageServer()
    const harPath = info.outputPath("stall.har")
    const context = await browser.newContext({ recordHar: { path: harPath, content: "omit" } })
    const page = await context.newPage()
    const navigations = new Set<string>()
    context.on("request", (r) => void (r.isNavigationRequest() && navigations.add(r.url())))
    const abandoned: string[] = []
    retryStalledLoads(page, { stallMs: STALL, test: "har", log: () => {}, abandoned })
    const url = `${srv.url}/held-first`
    await page.goto(url)
    await page.evaluate(async () => {
      /* eslint-disable-next-line no-restricted-globals -- the raw fetch CI-C1 exists to catch */
      await fetch("/internal/debug").catch(() => {})
    })
    await context.close()
    const har = JSON.parse(readFileSync(harPath, "utf8")) as Har
    expect(abandoned).toEqual([url])

    const pages = (h: Har) => h.log.entries.filter((e) => e.request.url === url)
    const kept = withoutAbandoned(har, abandoned)
    expect(pages(har)).toHaveLength(2) // the abandoned request is in the HAR
    expect(pages(kept)).toHaveLength(1) // only it is skipped; the answered retry is still checked
    expect(kept.log.entries).toHaveLength(har.log.entries.length - 1)

    const problems = checkHar(kept, loadContractFile(SPEC), { consoleOrigin: srv.url, issuer: `${srv.url}/realms/nava`, navigations })
    expect(problems).toHaveLength(1)
    expect(problems[0]).toContain("/internal/debug")
  })
})
