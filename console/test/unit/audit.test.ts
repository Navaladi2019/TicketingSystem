import { describe, expect, it } from "vitest"
import { checkRange, parseDay, rangeQuery } from "~/admin/audit"

describe("audit export range", () => {
  it("refuses a date that does not exist, in every engine alike", () => {
    expect(parseDay("2026-02-30")).toBeNull()
    expect(parseDay("2026-13-01")).toBeNull()
    expect(parseDay("2026-02-28")).not.toBeNull()
    expect(parseDay("2028-02-29")).not.toBeNull()
    expect(checkRange("2026-02-30", "2026-03-05")).toBe("missing")
    expect(checkRange("2026-03-01", "2026-04-31")).toBe("missing")
  })
  it("allows 31 days and refuses 32, across a month end", () => {
    expect(checkRange("2026-12-01", "2026-12-31")).toBeNull()
    expect(checkRange("2026-12-01", "2027-01-01")).toBe("tooLong")
    expect(checkRange("2026-11-01", "2026-12-01")).toBeNull()
    expect(checkRange("2026-11-01", "2026-12-02")).toBe("tooLong")
    expect(checkRange("2026-12-15", "2027-01-14")).toBeNull()
    expect(checkRange("2026-12-15", "2027-01-15")).toBe("tooLong")
  })
  it("refuses a `to` before `from`, and takes one day", () => {
    expect(checkRange("2026-12-02", "2026-12-01")).toBe("order")
    expect(checkRange("2026-12-01", "2026-12-01")).toBeNull()
  })
  it("sends `to` as the start of the next day", () => {
    expect(rangeQuery("2026-12-30", "2026-12-31")).toEqual({ from: "2026-12-30T00:00:00Z", to: "2027-01-01T00:00:00Z" })
  })
})
