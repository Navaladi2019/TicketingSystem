import "~/styles.css"
import { describe, expect, it } from "vitest"

// TICK-1621: rem sizes assume a 16px root; body text stays at the 14px design body size.
describe("root font size", () => {
  it("keeps the root at 16px so rem sizes match the design", () => {
    expect(getComputedStyle(document.documentElement).fontSize).toBe("16px")
  })

  it("keeps body text at 14px", () => {
    expect(getComputedStyle(document.body).fontSize).toBe("14px")
  })

  it("renders min-h-11 at 44px", () => {
    const el = document.createElement("button")
    el.className = "min-h-11"
    el.textContent = "x"
    document.body.append(el)
    expect(el.getBoundingClientRect().height).toBe(44)
    el.remove()
  })
})
