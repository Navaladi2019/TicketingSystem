# Number-format compiler (`internal/records/numbering`)

TICK-667, PLAN-006 P6-03, ADR-005 §3.1, §3.3, §3.5, §3.6; field tokens TICK-680 (P6-14, §3.4, §4.3). It is pure Go, with no database and no API. Until S18 links a format to a type, every create still uses `numbering.Default()` (`{prefix}{seq:7}`, grow, epoch 0, scope key `''`).

```mermaid
flowchart LR
  doc["format document<br/>{template, overflow, time_zone, fields}"] -->|format.schema.json| P[ParseFormat]
  P --> CF[CompileFormat]
  CF -->|"*FormatError 422<br/>number_format_invalid<br/>number_format_prefix_required"| X((refused))
  CF --> C[Compiled snapshot]
  C -->|"Bind(record data)<br/>one code per field token"| C
  C --> R["RenderParts (Go, gaps path)<br/>date digits from the scope key"]
  C --> S["SQL (gapless path)<br/>literals and patterns as bound args"]
  C --> Q["Scope (allocation statement)<br/>key prefix, to_char patterns, period unit"]
  C --> K["ScopeKeyAt(datePart)<br/>e&lt;epoch&gt;|d:&lt;digits&gt;|f:&lt;code&gt;"]
  C --> D["Disjoint(a, b, prefix)<br/>HeadOf(prefix): head + next set"]
```

## Order of checks in `CompileFormat`

1. Overflow is `grow` or `refuse`.
2. Lexing: literal runs of `[A-Z0-9_/.-]` (at most 16 characters each) and the tokens `{prefix}`, `{yyyy}`, `{yy}`, `{MM}`, `{dd}`, `{seq:N}` (canonical N from 1 to 12) and `{field:<key>}` (key `^[a-z][a-z0-9_]{1,40}$`, a property key). Any other character or token fails here, so a quote, `;`, `\`, `$` or space never reaches a `Compiled`.
3. The leading-`{prefix}` rule: `number_format_prefix_required` (so `{prefix}{field:…}` is refused).
4. A second `{prefix}`, `{seq:N}` or `{field:<key>}` of the same key: `number_format_invalid`.
5. Two field tokens need a literal `_ - / .` between them, under either overflow: codes are 1 to 10 characters, so `{field:a}{field:b}` renders `ABC` for both `(A, BC)` and `(AB, C)`, two scopes whose counters both start at 1.
6. Grow (E2) is ambiguous when a digit or a field code touches `{seq:N}`, before or after it, or when a field token is followed by anything but a literal starting with `_ - / .`.
7. The longest rendering is at most 64 characters. It counts a 6-letter prefix, a 10-character code per field token, and under grow a 19-digit counter.
8. Field mappings: one non-empty mapping per field token and no other, every code `^[A-Z0-9]{1,10}$` (Field `/fields/<key>`), and the product of each token's **distinct codes** at most 1,000 (`Rule: cardinality`, §4.3). Values sharing a code share a counter.
9. `time_zone` is empty (the tenant's setting) or a name `time.LoadLocation` knows (`time/tzdata` is embedded). `Local` is refused.

A document the JSON Schema refuses names one pointer, chosen deterministically: the deepest failing location, then the smallest in byte order (the validator collects sibling errors in map order). The schema uses no `propertyNames`, whose errors carry the wrong location; `fields` keys and mapped values are checked in Go with exact pointers.

`Position` is the 0-based byte offset of the offending token, or `-1` when the error is not about one position. `Reason` is fixed text and never echoes the input.

## Invariants

- **Every method re-checks the snapshot.** `RenderAt`, `RenderParts`, `SQL`, `Scope`, `DatePartOf`, `ScopeKeyAt`, `DatePart`, `LiteralHead` and `Disjoint` first recompile `Head{seq:N}Tail` and require the same scope parts and hash, and epoch 0 if and only if it is the default. An edited snapshot fails with `ErrInvalidCompiled`, or `Disjoint` returns false.
- **Literal text never enters SQL text.** `SQL` appends each literal run, and each date part's `to_char` pattern, to `args` and refers to it as `$n::text`. Under `refuse` it renders NULL past the width (the INSERT then fails on `records.number NOT NULL`, and the caller, which knows the value, reports `ErrNumberSpaceExhausted` through `Fits`).
- **The allocation computes dates in SQL (A7, TICK-674).** `Scope` is what the upsert needs: the key prefix (`''`, `e<epoch>` or `e<epoch>|d:`), one `to_char` pattern per date token (`YYYY`, `YY`, `MM`, `DD`, each in its own call so adjacent tokens never merge), the `date_trunc` unit of `period_end`, and the format's zone. `period_end` is set only when the key names a closed period (a year, a year and month, or a full date); a key a later period reuses (`{MM}` without a year, `{dd}` without a month) gets NULL, so it is never purged and its counter continues rather than restarting on an issued number. `DatePartOf` checks a key PostgreSQL returned against the format, and `RenderParts` renders from its digits.
- **The scope key holds only the epoch number and date digits:** `''` for epoch 0, `e<epoch>` otherwise, and `e<epoch>|d:<digits>` when the format has date parts. It is at most 128 characters, and no tenant text can reach it.
- **`CompiledSHA256`** is the SHA-256 of the fixed-order JSON `{"scope_parts","head","width","tail","overflow"}`, never the field mappings: the epoch is the identity of the compiled template (ADR-005 §3.3), so adding, changing or dropping a code keeps the epoch and its counters (a type can gain a branch). A mapping change cannot repeat a number: the scope key and the number both carry the code, and the separator and width rules make it readable back out of the number. `check` still validates the mapping. Golden tests pin the hash.
- **Field tokens bind per create.** The stored snapshot is read and checked unbound (`Verify`, never `Scope`). The snapshot holds the mapping; `Bind(data)` takes the record's codes (after defaults and validation) and the bound format scopes and renders. An unbound field format refuses with `ErrUnbound`; a value with no code is `ErrFieldUnmapped`, a 500, because the type publish refuses an enum value without a code. Codes enter SQL as bound parameters, and the scope key gains `|f:<code>` per token after the date part (`e1|d:2611|f:BLR`; field-only `e1|f:BLR`, `period_end` NULL, never purged).
- **`Disjoint` is sound.** It returns true only when the literal heads differ, or when the longer head continues with a character outside the set of the shorter template's next token: digits after a date part or `{seq:N}`, `[A-Z0-9]` after a field token (N1). `numbering_epochs` stores only the head text, so the publish compares a stored head as if a code followed it, and reads the epoch's snapshot for its real set only when that refuses. `TestDisjointProperty` (fixed seed, 300 templates, about 45k pairs) and `FuzzDisjoint` (its seed corpus runs in CI) check that no rendering of one epoch matches the other's pattern.

## Type publish rules for field tokens (`internal/entitytypes`)

At every publish of a type whose new version links a format with field tokens (so a shared format is checked per type, and a publish that keeps the link is re-checked), each token's property must be, in this order: in the schema's `required`; `x-nava-immutable`; an `enum` of strings, every one mapped; not named by any field mask and not secret. A failure is `*FieldTokenError` and a 422 `number_format_invalid` at `/definition/schema/properties/<key>` with the rule (`required`, `immutable`, `enum`, `masked`). The masked rule is conservative: any mask on the property refuses it, because a mask's read subject cannot name every reader. Re-checking on a mask change is P6-15.
