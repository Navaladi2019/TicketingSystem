import { describe, expect, it } from "vitest"
import type { AccessChangeRequest } from "@nava/sdk"

import { canDecide, canWithdraw, diffAccess, maskRows, pendingSetting, refusalId, statusOf } from "~/admin/approval"

const base = { state: "pending", expired: false, stale: false, requested_by: "alice" } as const

describe("approval helpers", () => {
  it("stale wins over expired, and only a pending request has either", () => {
    expect(statusOf({ ...base, stale: true, expired: true })).toBe("stale")
    expect(statusOf({ ...base, expired: true })).toBe("expired")
    expect(statusOf({ state: "approved", expired: true, stale: true })).toBe("approved")
  })
  it("the requester never decides; stale and expired are never approvable; only the requester withdraws", () => {
    expect(canDecide(base, "bob")).toBe(true)
    expect(canDecide(base, "alice")).toBe(false)
    expect(canDecide({ ...base, stale: true }, "bob")).toBe(false)
    expect(canDecide({ ...base, expired: true }, "bob")).toBe(false)
    expect(canDecide({ ...base, state: "approved" }, "bob")).toBe(false)
    expect(canWithdraw(base, "alice")).toBe(true)
    expect(canWithdraw(base, "bob")).toBe(false)
  })
  it("knows the five S53 refusal codes and no other", () => {
    for (const c of ["approver_is_requester", "approver_not_separate", "request_expired", "request_stale", "request_decided"]) expect(refusalId(c)).not.toBeNull()
    expect(refusalId("toString")).toBeNull()
    expect(refusalId("anything")).toBeNull()
  })
  it("finds only a pending setting request", () => {
    const r = (kind: "acl" | "setting", state: AccessChangeRequest["state"]) => ({ kind, state }) as AccessChangeRequest
    expect(pendingSetting([r("acl", "pending"), r("setting", "approved")])).toBeUndefined()
    expect(pendingSetting([r("acl", "pending"), r("setting", "pending")])?.kind).toBe("setting")
  })
  it("mask rows count who may use the field, from the hidden count", () => {
    const rows = maskRows({ approximate: false, principals_total: 1840, ops: {} as never, masks: [{ field: "salary", op: "read", before: { hidden_from: 0 }, after: { hidden_from: 1826 } }] })
    expect(rows).toEqual([{ field: "salary", lines: [{ op: "read", before: 1840, after: 14 }] }])
  })
  it("the diff names rules and masks by key only", () => {
    const cur = { rules: { policies: [{ name: "a", ops: ["read"] }, { name: "b", ops: ["read"] }] }, masks: [{ field: "salary", read: 1 }] }
    const next = { document: { policies: [{ name: "a", ops: ["read", "write"] }, { name: "c", ops: ["read"] }] }, masks: [] }
    expect(diffAccess(cur, next)).toEqual([
      { kind: "changed", of: "rule", name: "a" },
      { kind: "added", of: "rule", name: "c" },
      { kind: "removed", of: "rule", name: "b" },
      { kind: "removed", of: "mask", name: "salary" },
    ])
    expect(diffAccess(null, next).map((d) => d.kind)).toEqual(["added", "added"])
  })
})
