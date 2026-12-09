import type { Page } from "@playwright/test"

/** The one infinite animation the console is allowed to run: the loading spinner (Tailwind `animate-spin`). */
export const SPINNER_ANIMATION = "spin"

/**
 * Resolves once nothing is moving: no running or pending animation, and no element still in its
 * starting or ending style, on three frames in a row. A popover that has just opened can show an
 * empty getAnimations() for a frame before its enter transition begins (seen in WebKit on a slow
 * runner); axe would then measure half-faded colours.
 *
 * `allow` names animations (CSS `animationName`) that never end and are ignored; any other animation
 * that is still running when the 300 frames are up is named in the error.
 */
export async function settled(page: Page, allow: readonly string[] = []) {
  await page.evaluate(async (allowed) => {
    const frame = () => new Promise<void>((resolve) => requestAnimationFrame(() => resolve()))
    const running = () =>
      document
        .getAnimations()
        .filter((a) => a.pending || a.playState === "running")
        .filter((a) => !(a instanceof CSSAnimation && allowed.includes(a.animationName)))
    const moving = () => running().length > 0 || document.querySelector("[data-starting-style], [data-ending-style]") !== null
    let still = 0
    for (let i = 0; i < 300 && still < 3; i++) {
      await frame()
      still = moving() ? 0 : still + 1
    }
    if (still < 3) {
      const names = running().map((a) => {
        const target = a.effect instanceof KeyframeEffect ? a.effect.target : null
        const where = target ? `${target.tagName.toLowerCase()}${target.id ? `#${target.id}` : ""}${typeof target.className === "string" && target.className ? `.${target.className.split(/\s+/)[0]}` : ""}` : "unknown target"
        return `${a instanceof CSSAnimation ? a.animationName : a.constructor.name} on ${where}`
      })
      throw new Error(`the page never stopped animating: ${names.join("; ") || "an element kept its starting or ending style"}`)
    }
  }, allow)
}
