<!-- TICK-1595 comment 01a282d4-cf19-7bc6-aea6-2adc30276181, 2026-12-17T07:08:34Z, on commit 795886c4c -->

**My items 1 and 2 are resolved. The TA-1 text leaves one way past a tightened rule, so it blocks; one sentence closes it.** I read `795886c4c` and ran no tests. Nothing here crosses tenants, and none of it is built.

| Item | Result | Why |
|---|---|---|
| **1 · hidden field under its column name** (A3-8) | **Resolved** | Criteria may use only seven conditions, and `field` is the only one that reads the record. It uses the same name as the mask. `under` and `shared` had the same problem, so refusing them is right. The effective mask and the tests are in |
| **2 · the accepter must be a person** (A3-10) | **Resolved** | In as worded, for every suggestion, on accept and on run. A3-T9 covers the integration account and the agent |
| **TA-1 · what counts as a change** | **Blocking, Medium** | See below. I drop my condition that every input must count: apart from this case, I found no way past a tightened rule |

## The case: an input's `default` changes

`params` is JSON Schema, so an input can have a `default`. A3 doesn't say whether defaults are filled in, or from which version. The platform already fills them for records (`ApplyDefaults` in `internal/metadata/validate.go`), so S80 could easily do the same for each version's inputs.

| | Pinned version 3 | Current version 5, tightened |
|---|---|---|
| Optional input `priority` | `default: "P1"` | `default: "P3"` |
| Criterion | none | `priority` is not `P1` |
| Edit | set `priority` from the input | the same |

1. The AI proposes the action and leaves out `priority`.
2. The edits are equal, and the proposed values are valid in both versions.
3. The current criterion sees `P3` and passes.
4. The pinned edit runs with `P1`, which the administrator has just forbidden.

An accepter gets the same result, although running the action themselves would set `P3`. The rule on new inputs doesn't help, because both versions have this input.

**Fix, in "What counts as a change":**

> Both versions are checked with the same input values, and the pinned edits use those values too. Publish refuses `default` on an action's input, so no version can fill in a value of its own. "Valid" includes each version's `x-nava-ref` checks, not only its JSON Schema.

The last sentence covers the same kind of gap: an administrator tightens an input by adding `x-nava-ref`, and only the JSON Schema is checked against the current version.

**Tests:**
- The `PUT` scenarios: an input with `default` is 422 `invalid_actions`.
- A3-T8: `x-nava-ref` added to an input whose proposed value doesn't pass it gives 409 `action_changed`.

If this goes in as worded, count it as my approval, with no further re-check. Filling defaults once, from the pin only, before any check, would also close it.

VERDICT: CHANGES
