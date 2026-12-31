import { describe, expect, it } from "vitest"

import { durationSeconds, getAt, isReadOnly, joinDuration, resultKey, setAt, splitDuration } from "~/admin/workflows/form"
import { literalNumber, plainText, readBody, writeBody } from "~/admin/workflows/model"
import { STEP_TYPES } from "../component/workflows-fake/stepTypes"

const type = (name: string) => STEP_TYPES.find((t) => t.type === name)!

describe("step form helpers", () => {
  it("reads and writes by JSON pointer, removing on undefined", () => {
    const step = { cases: [{ field: "/a", value: 1 }] }
    expect(getAt(step, "/cases/0/field")).toBe("/a")
    expect(setAt(step, "/cases/0/value", undefined)).toEqual({ cases: [{ field: "/a" }] })
    expect(step.cases[0]!.value).toBe(1)
  })

  it.each([
    ["PT1S", "1", "seconds"],
    ["PT5M", "5", "minutes"],
    ["PT36H", "36", "hours"],
    ["P1DT12H", "36", "hours"],
    ["P30D", "30", "days"],
  ])("shows %s as %s %s", (iso, amount, unit) => {
    expect(splitDuration(iso)).toEqual({ amount, unit })
    expect(durationSeconds(joinDuration(amount, unit as "days"))).toBe(durationSeconds(iso))
  })

  it("has no length for text that is not a duration", () => {
    for (const text of ["P", "PT", "P1Y", "two days", undefined]) expect(durationSeconds(text)).toBeNull()
  })

  it("gives one label one result key, and another label another", () => {
    expect(resultKey("Approved", {})).toBe("approved")
    expect(resultKey("Approved", { approved: "Approved" })).toBe("approved")
    expect(resultKey("approved!", { approved: "Approved" })).toBe("approved_2")
    expect(resultKey("承認", {})).toBe("result")
  })

  it("keeps a typed long number a number", () => {
    const body = readBody('{"format":"nava.workflow/v1","trigger":{},"start":"","steps":[]}')
    const held = literalNumber("9007199254740993")
    expect(plainText(held)).toBe("9007199254740993")
    expect(writeBody({ ...body, x: held })).toContain('"x":9007199254740993')
    expect(literalNumber("2")).toBe(2)
    expect(literalNumber("-")).toBe("-")
  })

  it("shows a policy test, an unknown control and an unknown type read-only", () => {
    expect(isReadOnly({ policy: {} }, type("condition"))).toBe(true)
    expect(isReadOnly({ field: "/a" }, type("condition"))).toBe(false)
    expect(isReadOnly({}, { ...type("end"), form: [{ control: "slider", path: "/x", label: "X" }] })).toBe(true)
    expect(isReadOnly({}, undefined)).toBe(true)
  })
})
