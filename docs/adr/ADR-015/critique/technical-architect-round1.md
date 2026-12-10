<!-- TICK-1457 comment 01a25f56-f181-7b6e-b720-1105f1982785 -->

**Technical critique, round 1: option B is sound, but four items block. Each has a small fix, and none needs a spike or CPU slot.** Checked against `c9acda9ad`; small desk checks on the real code back items 2 and 3 and the validation note.

**Your two questions**
- **D4 on every write path:** it holds, except when the category field has a default (item 1).
- **Is D12 the only cache keyed on definition content?** Yes. But other code reads the schema directly and would miss categories (item 3).

## Blocking

**1. A default on the category field breaks D4 and D7.**
- **Old tickets:** an admin defaults `category` to Hardware. A user edits only the title of an old ticket that has no category. The save applies the default (`pipeline.go:1026`), so the ticket enters Hardware and fails with 422 on `device_model`. CI-7 says that edit must succeed.
- **Hidden category:** a user who cannot read `category` creates a ticket and gets 422 naming `device_model`. Sending it is also refused, so they can never create one, and the error reveals the category.
- **Fix:** refuse a default on the category field in v1. The backfill then never changes a category, so the exception in §4.3 goes away. A form can still preselect one.

**2. The audit timeline reveals a hidden category (D7).** Audit masking hides values but keeps field names (`internal/audit/read/mask.go`). With `category`, `device_model` and `app_name` all masked, a Hardware → Software move shows:
```json
[{"op":"replace","path":"/category","value":{"redacted":"mask"}},
 {"op":"remove","path":"/device_model"},
 {"op":"add","path":"/app_name","value":{"redacted":"mask"}}]
```
- **Fix:** for these callers, replace each change to a category field with the existing `{"redacted":"op"}`. This changes ADR-004 R7, so it needs an amendment there.
- `ReadMasks` has its own query, separate from the policy read. D7 must cover it too, and CI-4 must test the timeline and the export.

**3. Publish checks and audit read only `schema`, so they miss categories.**

| Code | What goes wrong |
|---|---|
| `versionMembers` (`entitytypes/audit.go:112`) | A category-only publish is missing from the audit diff and checksum (I4) |
| `DefinitionMasker`, `SecretPaths`, `CheckSchemaSecrets`, `CheckSchemaSecretRequired` | A secret category field is not treated as secret |
| `schemaProperties` (`server/access.go:380`) | A mask on a category field is refused as unknown |
| `SecretProperties`, `PropertyTypes`, `Filterable`, `CheckLayout` | Wrong secrets, filters, capabilities and layout checks. Workflow publish refuses a step that sets `device_model` |
| `CheckStorable` | A NUL character in a category is not caught |

- **Fix:** list these in the ADR, and forbid secret markers on category fields in v1. Nothing is lost: the pipeline already refuses to store a secret field's value.

**4. D2 and D10 conflict.** D2 lets two categories give one field name different enums, titles or lengths. D10's `form_schema` can hold only one version of it, so one category's form is wrong.
- **Fix:** a shared name must have an identical definition; only `required` may differ. This also removes the Postgres reviewer's value-loss case, because a shared value is then always valid in both.

## Non-blocking

| # | Issue | Change |
|---|---|---|
| D1 | The RFC does not say how the two schemas combine. `allOf` fails: every type must set `additionalProperties: false`, so `device_model` is refused. | Merge each category's fields into the shared `properties`, then run all of `Compile`'s checks on the result. I tested the merge; it validates. |
| D5 | If the caller sends a field that also has a set-aside value, the old copy remains. | Delete the set-aside copy whenever that field is written. |
| D6 | During a rolling deploy, an old server publishes without `categories` (dropping them) and refuses saves on tickets with category fields. | Allow categories only once every API and worker runs the new build. |
| D8 | A user who can neither read nor write a required field can never move a ticket into that category. | Record it as intended. |
| D10 | `form_schema` cannot say a field is required in only one category. | Clients read that from `categories`. |
| R4 | The cache holds up to 512 definitions, so up to 25,600 validators. | Compile a category's validator on first use. |
| R5 | The audit timeline does not load definitions today, so D7 adds a query there. | Correct R5's wording. |

## Confirmed sound
- **D4:** all record data changes go through three validation points in the pipeline: create, update and backfill (`pipeline.go:842`, `1032`, `1171`). Workflow writes use the same ones. Comments and the search-slot fill do not touch ticket data.
- **D5:** history records the move, because audit diffs are built from `data`. At-commit creates are unaffected.
- **D9:** the search trigger skips fields a ticket lacks, as stated.
- **D10:** the v1 widget's show rule works on one category or several, and it does not submit hidden fields.
- **D12:** needed, and enough for caching.

RESULT: DONE
VERDICT: CHANGES
