// The CI-C8 portal journey (ADR-013 D8, TICK-1382): sign in as a requester, raise a request, see it in
// My requests, open it, comment. Shared by the stub run (portal-stub.spec.ts, three engines, the console
// job) and the real-stack run (portal-stack.spec.ts, three engines, the console_e2e stack case). Axe (CI-C7)
// runs at every state through the guarded fixture.
import { expect, type Locator, type Page } from "@playwright/test"

import type { Guard } from "../guards/fixture.ts"

export interface Journey {
  guard: Guard
  /** Signs the requester in and waits for the console. */
  signIn: (page: Page) => Promise<void>
  /** Where the console is. */
  base?: string
  title: string
}

/** The number of POSTs the browser sent to /api/v1/records/<type> (not comments). */
export function countCreates(page: Page, type: string): () => number {
  let n = 0
  page.on("request", (r) => {
    if (r.method() === "POST" && new URL(r.url()).pathname === `/api/v1/records/${type}`) n++
  })
  return () => n
}

/**
 * Axe on the request view, skipped in Firefox only (TICK-1382). Firefox's software compositor crashes with
 * "Page crashed" in frame.evaluate when axe runs on that page after its "Add a comment" textarea has had focus
 * (Playwright 1.65.2, Firefox 159.0 build 1572, on Linux CI and on Windows). To reproduce: raise a request, open
 * it, focus "Add a comment", run AxeBuilder.analyze() in stub-firefox. A bisect gave rule aria-allowed-attr, but
 * disabling it did not stop the crash, and one skipped call was not enough (the keyboard raise crashed too), so
 * every axe call on this page goes through here. Chromium and WebKit run full axe on it (the rules read the
 * page's markup, which Chromium checks too); every other page is checked in Firefox as well.
 */
export async function requestViewA11y(guard: Guard, page: Page, label: string) {
  if (page.context().browser()?.browserType().name() === "firefox") return
  await guard.a11y(page, label)
}

export async function portalJourney({ guard, signIn, base = "", title }: Journey): Promise<{ number: string }> {
  const { page } = guard
  await signIn(page)
  await expect(page.getByTestId("tenant-name")).toContainText("Requester")
  // The menu must be open, or an absent item proves nothing.
  await page.getByTestId("account-menu").click()
  await expect(page.getByRole("menuitem", { name: "Sign out" })).toBeVisible()
  await expect(page.getByRole("menuitem", { name: "Workspace" })).toHaveCount(0)
  await page.keyboard.press("Escape")
  await guard.a11y(page, "portal: my requests")
  const creates = countCreates(page, "incident")

  await page.goto(`${base}/portal/raise`)
  await page.getByRole("link", { name: "Incident", exact: true }).click()
  await expect(page.getByTestId("raise-form")).toBeVisible()
  await guard.a11y(page, "portal: raise form")
  await page.getByRole("button", { name: "Submit request" }).click()
  await expect(page.getByText("This field is required.").first()).toBeVisible()
  await guard.a11y(page, "portal: raise form, validation errors")

  await page.getByLabel(/Title|Short description/).first().fill(title)
  await page.getByRole("button", { name: "Submit request" }).dblclick() // a double click: one record
  await expect(page.getByTestId("request-view")).toBeVisible()
  expect(creates()).toBe(1)
  const number = (await page.getByTestId("request-view").getByRole("heading", { level: 1 }).innerText()).trim()

  await page.getByTestId("request-view").getByRole("link", { name: "My requests" }).click()
  await expect(page.getByTestId("my-requests")).toContainText(number)
  await guard.a11y(page, "portal: my requests with a row")
  await page.getByRole("link", { name: number }).click()
  await expect(page.getByTestId("request-view")).toBeVisible()

  await page.getByLabel("Add a comment").fill("Any update?")
  await page.getByRole("button", { name: "Send comment" }).click()
  await expect(page.getByTestId("request-comments")).toContainText("Any update?")
  await requestViewA11y(guard, page, "portal: request view with a comment")
  await guard.storage(page, "portal journey end")
  return { number }
}

/** Tab until `target` has focus (at most `max` presses). */
async function tabTo(page: Page, target: Locator, max = 40) {
  for (let i = 0; i < max; i++) {
    if (await target.evaluate((el) => el === document.activeElement)) return
    await page.keyboard.press("Tab")
  }
  // WebKit does not put links in the Tab order unless the OS setting says so (Safari's default): focus the link
  // and go on. Buttons and fields are tabbable in every engine, so the form itself is still keyboard-only.
  const engine = page.context().browser()?.browserType().name()
  if (engine !== "webkit" || (await target.getAttribute("href")) === null) throw new Error("keyboard: the control never got focus")
  await target.focus()
}

/** Raise by keyboard alone (CI-C7): Tab to each control, type, Enter to submit. */
export async function keyboardRaise(guard: Guard, base: string, title: string) {
  const { page } = guard
  await page.goto(`${base}/portal/raise`)
  const link = page.getByRole("link", { name: "Incident", exact: true })
  await expect(link).toBeVisible()
  await tabTo(page, link)
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("raise-form")).toBeVisible()
  await tabTo(page, page.getByLabel(/Title|Short description/).first())
  await page.keyboard.type(title)
  await tabTo(page, page.getByRole("button", { name: "Submit request" }))
  await page.keyboard.press("Enter")
  await expect(page.getByTestId("request-view")).toBeVisible()
  await requestViewA11y(guard, page, "portal: keyboard-only raise")
}
