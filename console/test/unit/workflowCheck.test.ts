// The sample data's draft:check answers each code of TICK-1883.
import { describe, expect, it } from "vitest"

import { checkBody } from "../component/workflows-fake/mockCheck"
import { STEP_TYPES } from "../component/workflows-fake/stepTypes"
import { problemText } from "~/admin/workflows/check"
import type { RecordType } from "~/admin/workflows/client"
import { FORMAT, type Step, type WorkflowBody } from "~/admin/workflows/model"
import { createTranslator } from "~/i18n/i18n"

const type: RecordType = { key: "incident", label: "Incident", fields: [{ key: "priority", label: "Priority", kind: "number" }] }
const body = (...steps: Step[]): WorkflowBody => ({ format: FORMAT, trigger: { on: "record.created", entity: "incident" }, start: steps[0]?.key ?? "", steps })
const end: Step = { key: "z", type: "end" }
const timer = (key: string, next: string, duration = "P1D"): Step => ({ key, type: "timer", duration, next })
const codes = (b: WorkflowBody, t: RecordType | undefined = type) => checkBody(b, t).map((p) => [p.step, p.code])

describe("sample check", () => {
  it("finds nothing in a whole workflow", () => expect(codes(body(timer("a", "z"), end))).toEqual([]))

  it.each([
    ["loop", body(timer("a", "b"), timer("b", "a")), ["b", "loop"]],
    ["unreachable", body(timer("a", "z"), end, timer("c", "z")), ["c", "unreachable"]],
    ["missing_target", body(timer("a", "gone")), ["a", "missing_target"]],
    ["duration_out_of_range", body(timer("a", "z", "PT0S"), end), ["a", "duration_out_of_range"]],
    ["duplicate_key", body(timer("a", "z"), end, end), ["z", "duplicate_key"]],
    ["required", body({ key: "a", type: "wait_signal", timeout: "P1D", next: "z", on_timeout: "z" }, end), ["a", "required"]],
    ["unknown_field", body({ key: "a", type: "update_record", set: { site: "x" }, next: "z" }, end), ["a", "unknown_field"]],
    ["invalid", body({ key: "a", type: "update_record", set: { priority: "high" }, next: "z" }, end), ["a", "invalid"]],
  ])("reports %s", (_, b, expected) => expect(codes(b)).toContainEqual(expected))

  it("reports a record type that is gone, with no step", () => expect(checkBody(body(end), undefined)[0]).toMatchObject({ step: null, code: "unknown_entity" }))
})

describe("problem sentences", () => {
  it("names the field of a blank set value", () => {
    const b = body({ key: "a", type: "update_record", set: { priority: "" }, next: "z" }, end)
    const problem = { step: "a", pointer: "/steps/a/set/priority", code: "required" }
    expect(problemText(createTranslator("en"), b, {}, STEP_TYPES, problem, type.fields)).toBe('Fill in "Priority".')
  })
})
