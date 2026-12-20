import { describe, expect, it } from "vitest"
import { addSection, fieldsOf, fromWire, keyOfPointer, moveField, nudgeField, pin, removeSection, renameSection, setPortal, setStep, startLayout, toWire, unpin, validate, MAX_PINNED } from "../../src/admin/layoutModel"

const schema = {
  required: ["a", "b", "state"],
  properties: { a: { type: "string", title: "A" }, b: { type: "string" }, c: { type: "number" }, d: { type: "string" }, state: { type: "string", default: "new" }, e: { type: "string" }, f: { type: "string" }, g: { type: "string" }, h: { type: "string" } },
}
const fields = fieldsOf(schema, { state: "state" }, new Set(["d"]))

describe("layout model", () => {
  it("null starts as one section with every portal switch on", () => {
    const l = startLayout(fields)
    expect(l.sections[0]!.fields).toEqual(["a", "b", "c", "d", "e", "f", "g", "h"])
    expect(l.portal.fields).toEqual(l.sections[0]!.fields)
    expect(validate(l, fields)).toEqual([])
  })
  it("pin is capped at 6; unpin returns the field to the first section", () => {
    let l = startLayout(fields)
    for (const k of ["a", "b", "c", "d", "e", "f"]) l = pin(l, k, fields)!
    expect(l.pinned).toHaveLength(MAX_PINNED)
    expect(pin(l, "g", fields)).toBeNull()
    l = unpin(l, "a", fields)!
    expect(l.pinned).not.toContain("a")
    expect(l.sections[0]!.fields[0]).toBe("a")
  })
  it("nudge stops at both ends; Move to section moves; Other holds what is left out", () => {
    let l = addSection(startLayout(fields), "Second")!
    expect(nudgeField(l, "a", -1)).toBeNull()
    expect(nudgeField(l, "h", 1)).toBeNull()
    l = moveField(l, "c", { to: "section", key: "second" }, fields)!
    expect(l.sections[1]!.fields).toEqual(["c"])
    l = moveField(l, "c", { to: "other" }, fields)!
    expect(l.portal.fields).not.toContain("c")
  })
  it("a required field placed for the first time reaches the portal; leaving it off is a problem", () => {
    let l = removeSection(startLayout(fields), "details")
    expect(l.portal.fields).toEqual([])
    expect(validate(l, fields).map((p) => p.message)).toEqual(["a is required (no default), so it must be on the portal. Pin it or move it to a section.", "b is required (no default), so it must be on the portal. Pin it or move it to a section."])
    l = addSection(l, "S")!
    l = moveField(l, "a", { to: "section", key: "s" }, fields)!
    expect(l.portal.fields).toEqual(["a"])
    expect(setPortal(l, "a", false).portal.fields).toEqual([])
  })
  it("steps follow sections with portal fields; Include as portal step toggles the section's fields", () => {
    let l = addSection(startLayout(fields), "Second")!
    l = moveField(l, "e", { to: "section", key: "second" }, fields)!
    expect(l.portal.steps).toEqual(["details", "second"])
    l = setStep(l, "second", false)
    expect(l.portal.steps).toEqual(["details"])
    expect(toWire(l).portal).toEqual({ fields: ["a", "b", "c", "d", "f", "g", "h"], steps: ["details"] })
  })
  it("rename keeps the key; title limits hold", () => {
    const l = renameSection(startLayout(fields), "details", " Who ")!
    expect(l.sections[0]).toMatchObject({ key: "details", title: "Who" })
    expect(renameSection(l, "details", "")).toBeNull()
    expect(renameSection(l, "details", "x".repeat(81))).toBeNull()
  })
  it("reads a wire layout, ignoring names the schema lacks and duplicates", () => {
    const l = fromWire({ format: 1, pinned: ["a", "zz"], sections: [{ key: "s", title: "S", fields: ["a", "b"] }], portal: { fields: ["a", "b", "q"] } } as never, fields)
    expect(l.pinned).toEqual(["a"])
    expect(l.sections[0]!.fields).toEqual(["b"])
    expect(l.portal.fields).toEqual(["a", "b"])
  })
  it("maps a refused pointer to the field it names", () => {
    const l = startLayout(fields)
    expect(keyOfPointer("/definition/layout/sections/0/fields/2", undefined, l)).toBe("c")
    expect(keyOfPointer("/definition/layout/portal/fields", "required:a", l)).toBe("a")
    expect(keyOfPointer("/definition/layout/sections/0/title", undefined, l)).toBeNull()
  })
  it("reserves the section key other", () => {
    const l = addSection(startLayout(fields), "Other")!
    expect(l.sections.map((x) => x.key)).toEqual(["details", "other_2"])
    const bad = { ...l, sections: [{ ...l.sections[0]!, key: "other" }] }
    expect(validate(bad, fields).map((p) => p.message)).toContain('the section key "other" is reserved for the trailing Other section')
  })

  it("only fields mapped to state and requester_id are exempt from the portal check, as the server does", () => {
    const sch = { required: ["title", "who", "st"], properties: { title: { type: "string" }, who: { type: "string" }, st: { type: "string" } } }
    const f = fieldsOf(sch, { title: "title", who: "requester_id", st: "state" }, new Set())
    const l = removeSection(startLayout(f), "details")
    expect(validate(l, f).map((p) => p.key)).toEqual(["title"])
    expect(startLayout(f).portal.fields).toContain("title")
    expect(moveField(addSection(l, "S")!, "title", { to: "section", key: "s" }, f)!.portal.fields).toEqual(["title"])
  })
  it("a field a category requires, even a retired one, must be on the portal unless it has a default", () => {
    const sch = { properties: { k: { type: "string" }, x: { type: "string" }, y: { type: "string", default: "d" }, z: { type: "string" } } }
    const f = fieldsOf(sch, {}, new Set(), { required: { one: ["x", "y"], gone: ["z"] }, labels: { one: "One", gone: "Gone" }, fields: new Set(["x", "y", "z"]) })
    expect(f.find((x) => x.key === "x")).toMatchObject({ category: true, requiredIn: ["One"] })
    expect(f.find((x) => x.key === "z")!.requiredIn).toEqual(["Gone"])
    const l = removeSection(startLayout(f), "details")
    const probs = validate(l, f)
    expect(probs.map((p) => p.key)).toEqual(["x", "z"])
    expect(probs.every((p) => p.category)).toBe(true)
    expect(startLayout(f).portal.fields).toEqual(["k", "x", "y", "z"])
  })
})
