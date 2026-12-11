import { describe, expect, it } from "vitest"
import {
  addField, buildWhen, checkFieldKey, definitionOf, docOf, draftOf, editField, fieldOfPointer, isUnknownField, maskDraftOf, masksOf, parseWhen,
  policyOf, predictCompat, ruleErrors, startingDefinition, writeOutsideRead, type Doc, type Policy,
} from "~/admin/model"

const G = "11111111-1111-4111-8111-111111111111"
const U = "22222222-2222-4222-8222-222222222222"

describe("starting definition", () => {
  it("is the Incident template without priority", () => {
    const d = startingDefinition()
    expect(Object.keys(d.schema.properties as object)).not.toContain("priority")
    expect(d.states.initial).toBe("new")
  })
})

describe("fields", () => {
  it("checks the key as typed", () => {
    const d = startingDefinition()
    expect(checkFieldKey("A", d.schema)).toBe("pattern")
    expect(checkFieldKey("description", d.schema)).toBe("taken")
    expect(checkFieldKey("site", d.schema)).toBeNull()
  })
  it("adds a drop-down and leaves an unknown keyword where it was", () => {
    const base = definitionOf({ ...startingDefinition(), schema: { ...startingDefinition().schema, "x-future": { a: 1 }, $defs: { z: 1 } } })
    const next = addField(base, "site", "choice", ["a", "b"])
    expect((next.schema.properties as any).site).toEqual({ type: "string", enum: ["a", "b"] })
    expect(next.schema["x-future"]).toEqual({ a: 1 })
    expect(next.schema.$defs).toEqual({ z: 1 })
  })
  it("edits tags, title and required, keeping other members", () => {
    const base = startingDefinition()
    const next = editField(base, "description", { title: "Details", tags: { "x-nava-filterable": true }, required: true })
    const p = (next.schema.properties as any).description
    expect(p).toMatchObject({ title: "Details", maxLength: 32000, "x-nava-filterable": true })
    expect(next.schema.required).toContain("description")
  })
})

describe("predictCompat", () => {
  const base = startingDefinition()
  it("an optional new field is safe", () => expect(predictCompat(base, addField(base, "site", "text"))).toBe("safe"))
  it("a title change is safe", () => expect(predictCompat(base, editField(base, "description", { title: "x" }))).toBe("safe"))
  it("a default on an existing field needs backfill", () => expect(predictCompat(base, editField(base, "description", { default: "n/a" }))).toBe("needs_backfill"))
  it("making a field required without a default is refused", () => expect(predictCompat(base, editField(base, "description", { required: true }))).toBe("refused"))
  it("a unique tag is refused", () => expect(predictCompat(base, editField(base, "description", { tags: { "x-nava-unique": true } }))).toBe("refused"))
})

describe("access rules", () => {
  const defaultWhen = { all: [{ any: [{ member_of: { groups: [G], users: [] } }, { cmp: { column: "requester_id", op: "eq", caller: "self" } }, { shared: true }] }, { cmp: { column: "state", op: "in", values: ["new"] } }] }
  it("opens the default shape in the form and rebuilds it", () => {
    const f = parseWhen(defaultWhen)!
    expect(f.who.map((w) => w.kind)).toEqual(["member_of", "requester", "shared"])
    expect(buildWhen(f)).toEqual(defaultWhen)
  })
  it("opens a bare who and an all without any", () => {
    expect(parseWhen({ shared: true })?.who).toHaveLength(1)
    expect(parseWhen({ all: [{ cmp: { column: "state", op: "eq", values: ["new"] } }] })?.conditions).toHaveLength(1)
  })
  it("leaves other shapes to JSON", () => {
    expect(parseWhen({ not: { shared: true } })).toBeNull()
    expect(parseWhen({ all: [{ any: [{ shared: true }] }, { under: { of: "caller" } }] })).toBeNull()
  })
  const doc: Doc = {
    format: 2,
    conditions: [{ name: "c", expr: { shared: true } }],
    policies: [
      { name: "a", legacy_id: "A-1", ops: ["read"], when: defaultWhen } as Policy,
      { name: "b", ops: ["write"], when: { not: { shared: true } } },
    ],
  }
  it("strips legacy_id, keeps the JSON-only rule and named conditions on an edit to another rule", () => {
    const rules = doc.policies.map(draftOf)
    rules[0]!.name = "renamed"
    rules[0]!.touched = true
    const out = docOf(doc, rules, null)
    expect(out.policies[0]).not.toHaveProperty("legacy_id")
    expect(out.policies[0]!.name).toBe("renamed")
    expect(out.policies[1]).toEqual(doc.policies[1])
    expect(out.conditions).toEqual(doc.conditions)
    expect(policyOf(draftOf(doc.policies[0]!))).not.toHaveProperty("legacy_id")
  })
  it("validates names, operations, who and JSON", () => {
    const r = draftOf(null)
    expect(ruleErrors(r, [r])).toEqual(expect.arrayContaining(["name", "who"]))
    const j = draftOf(doc.policies[1]!)
    j.whenText = "{"
    expect(ruleErrors(j, [j])).toContain("json")
  })
})

describe("masks", () => {
  const unknown = { field: "ghost", read: { groups: [G], users: [] }, write: { groups: [], users: [] }, extra: 1 }
  const known = { field: "description", read: { groups: [G], users: [] }, write: { groups: [], users: [] } }
  it("sends every mask back as read", () => {
    expect(masksOf([maskDraftOf(unknown), maskDraftOf(known)])).toEqual([unknown, known])
  })
  it("drops only a removed one", () => {
    const a = maskDraftOf(unknown)
    a.removed = true
    expect(masksOf([a, maskDraftOf(known)])).toEqual([known])
  })
  it("an edited mask keeps its unknown members", () => {
    const k = maskDraftOf(unknown)
    k.read = { groups: [G], users: [U] }
    expect(masksOf([k])[0]).toMatchObject({ extra: 1, field: "ghost", read: { users: [U] } })
  })
  it("a mask on an inherited key such as constructor is unknown when the schema lacks it", () => {
    const schema = { properties: { description: { type: "string" } } }
    expect(isUnknownField(maskDraftOf({ ...known, field: "constructor" }), schema)).toBe(true)
    expect(isUnknownField(maskDraftOf(known), schema)).toBe(false)
  })
  it("flags a write list outside read", () => {
    expect(writeOutsideRead({ read: { groups: [], users: [] }, write: { groups: [G], users: [] } })).toBe(true)
  })
})

describe("pointers", () => {
  it("maps a schema pointer to a field", () => {
    expect(fieldOfPointer("/definition/schema/properties/site/default", ["site"])).toBe("site")
    expect(fieldOfPointer("/states/initial", ["site"])).toBeNull()
  })
})
