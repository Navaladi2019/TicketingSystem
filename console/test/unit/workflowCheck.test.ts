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
    ["invalid", body({ key: "a", type: "update_record", set: {}, next: "z" }, end), ["a", "invalid"]],
  ])("reports %s", (_, b, expected) => expect(codes(b)).toContainEqual(expected))

  it("reports a record type that is gone, with no step", () => expect(checkBody(body(end), undefined)[0]).toMatchObject({ step: null, code: "unknown_entity" }))
})

describe("problem sentences", () => {
  it("names the field of a blank set value", () => {
    const b = body({ key: "a", type: "update_record", set: { priority: "" }, next: "z" }, end)
    const problem = { step: "a", pointer: "/steps/a/set/priority", code: "required" }
    expect(problemText(createTranslator("en"), b, {}, STEP_TYPES, problem, type.fields)).toBe('Fill in "Priority".')
  })

  // TICK-1966 (Stitch "Problems, empty values" 8f11687f90144797a7271db1da2efa06).
  describe("a comparison with an empty value", () => {
    const test = (value: unknown, field: string | undefined = "/priority") => ({ ...(field === undefined ? {} : { field }), op: Array.isArray(value) ? "in" : "ne", value })
    const leaf = (value: unknown, path: string | undefined = "/priority") => ({ field: { path, op: "ne", value } })
    const started = (when: unknown): WorkflowBody => ({ ...body(end), trigger: { on: "record.created", entity: "incident", when } as WorkflowBody["trigger"] })
    const condition = (value: unknown, field?: string) => body({ key: "a", type: "condition", ...test(value, field), then: "z", else: "z" }, end)
    const branch = (...values: unknown[]) => body({ key: "a", type: "branch", cases: values.map((v) => ({ ...test(v), next: "z" })), default: "z" }, end)
    const say = (b: WorkflowBody, step: string | null, pointer: string) => problemText(createTranslator("en"), b, {}, STEP_TYPES, { step, pointer, code: "null_comparison" }, type.fields)
    const out = "You can't change this here. Save the draft through the API without it, or create a new workflow."

    it.each<[string, WorkflowBody, string | null, string, string]>([
      ["the start", started(leaf(null)), null, "/trigger/when/field/value", `The start condition compares "Priority" with an empty value, which a condition can't check for. ${out}`],
      ["the start, under not", started({ any: [leaf(1), { not: leaf(null) }] }), null, "/trigger/when/any/1/not/field/value", `The start condition compares "Priority" with an empty value, which a condition can't check for. ${out}`],
      ["a list in the start", started({ not: leaf([1, null]) }), null, "/trigger/when/not/field/value/1", `The start condition's values for "Priority" include an empty one, which a condition can't check for. ${out}`],
      ["a condition", condition(null), "a", "/steps/a/value", 'A condition can\'t compare "Priority" with an empty value. Set a value or choose another field.'],
      ["a list in a condition", condition([null]), "a", "/steps/a/value/0", 'The values for "Priority" include an empty one, which a condition can\'t check for. Change or remove it, or choose another field.'],
      ["a branch case", branch(null), "a", "/steps/a/cases/0/value", 'Case 1 can\'t compare "Priority" with an empty value. Set a value or choose another field.'],
      ["a list in a branch case", branch(1, [1, null]), "a", "/steps/a/cases/1/value/1", 'In case 2, the values for "Priority" include an empty one, which a condition can\'t check for. Change or remove it, or choose another field.'],
    ])("is named in %s", (_, b, step, pointer, text) => expect(say(b, step, pointer)).toBe(text))

    it("names the field a longer path starts with, and one the record type lacks by its key", () => {
      expect(say(condition(null, "/priority/level"), "a", "/steps/a/value")).toContain('"Priority"')
      expect(say(started(leaf(null, "/a~1b/c")), null, "/trigger/when/field/value")).toContain('compares "a/b" with')
    })

    it("falls back where the condition names no field", () => {
      const nameless = body({ key: "a", type: "condition", op: "eq", value: null, then: "z", else: "z" }, end)
      expect(say(nameless, "a", "/steps/a/value")).toBe("Something here isn't valid. Check it and try again.")
    })
  })
})
