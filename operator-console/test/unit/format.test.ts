import { describe, expect, it } from "vitest"

import { actorHasId, confirmTarget, formatAge, formatUtc, nameOrNull, parseDomains, REFERENCE_PATTERN, shortId } from "~/lib/format"

describe("format", () => {
  it("shows UTC times as the design does", () => {
    expect(formatUtc("2026-12-20T14:10:33Z")).toBe("2026-12-20 14:10")
    expect(formatUtc("2026-12-20T14:10:33+02:00")).toBe("2026-12-20 12:10")
  })
  it("formats the age of a provisioning row", () => {
    const base = Date.parse("2026-12-20T12:05:00Z")
    expect(formatAge("2026-12-20T12:05:00Z", base + (2 * 60 + 5) * 60_000)).toBe("2h 05m")
    expect(formatAge("2026-12-20T12:05:00Z", base + 12 * 60_000)).toBe("12m")
    expect(formatAge("2026-12-20T12:05:00Z", base + (50 * 60) * 60_000)).toBe("2d 2h")
  })
  it("shortens an id", () => {
    expect(shortId("9f4a8c12-4b3e-4c9a-91d2-7a08b1c4e301")).toBe("9f4a8c12…e301")
  })
  it("asks for the first domain, or the id when there is none", () => {
    expect(confirmTarget({ id: "i", domains: ["a.example", "b.example"] })).toBe("a.example")
    expect(confirmTarget({ id: "i", domains: [] })).toBe("i")
  })
  it("treats a blank name as no name and keeps markup as it is", () => {
    expect(nameOrNull(null)).toBeNull()
    expect(nameOrNull("  ")).toBeNull()
    expect(nameOrNull("<img src=x onerror=alert(1)>")).toBe("<img src=x onerror=alert(1)>")
  })
  it("tells an operator actor from the onboarding one", () => {
    expect(actorHasId("operator:op-1")).toBe(true)
    expect(actorHasId("onboarding")).toBe(false)
  })
  it("checks a reference like the API does", () => {
    expect(REFERENCE_PATTERN.test("FIN-2040")).toBe(true)
    expect(REFERENCE_PATTERN.test("bad ref")).toBe(false)
    expect(REFERENCE_PATTERN.test("x".repeat(65))).toBe(false)
  })
  it("parses domains from one box", () => {
    expect(parseDomains("Acme.example, acme-ops.example  acme.example\nx.example")).toEqual(["acme.example", "acme-ops.example", "x.example"])
  })
})
