// ADR-010-E5 E5-1 (TICK-1561): a defaulted top-level field is sent only when the user changed it.
import { describe, expect, it } from "vitest"

import { dataToSend, defaultsOf, fieldsOf } from "~/shared/raise/SchemaForm"

const schema = {
  type: "object",
  required: ["flag"],
  properties: {
    n: { type: "integer", title: "N", default: 3 },
    s: { type: "string", title: "S", default: "new" },
    flag: { type: "boolean", title: "Flag" },
    due: { type: "string", format: "date-time", title: "Due", default: "2026-12-01T13:00:00.000Z" },
    plain: { type: "string", title: "Plain" },
  },
}
const fields = fieldsOf(schema, 0)

describe("dataToSend", () => {
  it("leaves out untouched defaults and still sends a checkbox with no default as false", () => {
    const seed = defaultsOf(fields, "UTC")
    expect(dataToSend(fields, seed, seed, "UTC")).toEqual({ flag: false })
  })

  it("compares the number control's text with the seed, so typed 2 then 3 sends nothing", () => {
    const seed = defaultsOf(fields, "UTC")
    expect(dataToSend(fields, { ...seed, n: "2" }, seed, "UTC")).toMatchObject({ n: 2 })
    expect(dataToSend(fields, { ...seed, n: "3" }, seed, "UTC")).not.toHaveProperty("n")
  })

  it("sends a changed default and fields with no default exactly as before", () => {
    const seed = defaultsOf(fields, "UTC")
    expect(dataToSend(fields, { ...seed, s: "open", plain: "x" }, seed, "UTC")).toEqual({ s: "open", plain: "x", flag: false })
  })

  it("compares a date-time as the zoned text seeded once, so a zone changed after mount sends no key", () => {
    const seed = defaultsOf(fields, "UTC")
    expect(dataToSend(fields, seed, seed, "Europe/Berlin")).not.toHaveProperty("due")
    expect(dataToSend(fields, { ...seed, due: "2026-12-01T15:00" }, seed, "UTC")).toHaveProperty("due")
  })
})
