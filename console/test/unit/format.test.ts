import { describe, expect, it } from "vitest"

import { areasFor, canFulfil } from "~/hooks/useMe"
import { safeLabel, shortId } from "~/hooks/names"
import { chunk, nameOrFallback } from "~/hooks/usePrincipalNames"
import { createTranslator, labelOf, resolveLocale } from "~/i18n/i18n"
import { formatTenantDateTime, zonedTextToInstant } from "~/i18n/time"
import { onChunkLoadFailure } from "~/reload-guard"
import { RELOAD_GUARD_KEY } from "~/auth/session"

describe("display names", () => {
  it("strips control and bidi-override characters and caps the length", () => {
    expect(safeLabel("Ada‮Evil\u0000\n")).toBe("AdaEvil")
    expect(safeLabel("x".repeat(300))).toHaveLength(101)
    expect(safeLabel("   ")).toBe("")
    expect(safeLabel(null)).toBe("")
  })

  it("keeps markup as text: nothing is removed or interpreted", () => {
    expect(safeLabel('<img src=x onerror=alert(1)>')).toBe('<img src=x onerror=alert(1)>')
  })

  it("falls back to User + short id for null, blank and unresolved names", () => {
    const t = createTranslator("en")
    const id = "0b9f1c2e-aaaa-bbbb-cccc-ddddeeeeffff"
    expect(shortId(id)).toBe("0b9f1c2e")
    expect(nameOrFallback(t, id, null)).toBe("User 0b9f1c2e")
    expect(nameOrFallback(t, id, undefined)).toBe("User 0b9f1c2e")
    expect(nameOrFallback(t, id, "‮")).toBe("User 0b9f1c2e")
    expect(nameOrFallback(t, id, "Ada")).toBe("Ada")
  })

  it("batches principal ids at most 100 per call", () => {
    const ids = Array.from({ length: 250 }, (_, i) => String(i))
    expect(chunk(ids, 100).map((c) => c.length)).toEqual([100, 100, 50])
    expect(chunk([], 100)).toEqual([])
  })
})

describe("i18n", () => {
  it("resolves the locale: ID token, then browser, then en", () => {
    expect(resolveLocale("de-DE", ["fr"])).toBe("de-DE")
    expect(resolveLocale(undefined, ["fr-CA", "en"])).toBe("fr-CA")
    expect(resolveLocale("not a tag!!", [])).toBe("en")
    expect(resolveLocale(undefined, [])).toBe("en")
  })

  it("formats ICU messages", () => {
    const t = createTranslator("en")
    expect(t("time.zoneCaption", { zone: "CET" })).toBe("Times are shown in CET")
  })

  it("labelOf returns the schema label, or the key", () => {
    expect(labelOf({ key: "assignment_group", label: "Group" })).toBe("Group")
    expect(labelOf({ key: "assignment_group" })).toBe("assignment_group")
    expect(labelOf({ key: "k", label: " " })).toBe("k")
  })
})

describe("tenant time zone", () => {
  const instant = "2026-07-01T12:00:00Z"
  it("shows the tenant's zone and names it, whatever the browser's zone is", () => {
    expect(formatTenantDateTime(instant, { zone: "Europe/Berlin", locale: "en" })).toMatch(/2:00\s?PM.*Europe\/Berlin/)
    expect(formatTenantDateTime(instant, { zone: "America/New_York", locale: "en" })).toMatch(/8:00\s?AM.*America\/New_York/)
  })
  it("uses UTC for an unknown zone and says so", () => {
    expect(formatTenantDateTime(instant, { zone: "Mars/Olympus", locale: "en" })).toMatch(/12:00\s?PM.*UTC/)
  })
})

describe("nav areas", () => {
  const groups = (...paths: string[]) => ({ group_paths: paths.map((path, i) => ({ id: String(i), path })) })
  it("shows Portal to everyone, Workspace to a fulfiller (write on a type), Admin to admins", () => {
    expect(areasFor(groups(), false)).toEqual(["portal"])
    expect(areasFor(groups("/requesters", "/ou/EMEA"), false)).toEqual(["portal"]) // in groups, but a requester
    expect(areasFor(groups("/service-desk"), true)).toEqual(["portal", "workspace"])
    expect(areasFor(groups("admins"), false)).toEqual(["portal", "admin"])
    expect(areasFor(groups("/admins", "/service-desk"), true)).toEqual(["portal", "workspace", "admin"])
  })
  it("tells a fulfiller from a requester by the ACL op internal", () => {
    // What the server returns: write comes with create, so only internal marks a fulfiller.
    expect(canFulfil([{ ops: ["read", "create", "write"] }])).toBe(false)
    expect(canFulfil([{ ops: ["read", "create", "write"] }, undefined, { ops: ["read", "create", "write", "internal"] }])).toBe(true)
    expect(canFulfil([])).toBe(false)
  })
})

describe("chunk-load reload guard", () => {
  const make = () => {
    const store = new Map<string, string>()
    let reloads = 0
    return { deps: { storage: { getItem: (k: string) => store.get(k) ?? null, setItem: (k: string, v: string) => void store.set(k, v) }, reload: () => void reloads++ }, store, reloads: () => reloads }
  }
  it("reloads once per build id, then shows Update available", () => {
    const g = make()
    expect(onChunkLoadFailure("b1", g.deps)).toBe("reloading")
    expect(onChunkLoadFailure("b1", g.deps)).toBe("update-available")
    expect(g.reloads()).toBe(1)
    expect([...g.store.keys()]).toEqual([RELOAD_GUARD_KEY])
    expect(onChunkLoadFailure("b2", g.deps)).toBe("reloading")
  })
})

describe("zonedTextToInstant at clock changes", () => {
  it("takes the first of a repeated time (Berlin, 25 Oct 2026, 02:30 is CEST first)", () => {
    expect(zonedTextToInstant("2026-10-25T02:30", "Europe/Berlin")).toBe("2026-10-25T00:30:00.000Z")
  })
  it("takes the offset before a skipped time (Berlin, 29 Mar 2026, 02:30 does not exist)", () => {
    expect(zonedTextToInstant("2026-03-29T02:30", "Europe/Berlin")).toBe("2026-03-29T01:30:00.000Z")
  })
  it("handles 31 December 9999 (no end date) without throwing", () => {
    expect(zonedTextToInstant("9999-12-31T10:00", "Europe/Berlin")).toBe("9999-12-31T09:00:00.000Z")
  })
  it("handles 1 January 1000 without throwing", () => {
    expect(() => zonedTextToInstant("1000-01-01T10:00", "Europe/Berlin")).not.toThrow()
    expect(zonedTextToInstant("1000-01-01T10:00", "UTC")).toBe("1000-01-01T10:00:00.000Z")
  })
  it("treats a year before 1000 as not a date", () => {
    expect(zonedTextToInstant("0999-01-01T10:00", "Europe/Berlin")).toBe("")
  })
})
