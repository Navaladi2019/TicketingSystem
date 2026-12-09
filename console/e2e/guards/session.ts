// CI-C4 (ADR-013 D3, PLAN-014 P14-06): logout and tenant switch leave nothing of the old session.
import type { Page } from "@playwright/test"

/**
 * A second tab of the same browser after the first one signed out: it must show the signed-out
 * state and have no shell (so no token to call with). Returns the breaches; empty means it dropped
 * its token on the BroadcastChannel logout.
 */
export async function secondTabDropped(page: Page, timeout = 5_000): Promise<string[]> {
  try {
    await page.getByTestId("state-signed-out").waitFor({ state: "visible", timeout })
  } catch {
    return ["CI-C4: the second tab never showed the signed-out state after the first tab signed out"]
  }
  return (await page.getByTestId("account-menu").count()) > 0 ? ["CI-C4: the second tab still shows the signed-in shell"] : []
}

/** Presses Tab until `match` holds for the focused element; fails after `max` presses (keyboard-only journeys, CI-C7). */
export async function tabTo(page: Page, match: (el: { text: string; testid: string | null; role: string | null }) => boolean, max = 40): Promise<void> {
  for (let i = 0; i < max; i++) {
    await page.keyboard.press("Tab")
    const el = await page.evaluate(() => {
      const a = document.activeElement as HTMLElement | null
      return { text: a?.innerText?.trim() ?? "", testid: a?.getAttribute("data-testid") ?? null, role: a?.getAttribute("role") ?? null }
    })
    if (match(el)) return
  }
  throw new Error(`keyboard: no matching element within ${max} Tab presses`)
}

/** Presses ArrowDown in an open menu until the focused item reads `label`. */
export async function arrowTo(page: Page, label: string, max = 12): Promise<void> {
  for (let i = 0; i < max; i++) {
    const text = await page.evaluate(() => (document.activeElement as HTMLElement | null)?.innerText?.trim() ?? "")
    if (text === label) return
    await page.keyboard.press("ArrowDown")
  }
  throw new Error(`keyboard: menu item "${label}" never took focus`)
}
