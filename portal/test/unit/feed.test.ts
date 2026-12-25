import { describe, expect, it } from "vitest"

import { merge } from "../../src/feed"

const row = (id: string, at: number) => ({ id, updated_at: `2026-12-${String(at).padStart(2, "0")}T00:00:00Z` })

describe("My tickets across ticket types", () => {
  it("orders newest first", () => {
    const got = merge([{ type: "a", items: [row("1", 9), row("2", 3)], next: undefined }, { type: "b", items: [row("3", 5)], next: undefined }])
    expect(got.rows.map((r) => r.id)).toEqual(["1", "3", "2"])
    expect(got.more).toEqual([])
  })

  it("holds back rows older than a type's unread page, and says which type to read", () => {
    const got = merge([{ type: "a", items: [row("1", 9), row("2", 7)], next: "c" }, { type: "b", items: [row("3", 8), row("4", 2)], next: undefined }])
    expect(got.rows.map((r) => r.id)).toEqual(["1", "3", "2"])
    expect(got.more).toEqual(["a"])
  })
})
