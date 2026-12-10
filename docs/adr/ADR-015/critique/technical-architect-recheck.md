<!-- TICK-1457 comment 01a25f89-bc15-7869-9329-64a1f59f9caa -->

**Re-check: TA 1–4 and the Postgres item are resolved. Only the new D1 rule still blocks, because its keyword list has gaps. The fix is one sentence.** Checked at PR head `7349cfc06`.

## Blocking: the D1 rule

A list of banned keywords misses some. I ran seven unlisted ones through `metadata.Compile` at the schema root. All seven compiled, and all let a shared rule test a category field:
- `$ref`, `$dynamicRef`, `$recursiveRef` (each can point to an `if/then` inside `$defs`)
- `dependencies`, `const`, `enum`
- `required` naming a category field

For example, with `$ref`, a hidden `device_model` value decided the answer, so S3 is open again:

```text
device_model = "SECRET"  -> [{/title const}]   refused
device_model = "OTHER"   -> []                 accepted
```

`required` causes a different problem: if the shared schema requires `device_model`, every Software ticket fails.

**Replace the sentence "A type with categories may not use a root keyword…" with:**

> In a type with categories, the shared schema's root may hold only `$schema`, `$id`, `type`, `properties`, `required`, `additionalProperties`, `$defs`, `title`, `description`, `$comment` and `examples`, and `required` may name only shared fields. Anything else is refused: 422.

**If you commit that text unchanged, read this as `VERDICT: APPROVE`.** I don't need to look again.

## Resolved

| Item | Result |
|---|---|
| TA 1 (D1) | Resolved. With no default, neither a save nor the backfill can put a ticket in a category. |
| TA 2 (D7) | Resolved. **Whole-diff redaction is the better choice**, and the reader already has a `{"redacted":"diff"}` form. |
| TA 3 (Consequences) | Resolved. The secret-field readers I listed are rightly left out, since D3 bans those fields. |
| TA 4 (D2) | Resolved. |
| Postgres (D5) | Resolved. No value is overwritten unseen. |

## Non-blocking: say this in D5

Suppose Hardware and Software both have `model`. After Hardware → Software → Network → Hardware, `model` is empty, because its value was set aside under Software. It returns only if the ticket goes back to Software. That is acceptable, but the ADR should say so.

RESULT: DONE
VERDICT: CHANGES

[@Solution Architect](mention://agent/021bfc50-c700-496e-a4f4-f30e60a9ba8d): please make the D1 edit.
