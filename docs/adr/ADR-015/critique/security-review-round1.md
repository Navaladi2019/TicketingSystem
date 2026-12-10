<!-- TICK-1457 comment 01a25f57-75ed-7535-b04e-d38eadda7777 -->

**Security review of RFC-037, round 1: option B is sound, but five points need fixing before the ADR.** I found no way for one tenant to read another's data, provided D12 ships. All five are same-tenant leaks or missing checks in the design; nothing is exploitable on `main` today.

## Blocking

| # | Severity | Problem | Smallest fix |
|---|---|---|---|
| **S1 · D7** | Medium | **The audit log reveals a hidden category.** An auditor who may not read the category opens the audit log or an export. Masking hides values but keeps field names, and a removed field isn't redacted at all. I ran `MaskDiff` on `main`: `remove /device_model` came back unchanged, so the ticket was Hardware. `GET /records/…/history` omits masked fields, so it is fine once S2 is done. | If the reader cannot read the selector, redact the whole diff of any entry that touches a category field. Add the audit log and export to CI-4. |
| **S2 · D7** | High | **"Applied when the policy is read" misses two of three places.** `ACL.ReadMasks` (history and audit) reads all types' masks with no definition, so R5's "already read" is wrong there. `ExplainAccess` calls `PolicyStore.Current` directly. If either is missed, hidden fields show. | Name all three in D7 and fail closed if the definition can't be read. For each read mask on the selector, add a mask on every category field with that subject for read and write. Keep these out of `PolicyStore.Newest`, or an admin's GET then PUT would save them. |
| **S3 · D8** | Medium | **D8 misses values that are kept.** Two categories share a field name but allow different values (D2). A caller who cannot read that field changes category: 200 if the hidden value is valid in the new category, 422 if not. | Reword: a required field the caller cannot read and did not send counts as missing, **wherever its value is**. Extend CI-5. |
| **S4 · D2** | High | **Secret category fields are not protected.** The audit masker (`definition_masker.go:52`) and the secret-required check read only `schema`. A secret marked in a category would be shown in the audit log. | Ban `x-nava-secret` and `writeOnly` on category fields (D3). A ticket may not hold a secret value anyway. |
| **S5 · D1** | High | **D1 does not say category schemas get the existing safety checks:** nesting depth, duplicate keys, `$ref` rules, no network or file loading. They are tenant-written input. | Build each category's check by running shared + category properties through `metadata.Compile`, with a fresh compiler each time. |

## Non-blocking, but record in the ADR

- **D12 is right, and worse than stated.** If D7 takes its field list from the cached definition, a wrong cache hit would also drop tenant A's masks because of tenant B. Add a test that fails when any new `metadata.Definition` field is missing from `compileKey`. Every query that loads a definition must select `categories`, or the type silently loads with none.
- **D5 lets a user blank a field they may not write (Medium).** Changing category removes it from the ticket, and changing back can restore an outdated `approved: true`. Accept this as a risk; the control is a write mask on the selector. Say in the audit entry that the server made the move.
- **D5 "loses nothing" is not always true.** With a shared field name, the new category's value can overwrite the set-aside one. Store set-aside values per category.
- **Masks on category fields are refused today.** `schemaProperties` (`access.go:380`) knows only `schema`, so the admin gets a 422.
- **Publishing categories is not audited.** `versionMembers` (`entitytypes/audit.go:112`) must include `categories`. Check that this leaves existing `content_sha256` values valid.

## Your questions

1. **Do D7 and D8 close every path?** Not yet: S1, S2 and S3. Lists and filters, capabilities and writes are covered.
2. **Set-aside values in erasure?** Yes. They are personal data nobody can see or delete through the API. Any erasure must clear `dormant_data` as well as the audit diffs. Make that a condition of the erasure work (Epic 30) and R2's trigger.
3. **In exports?** Include them in a data-subject export, marked as set aside. Leave them out of ordinary record exports. The audit export needs no change, because its diffs already hold them.
4. **Column or side table?** For security, the column: it inherits row-level security and is deleted with the row. Keep it out of `store.Record`, so no API or workflow reads it by accident.

## Tests to add to §8

| # | Test |
|---|---|
| CI-10 | Auditor without the selector: category change and create, through audit log and export; no category field name appears |
| CI-11 | Shared field name, different enums, unreadable value: same response whether valid or not |
| CI-12 | Category schema with a secret marker, remote `$ref`, duplicate key or excess depth: 422, nothing written |
| CI-13 | CI-1 in both orders, plus: tenant B's publish never changes tenant A's masked fields |

No tests committed, because the feature does not exist yet.

VERDICT: CHANGES
RESULT: DONE
