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
  it("the diff carries the whole before and after of every rule, condition and mask", () => {
    const g = (id: string) => ({ member_of: { groups: [id], users: [] } })
    const cur = { rules: { conditions: [{ name: "staff", expr: g("hr") }], policies: [{ name: "a", ops: ["read"], when: g("hr") }, { name: "b", ops: ["read"] }] }, masks: [{ field: "salary", read: { groups: ["hr"], users: [] }, write: { groups: [], users: [] } }] }
    const next = { document: { conditions: [{ name: "staff", expr: g("contractors") }], policies: [{ name: "a", ops: ["read", "write"], when: g("hr") }, { name: "c", ops: ["read"] }] }, masks: [] }
    const d = diffAccess(cur, next)
    expect(d.map((x) => `${x.kind}:${x.of}:${x.name}`)).toEqual(["changed:rule:a", "added:rule:c", "removed:rule:b", "changed:condition:staff", "removed:mask:salary"])
    expect(d[0]).toMatchObject({ before: { ops: ["read"] }, after: { ops: ["read", "write"] } })
    expect(d[3]).toMatchObject({ before: { expr: g("hr") }, after: { expr: g("contractors") } })
    expect(d[4]!.before).toEqual([cur.masks[0]])
  })
  it("a request filed against no published version adds everything; legacy_id alone is no change", () => {
    const next = { document: { conditions: [{ name: "c", expr: {} }], policies: [{ name: "a", ops: ["read"] }] }, masks: [] }
    expect(diffAccess(null, next).map((x) => x.kind)).toEqual(["added", "added"])
    expect(diffAccess({ rules: { policies: [{ name: "a", ops: ["read"], legacy_id: "x" }] }, masks: [] }, { document: { policies: [{ name: "a", ops: ["read"] }] }, masks: [] })).toEqual([])
  })
  it("removing one of two masks on a field is a change; the order of ids is not", () => {
    const m = (...g: string[]) => ({ field: "salary", read: { groups: g, users: [] }, write: { groups: [], users: [] } })
    expect(diffAccess({ rules: {}, masks: [m("a", "b"), m("a")] }, { document: {}, masks: [m("a")] })).toMatchObject([{ kind: "removed", of: "mask", name: "salary" }])
    expect(diffAccess({ rules: {}, masks: [m("a", "b")] }, { document: {}, masks: [m("b", "a")] })).toEqual([])
  })
})
