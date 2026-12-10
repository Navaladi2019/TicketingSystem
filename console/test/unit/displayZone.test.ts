import { describe, expect, it } from "vitest"

import { isValidZone } from "~/i18n/time"

describe("isValidZone", () => {
  it("accepts IANA names and refuses the rest", () => {
    expect(isValidZone("Europe/Berlin")).toBe(true)
    expect(isValidZone("Mars/Olympus")).toBe(false)
    expect(isValidZone("")).toBe(false)
  })
})
