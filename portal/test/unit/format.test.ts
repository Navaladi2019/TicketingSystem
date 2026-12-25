import { describe, expect, it } from "vitest"

import { contactHref, errorText, safeLink, statusLabel } from "../../src/format"

describe("display", () => {
  it("writes a state as words, using the schema's title when it has one", () => {
    expect(statusLabel("in_progress", undefined)).toBe("In progress")
    expect(statusLabel("wip", { type: "string", oneOf: [{ const: "wip", title: "Being looked at" }] })).toBe("Being looked at")
  })

  it("lowers a label's first letter for an error, not an abbreviation", () => {
    expect(errorText("Summary")).toBe("Enter a summary.")
    expect(errorText("Order number")).toBe("Enter an order number.")
    expect(errorText("PO number")).toBe("Enter a PO number.")
  })

  it("links only http(s) pages and mail addresses a tenant typed", () => {
    expect(safeLink("https://acme.example/terms")).toBe("https://acme.example/terms")
    expect(safeLink("javascript:alert(1)")).toBeUndefined()
    expect(safeLink("")).toBeUndefined()
    expect(contactHref("support@acme.example")).toBe("mailto:support@acme.example")
    expect(contactHref("https://acme.example/help")).toBe("https://acme.example/help")
    expect(contactHref("Call 123")).toBeUndefined()
    expect(contactHref("data:text/html,x")).toBeUndefined()
  })

  it("names the missing field", () => {
    expect(errorText("Summary")).toBe("Enter a summary.")
    expect(errorText("Order number")).toBe("Enter an order number.")
  })
})
