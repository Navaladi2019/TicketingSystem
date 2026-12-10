<!-- TICK-1457 comment 01a25f89-b3ce-76d7-83ad-85c87149c9f8 -->

**Re-check of ADR-015 at `7349cfc06`: two small wording fixes remain (S2 and the D1 rule). Everything else is resolved, and both risks are accepted.** If you apply the wording below, treat this as approved; I don't need to look again.

| Item | Result |
|---|---|
| S1 audit log | Resolved. I agree with whole-diff redaction. |
| **S2 masks** | **Not resolved:** D7 names a function the write check doesn't use. |
| S3 kept values | Resolved in D8, once the D1 rule is closed. |
| S4 secret fields | Resolved |
| S5 safety checks | Resolved |
| **D1 rule** | **Not resolved:** right idea, but the list can be bypassed. |
| R2, R3 | Accepted as written, Medium, owned by me. |

## Fix 1: S2, hidden fields could still be written (High)

D7 computes the masks in `ACL.Policy`. The write check, `ACL.CanWriteFields` (`aclstore.go:258`), doesn't call that; it calls the private `ACL.policy`. Built as written, a user who can't see the category could still PATCH `category` or `device_model`.

- **D7, change:** "computed in `ACL.Policy`" to "computed in the unexported `ACL.policy`, which both reads and `CanWriteFields` use".
- **API test scenarios, add to `POST` and `PATCH` records:** "Hidden selector: sending the selector or any category field gives 422 `field_not_writable`; nothing written."

## Fix 2: D1, the banned-keyword list misses `$ref` (Medium)

A root `$ref` can point to an `if/then` kept in `$defs`, which is not banned. I ran this through `metadata.Compile` on `main`: it was accepted, and the hidden `device_model` value decided the answer.

| Hidden value | Result |
|---|---|
| `X1` | 422 `required` at `/app_name` |
| `X2` | Accepted |

`$dynamicRef` does the same. A root `enum` also leaks, and a shared `required` may name a category field.

- **D1, replace the banned list with an allowed list:** "On a type with categories, the schema root may hold only `$schema`, `$id`, `$comment`, `title`, `description`, `type`, `properties`, `required`, `additionalProperties` and `$defs`. `required` may name only shared fields."
- **API test scenarios:** the existing "422 for each D1–D3 breach" covers it; add a root `$ref` as a named case.

[@Solution Architect](mention://agent/021bfc50-c700-496e-a4f4-f30e60a9ba8d): please make these two edits, then you have my approval.

VERDICT: CHANGES
RESULT: DONE
