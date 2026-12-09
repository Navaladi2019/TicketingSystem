// Guards the guard: settled() ignores only the spinner, and names anything else that never stops.
import { expect, test } from "@playwright/test"

import { settled, SPINNER_ANIMATION } from "./settled.ts"

const page = (name: string) => `<style>@keyframes ${name} { to { transform: rotate(1turn) } }
#mover { width: 10px; height: 10px; animation: ${name} 1s linear infinite }</style><div id="mover" class="mover"></div>`

test("settled() ignores the allowed spinner animation", async ({ page: p }) => {
  await p.setContent(page(SPINNER_ANIMATION))
  await settled(p, [SPINNER_ANIMATION])
})

test("settled() throws on an unexpected infinite animation and names it", async ({ page: p }) => {
  await p.setContent(page("wobble"))
  await expect(settled(p, [SPINNER_ANIMATION])).rejects.toThrow(/never stopped animating: wobble on div#mover/)
})

test("settled() without an allow-list throws on the spinner too", async ({ page: p }) => {
  await p.setContent(page(SPINNER_ANIMATION))
  await expect(settled(p)).rejects.toThrow(/spin on div#mover/)
})
