// TICK-1659: WebKit sometimes never finishes context.close(). The guarded fixture must fail the test within
// 15 to 20 s of the call and say what hung; a normal close must still write the HAR that CI-C1 reads.
// The inner tests (guards/close-inner.ts) really fail, so they run in a Playwright of their own.
import { spawn } from "node:child_process"
import { readFileSync } from "node:fs"
import { createRequire } from "node:module"
import { fileURLToPath } from "node:url"
import { expect, test } from "@playwright/test"

import type { Har } from "./guards/har.ts"

interface Result {
  status: string
  startTime: string
  duration: number
  errors: { message?: string }[]
  stdout: { text?: string }[]
  attachments: { name: string; path?: string }[]
}
interface Report {
  suites: { specs: { title: string; tests: { results: Result[] }[] }[] }[]
}

async function innerRun(outputDir: string): Promise<Map<string, Result>> {
  const cli = createRequire(import.meta.url).resolve("@playwright/test/cli")
  const config = fileURLToPath(new URL("./guards/close-inner.config.ts", import.meta.url))
  const env = { ...process.env }
  delete env.PLAYWRIGHT_JSON_OUTPUT_NAME // the report is read from stdout
  const child = spawn(process.execPath, [cli, "test", "--config", config, "--output", outputDir], { env, stdio: ["ignore", "pipe", "inherit"] })
  let out = ""
  child.stdout.setEncoding("utf8").on("data", (d: string) => void (out += d))
  await new Promise<void>((resolve, reject) => child.on("error", reject).on("close", () => resolve()))
  const report = JSON.parse(out) as Report
  return new Map(report.suites.flatMap((s) => s.specs).map((s) => [s.title, s.tests[0]!.results[0]!]))
}

test("a context that never closes fails its test in 15 to 20 s and says so; a normal close still feeds CI-C1", async ({}, info) => {
  test.setTimeout(180_000)
  const results = await innerRun(info.outputPath("inner"))
  const get = (title: string) => results.get(title)!
  const errors = (title: string) => get(title).errors.map((e) => e.message ?? "").join("\n")

  await test.step("the hang", () => {
    const hung = get("close never finishes")
    expect(hung.status).not.toBe("passed")
    expect(errors("close never finishes")).toContain("the browser didn't close")
    expect(errors("close never finishes")).toContain("test: close-inner.ts › close never finishes")
    expect(errors("close never finishes")).toContain("CI-C1's check of the network recording (HAR) didn't run")
    const started = Number(/close-started=(\d+)/.exec(hung.stdout.map((s) => s.text ?? "").join(""))![1])
    const took = Date.parse(hung.startTime) + hung.duration - started
    expect(took).toBeGreaterThanOrEqual(14_900) // timer and clock rounding
    expect(took).toBeLessThan(20_000)
  })

  await test.step("a breach found before the hang is not lost", () => {
    expect(errors("close never finishes after a breach")).toContain("the browser didn't close")
    expect(errors("close never finishes after a breach")).toContain("CSP violation: script-src http://evil.test/x.js")
  })

  await test.step("a normal close", () => {
    expect(errors("normal close")).toBe("")
    expect(get("normal close").status).toBe("passed")
    const har = JSON.parse(readFileSync(get("normal close").attachments.find((a) => a.name === "har")!.path!, "utf8")) as Har
    expect(har.log.entries.map((e) => e.request.url)).toContain("http://console.test/")
    expect(get("normal close, forbidden text in a network call").status).toBe("failed")
    expect(errors("normal close, forbidden text in a network call")).toMatch(/CI-C1: .*\/api\/v1\/me.*carries "Acme Corp"/)
  })
})
