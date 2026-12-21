import { expect, it } from "vitest"

import { buildWhen, draftOf, parseWhen, policyOf, type Policy } from "~/admin/model"

// Adversarial guard for TICK-1584 item 2: opening and editing a rule must never change who it matches.
// `holds` follows internal/authz/plan.go: all = every, any = some, member_of = one of the groups OR one of the users.
interface World { me: string; groups: string[]; shared: boolean; requester: string; assignee: string; state: string }
function holds(n: any, w: World): boolean {
  if (n.all) return n.all.every((k: unknown) => holds(k, w))
  if (n.any) return n.any.some((k: unknown) => holds(k, w))
  if (n.not) return !holds(n.not, w)
  if (n.member_of) return (n.member_of.groups ?? []).some((g: string) => w.groups.includes(g)) || (n.member_of.users ?? []).includes(w.me)
  if (n.shared) return w.shared
  const col = ({ state: w.state, requester_id: w.requester, assignee_id: w.assignee } as Record<string, string>)[n.cmp.column]!
  return n.cmp.caller === "self" ? col === w.me : n.cmp.values.includes(col)
}
const bools = [false, true]
const worlds: World[] = ["u1", "u2", "u3"].flatMap((me) => [[], ["g1"], ["g2"], ["g3"], ["g1", "g3"]].flatMap((groups) => bools.flatMap((shared) =>
  ["u1", "u3"].flatMap((requester) => ["u2", "u3"].flatMap((assignee) => ["new", "closed"].map((state) => ({ me, groups, shared, requester, assignee, state })))))))

const M = (groups?: string[], users?: string[]) => ({ member_of: { ...(groups ? { groups } : {}), ...(users ? { users } : {}) } })
const self = (column: string) => ({ cmp: { column, op: "eq", caller: "self" } })
const isNew = { cmp: { column: "state", op: "eq", values: ["new"] } }
const LEAVES = [M(["g1"]), M(["g2"], ["u1"]), M(undefined, ["u2"]), M(["g1", "g2"]), { shared: true }, self("requester_id"), self("assignee_id")]

it("the merged form matches exactly the callers the read rule matches", () => {
  let checked = 0
  for (const a of LEAVES) for (const b of LEAVES) for (const c of LEAVES) for (const conds of [[], [isNew]]) {
    const when = { all: [{ any: [a, b, c] }, ...conds] }
    const form = parseWhen(when)!
    expect(form.who.filter((w) => w.kind === "member_of").length).toBeLessThanOrEqual(1)
    const sent = buildWhen(form)
    // Compared in plain code, one expect per rule: an expect per world (165,000) outlasted the 5 s limit on a busy host.
    const wrong = worlds.find((w) => holds(sent, w) !== holds(when, w))
    expect(wrong, JSON.stringify({ when, wrong })).toBeUndefined()
    checked++
  }
  expect(checked).toBe(LEAVES.length ** 3 * 2)
})

it("member_of entries that mean AND, or sit under a negation, are never merged: the rule stays JSON and keeps its when", () => {
  const two = [M(["g1"]), M(["g2"])]
  const shapes = [
    { all: two },
    { all: [{ any: two }, M(["g3"])] },
    { all: [{ any: [two[0]] }, { any: [two[1]] }] },
    { all: [isNew, { any: two }] },
    { all: [{ any: two }, { not: M(["g3"]) }] },
    { all: [{ not: { any: two } }] },
    { all: [{ any: [two[0], { not: two[1] }] }] },
    { all: [{ any: [two[0], { all: two }] }] },
    { all: [{ any: [two[0], { ref: "vip" }] }] },
    { not: { any: two } },
    { not: two[0] },
    { any: two },
  ]
  for (const when of shapes) {
    expect(parseWhen(when), JSON.stringify(when)).toBeNull()
    const d = draftOf({ name: "r", ops: ["read"], when } as Policy)
    expect(policyOf({ ...d, name: "renamed", touched: true }).when).toEqual(when)
  }
})

it("reading a rule does not change the loaded document", () => {
  const when = { all: [{ any: [M(["g1"]), M(["g2"], ["u1"])] }] }
  const before = structuredClone(when)
  parseWhen(when)
  expect(when).toEqual(before)
})
