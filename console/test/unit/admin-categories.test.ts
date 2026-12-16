// TICK-1472 (S61): the publish body after each action of the Categories tab, and where a refusal shows.
import { describe, expect, it } from "vitest"
import {
  addCategory, addCategoryField, bringBack, categoryNameProblem, chooseSelector, compatOf, draftFrom, editCategoryField, fieldKeyProblem,
  placeOf, publishBody, removeCategory, removeCategoryField, retire, selectorCandidates, setCategoryRequired, setLocked, usedIn, type CategoryDraft,
} from "~/admin/categories"

const SCHEMA = {
  type: "object",
  additionalProperties: false,
  required: ["title"],
  properties: {
    title: { type: "string" },
    category: { type: "string", title: "Category", enum: ["hardware", "software", "network"] },
  },
}
const ITEMS = {
  hardware: { properties: { device_model: { type: "string", title: "Device model" }, vendor: { type: "string" } }, required: ["device_model"], "x-future": 1 },
  software: { properties: { vendor: { type: "string" } } },
}
const version = (categories?: unknown) => ({ schema: SCHEMA, fixed_columns: { title: "title_col" }, states: { initial: "new" }, ...(categories ? { categories } : {}) })
const published = (): CategoryDraft => draftFrom(version({ format: 1, field: "category", items: ITEMS, "x-extra": { kept: true } }))
const fresh = (): CategoryDraft => draftFrom(version())
const body = (d: CategoryDraft) => publishBody(d) as any

describe("selector", () => {
  it("offers only plain shared drop-downs", () => {
    const enumOf = (o: object) => ({ type: "string", enum: ["a"], ...o })
    const d = {
      schema: {
        properties: {
          ok: enumOf({}), def: enumOf({ default: "a" }), rule: enumOf({ "x-nava-rule": {} }), secret: enumOf({ "x-nava-secret": true }),
          write: enumOf({ writeOnly: true }), fixed: enumOf({}), text: { type: "string" }, num: { type: "integer", enum: [1] },
        },
      },
      fixed_columns: { fixed: "state" },
      states: {},
    }
    expect(selectorCandidates(d)).toEqual(["ok"])
  })
})

describe("publish body", () => {
  it("has no layout and no categories member before a selector is chosen", () => {
    expect(Object.keys(body(fresh()))).toEqual(["schema", "fixed_columns", "states"])
  })

  it("first setup: the value without a new drop-down entry gets an item", () => {
    const d = addCategoryField(chooseSelector(fresh(), "category"), "hardware", "device_model", "text")
    expect(body(d).categories).toEqual({ format: 1, field: "category", items: { hardware: { properties: { device_model: { type: "string" } } } } })
    expect(body(d).schema).toEqual(SCHEMA)
    expect("layout" in body(d)).toBe(false)
  })

  it("adds the drop-down value and its item together, and Remove takes both back", () => {
    const d = addCategory(published(), "  facilities ")
    expect(body(d).schema.properties.category.enum).toEqual(["hardware", "software", "network", "facilities"])
    expect(body(d).categories.items.facilities).toEqual({ properties: {} })
    expect(removeCategory(d, "facilities")).toEqual(published())
  })

  it("refuses an empty name or one the drop-down has", () => {
    expect(categoryNameProblem(published(), "  ")).toBe("empty")
    expect(categoryNameProblem(published(), " network ")).toBe("taken")
    expect(categoryNameProblem(published(), "facilities")).toBeNull()
    expect(addCategory(published(), "network")).toEqual(published())
  })

  it("a category called __proto__ or constructor is an item like any other", () => {
    let d = addCategory(published(), "__proto__")
    d = addCategory(d, "constructor")
    expect(Object.keys(body(d).categories.items)).toEqual(["hardware", "software", "__proto__", "constructor"])
  })

  it("locks and unlocks by editing only x-nava-immutable on the selector", () => {
    const locked = setLocked(published(), true)
    expect(body(locked).schema.properties.category).toEqual({ ...SCHEMA.properties.category, "x-nava-immutable": true })
    expect(body(locked).categories).toEqual(published().categories)
    expect(setLocked(locked, false)).toEqual(published())
    expect(compatOf(published(), locked)).toBe("safe")
  })

  it("sends unknown members of categories and of an item back unchanged", () => {
    const d = editCategoryField(published(), "device_model", { title: "Model" })
    expect(body(d).categories["x-extra"]).toEqual({ kept: true })
    expect(body(d).categories.items.hardware["x-future"]).toBe(1)
    expect(body(d).categories.items.hardware.properties.device_model).toEqual({ type: "string", title: "Model" })
  })

  it("edits a shared category field in every category that has it, with Required per category", () => {
    const d = setCategoryRequired(editCategoryField(published(), "vendor", { title: "Vendor" }), "software", "vendor", true)
    expect(body(d).categories.items.hardware.properties.vendor).toEqual({ type: "string", title: "Vendor" })
    expect(body(d).categories.items.software).toEqual({ properties: { vendor: { type: "string", title: "Vendor" } }, required: ["vendor"] })
    expect(body(d).categories.items.hardware.required).toEqual(["device_model"])
  })

  it("adding a name another category has copies its definition and ignores the picked kind", () => {
    const d = addCategoryField(published(), "software", "device_model", "integer")
    expect(body(d).categories.items.software.properties.device_model).toEqual(ITEMS.hardware.properties.device_model)
    expect(usedIn(d, "device_model", "software")).toEqual(["hardware"])
    // a retired category counts
    expect(usedIn(retire(published(), "software"), "vendor", "hardware")).toEqual(["software"])
  })

  it("retires a value with no item, and bring back only removes the member", () => {
    const d = retire(published(), "network")
    expect(body(d).categories.items.network).toEqual({ properties: {}, retired: true })
    expect(body(d).schema.properties.category.enum).toContain("network")
    expect(body(bringBack(d, "network")).categories.items.network).toEqual({ properties: {} })
  })

  it("require, and removing an unpublished field takes an item it alone created", () => {
    const d = addCategoryField(published(), "network", "ssid", "text")
    expect(body(setCategoryRequired(d, "network", "ssid", true)).categories.items.network.required).toEqual(["ssid"])
    expect(removeCategoryField(d, published(), "network", "ssid")).toEqual(published())
  })

  it("is never categories: null", () => {
    for (const d of [published(), fresh(), chooseSelector(fresh(), "")]) expect(body(d).categories).not.toBeNull()
  })
})

describe("names and refusals", () => {
  it("a shared field's name is refused", () => {
    expect(fieldKeyProblem(published(), "hardware", "title")).toBe("shared")
    expect(fieldKeyProblem(published(), "hardware", "device_model")).toBe("taken")
    expect(fieldKeyProblem(published(), "hardware", "Bad")).toBe("pattern")
    expect(fieldKeyProblem(published(), "software", "device_model")).toBeNull()
  })

  it("places a pointer on its field or category, else nowhere", () => {
    const at = (pointer: string) => placeOf({ pointer }, published())
    expect(at("/definition/categories/items/hardware/properties/device_model/type")).toEqual({ category: "hardware", field: "device_model" })
    expect(at("/definition/categories/items/hardware/required/0")).toEqual({ category: "hardware", field: "device_model" })
    expect(at("/definition/categories/items/hardware")).toEqual({ category: "hardware" })
    expect(at("/definition/categories/items/gone/properties/x")).toBeNull()
    expect(at("/definition/categories")).toBeNull()
    expect(at("/definition/schema/properties/title")).toBeNull()
  })
})
