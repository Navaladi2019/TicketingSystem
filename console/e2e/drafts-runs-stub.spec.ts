// TICK-1947 (S89): the Workflows card's sample page and the run page of the drafts build under the console's real CSP,
// in three engines. The guard fails the test on any CSP violation or page error.
import { fileURLToPath } from "node:url"

import { expect, test } from "./guards/fixture.ts"
import { startStub, type Stub } from "./stub-server.ts"

const dist = fileURLToPath(new URL("../dist-drafts", import.meta.url))
/** Set to a folder to keep a picture of each screen, for the review. */
const shots = process.env.NAVA_SHOTS

let stub: Stub | undefined
test.afterEach(() => void stub?.server.close())

test("the card states, a run, the stop dialog and a phone-wide failed run", async ({ guard, browserName }) => {
  // An axe run on each of a dozen screens.
  test.setTimeout(240_000)
  const { page } = guard
  stub = await startStub({ dist, me: { group_paths: [{ id: "g0", path: "admins" }] } })
  guard.setOrigins(stub.url, `${stub.url}/realms/nava`)

  // No axe in Firefox: its page crashed inside or just after an axe run here, at a different screen as runs were removed.
  // The journey itself runs under the guard there, and each state has its own axe run in the component tests.
  const see = async (name: string) => {
    if (browserName !== "firefox") await guard.a11y(page, name)
    if (shots && browserName === "chromium") await page.screenshot({ path: `${shots}/${name.replaceAll(" ", "-")}.png`, fullPage: true })
  }
  // From the sample page's links, so the console signs in once.
  const open = async (id: string) => {
    await page.getByRole("link", { name: id, exact: true }).click()
    await expect(page.getByRole("heading", { level: 1, name: /incident|approval/ })).toBeVisible({ timeout: 30_000 })
  }
  const back = async () => {
    await page.goBack()
    await expect(page.getByRole("heading", { name: "Workflows card: every state" })).toBeVisible()
  }

  await page.setViewportSize({ width: 1280, height: 1000 })
  await page.goto(stub.url + "/drafts/runs")
  await expect(page.getByText("Result not recorded", { exact: true })).toBeVisible({ timeout: 30_000 })
  await expect(page.getByText("We couldn't load the workflows.")).toBeVisible()
  // Every screen in Chromium; the journey only in Firefox and WebKit.
  const all = browserName === "chromium"
  if (all) await see("card states")

  for (const id of all ? ["waiting", "failed", "failed-hidden", "further-hidden", "earlier-missing", "stopped", "finished", "needs-attention", "on-hold"] : ["failed"]) {
    await open(id)
    await see(id)
    await back()
  }

  await open("waiting")
  await page.getByRole("button", { name: "Stop run" }).click()
  await expect(page.getByRole("button", { name: "Keep running" })).toBeFocused()
  await see("stop dialog")
  // With the page's clock held, the sample's answer does not arrive, so the sending state stays on screen.
  await page.clock.install()
  await page.clock.pauseAt(Date.now() + 60_000)
  await page.getByRole("dialog").getByRole("button", { name: "Stop run" }).click()
  const stopping = page.getByRole("dialog").getByRole("button", { name: "Stopping…" })
  await expect(stopping).toBeFocused()
  await expect(stopping).toHaveAttribute("aria-busy", "true")
  await expect(page.getByRole("button", { name: "Keep running" })).toBeDisabled()
  if (shots && browserName === "chromium") await page.screenshot({ path: `${shots}/stopping.png` })
  await page.clock.resume()
  await expect(page.getByText("Run stopped.")).toBeVisible()
  await see("run stopped")
  await back()

  await page.setViewportSize({ width: 390, height: 900 })
  await open("failed")
  await see("failed mobile")
  await back()
  await open("long-result")
  await see("long result mobile")
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
  // A 1280px window at 200% zoom is 640px wide: nothing scrolls sideways (AC 16).
  await page.setViewportSize({ width: 640, height: 500 })
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
})
