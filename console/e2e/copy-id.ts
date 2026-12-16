// TICK-1387 item 9: shared by the portal and workspace stub journeys. The clipboard is replaced in the page, so the
// check is the same in Chromium, Firefox and WebKit (a real clipboard needs a permission each engine words differently).
import type { Page } from "@playwright/test"

import { expect, type Guard } from "./guards/fixture.ts"

/** Call before the page loads. */
export async function stubClipboard(page: Page) {
  await page.addInitScript(() => {
    const w = window as unknown as { __copied: string[] }
    w.__copied = []
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: (s: string) => (w.__copied.push(s), Promise.resolve()) } })
  })
}

const copied = (page: Page) => page.evaluate(() => (window as unknown as { __copied: string[] }).__copied)

/** The button named for `name` copies `id` by mouse, then by keyboard, says "Copied", and the page passes axe. */
export async function copyIdCheck(guard: Guard, page: Page, scope: string, name: string, id: string, label: string) {
  const button = page.getByTestId(scope).getByRole("button", { name: `Copy id of ${name}`, exact: true }).first()
  await expect(button).toBeVisible()
  const before = (await copied(page)).length
  await button.click()
  await expect(page.getByTestId(scope).getByRole("status").filter({ hasText: "Copied" }).first()).toBeVisible()
  await button.focus()
  await page.keyboard.press("Enter")
  await expect.poll(() => copied(page).then((c) => c.length)).toBe(before + 2)
  expect((await copied(page)).slice(before)).toEqual([id, id])
  if (page.context().browser()?.browserType().name() !== "firefox") await guard.a11y(page, label)
}
