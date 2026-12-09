// ADR-014 L2 checks and the edit model of the layout draft (S57-T3).
import { describe, expect, it } from "vitest"

import { addSection, moveField, nudgeField, sectionKey, validate } from "~/drafts/layout/model"
import { FIELDS, LAYOUT_V4 } from "~/drafts/layout/mock"

describe("layout model", () => {
  it("the fixture layout passes every L2 check", () => {
    expect(validate(LAYOUT_V4, FIELDS)).toEqual([])
  })

  it("L2: more than 6 pinned, a duplicate placement, an unknown property and a bad section key each give a pointer", () => {
    const bad = { ...LAYOUT_V4, pinned: [...LAYOUT_V4.pinned, "dob", "guardian"], sections: [{ key: "Bad Key", title: "", fields: ["nope", "dob"] }] }
    const pointers = validate(bad, FIELDS).map((p) => p.pointer)
    expect(pointers).toEqual(expect.arrayContaining(["/pinned", "/sections/0/key", "/sections/0/title", "/sections/0/fields/0", "/sections/0/fields/1"]))
  })

  it("L2: a required field outside the portal is a problem; a fixed-column field is exempt", () => {
    const l = { ...LAYOUT_V4, portal: { fields: ["nationality"], steps: [] } }
    const msgs = validate(l, FIELDS).map((p) => p.message)
    expect(msgs.some((m) => m.startsWith("full_name"))).toBe(true)
    expect(msgs.some((m) => m.startsWith("state"))).toBe(false)
  })

  it("moveField refuses a 7th pinned field and keeps the layout otherwise", () => {
    const full = moveField(LAYOUT_V4, "dob", { to: "pinned" }, FIELDS)
    expect(full?.pinned).toHaveLength(6)
    expect(moveField(full!, "guardian", { to: "pinned" }, FIELDS)).toBeNull()
  })

  it("moving a field out removes it from the portal and the steps follow the sections", () => {
    const out = moveField(LAYOUT_V4, "attachments", { to: "unplaced" }, FIELDS)!
    expect(out.portal.fields).not.toContain("attachments")
    expect(out.portal.steps).toEqual(["identity", "addresses"])
  })

  it("nudgeField is null at the ends and swaps inside the section", () => {
    expect(nudgeField(LAYOUT_V4, "full_name", -1)).toBeNull()
    expect(nudgeField(LAYOUT_V4, "full_name", 1)?.sections[0]?.fields.slice(0, 2)).toEqual(["dob", "full_name"])
  })

  it("section keys follow the L2 pattern and stay unique", () => {
    expect(sectionKey("Travel plans!", [])).toBe("travel_plans")
    expect(sectionKey("Identity", ["identity"])).toBe("identity_2")
    expect(sectionKey("123", [])).toMatch(/^[a-z]/)
    expect(addSection(LAYOUT_V4, "  ")).toBeNull()
  })
})
