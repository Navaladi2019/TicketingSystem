import assert from "node:assert/strict"
import test from "node:test"
import { checkNames } from "../scripts/check-names.mjs"

test("a removed name without a major bump fails", () => {
  const r = checkNames({ before: ["a", "b"], after: ["a"], beforeVersion: "1.0.0", afterVersion: "1.1.0" })
  assert.deepEqual(r.removed, ["b"])
  assert.equal(r.ok, false)
})

test("a removed name with a major bump passes", () => {
  assert.equal(checkNames({ before: ["a", "b"], after: ["a"], beforeVersion: "1.4.0", afterVersion: "2.0.0" }).ok, true)
})

test("an added name passes", () => {
  assert.equal(checkNames({ before: ["a"], after: ["a", "b"], beforeVersion: "1.0.0", afterVersion: "1.0.0" }).ok, true)
})
