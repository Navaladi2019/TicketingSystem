// TICK-1453: sign-in on the Vite dev server (npm run dev), which runs React.StrictMode's double effects.
// The built console never double-runs effects, so the stub specs missed that the second session.start()
// spent no code, redirected again and looped forever. The dev server proxies /console/config.json and
// /api to the stub through NAVA_DEV_TARGET, the same two proxy entries that point at nava-core.
import { fileURLToPath } from "node:url"
import { expect, test } from "@playwright/test"
import { createServer, type ViteDevServer } from "vite"

import { startStub, type Stub } from "./stub-server.ts"

let stub: Stub | undefined
let vite: ViteDevServer | undefined
test.afterEach(async () => {
  stub?.server.close()
  await vite?.close()
})

test("sign-in completes on the dev server with StrictMode on, and a reload keeps it", async ({ page }) => {
  stub = await startStub({ dist: "." })
  process.env.NAVA_DEV_TARGET = stub.url
  vite = await createServer({ configFile: fileURLToPath(new URL("../vite.config.ts", import.meta.url)), server: { host: "127.0.0.1", port: 0 }, logLevel: "error" })
  await vite.listen()
  const url = vite.resolvedUrls!.local[0]!

  await page.goto(url)
  await expect(page.getByTestId("account-menu")).toBeVisible({ timeout: 20_000 })
  expect(stub.stats.authorizes).toBe(1) // one redirect, not a loop
  expect(page.url()).not.toMatch(/code=|state=/)

  await page.reload()
  await expect(page.getByTestId("account-menu")).toBeVisible({ timeout: 20_000 })
  expect(stub.stats.authorizes).toBe(2)
})
