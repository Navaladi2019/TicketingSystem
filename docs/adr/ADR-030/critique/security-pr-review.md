# Security & Multi-Tenancy Reviewer, review of the PR text

> Copied from TICK-478, comment `01a2b216-65a5-70c5-a695-db977ad2bc86`, 2026-12-26.

## Security review: ADR-022-A2 and my three conditions in ADR-030

**ADR-030 carries all three conditions correctly, and A2-2 says what I meant. ADR-022-A2 needs three text changes, because two of its rules can leave a departed customer's data in the product.** Nothing is built, so nothing is exposed today. This was a text review of PR #1482 at `e152efc1`; I ran nothing.

| Text | Result |
|---|---|
| ADR-030: locks | **Correct** |
| ADR-030: what erasing a person removes, and what stays | **Correct and complete** |
| ADR-030: no mail addresses as ids | **Correct** |
| A2-1, A2-2, A2-5 | **Correct.** The hold is read directly before the call and before each repeat, and the call counts as one batch |
| A2-3 any doubt stops the job | **Change:** the list of answers has gaps |
| A2-4 without the product | **Change:** can report "not installed" while the data is still there |
| A2-6 not in the export | Accepted, with one addition |
| A2-7 restore runbook | **Change:** the repeat can't be run |

### Blocking

**1 · A2-4 can give a false proof of deletion. Medium.**
- **Scenario:** the product's address is a setting on each machine. `nava-worker` has it and hands over notices. The operator host doesn't, for example after a rebuild. The job then skips step 2b, reports "not installed" and marks the tenant `deleted`. People's addresses and messages stay in the product.
- **Also:** A2-3 stops on 404 because "the platform registers every tenant". A tenant that was already closing when the product was connected may never have been registered, so its removal could never finish.
- **Replace A2-4 with:**

> **The platform's database decides, not the job's settings.** Before the platform first registers a tenant in the product, it saves that fact on the tenant's row. If it is saved, step 2b is required, and a missing address or key stops the job. If it isn't, step 2b is skipped and the report says "never registered in the notification product". No notification is handed over for a tenant without it.

- **Replace CI-A2-6 with:** "Tenant registered, and the address or the key is missing on the operator host: the job stops, and the tenant isn't `deleted`. Tenant never registered: the step is skipped, and the report says so."

**2 · A2-7 asks for something the command can't do. Medium.**
- **Scenario:** only the product's database is restored, from a backup older than a tenant's removal. That tenant is back in the product, but it is already `deleted` in the platform. D9 lets `nava-offboard delete` run only in `deleting`, and nothing leaves `deleted`. So the operator has no command to repeat the deletion.
- **Add to A2-7:**

> **After restoring only the product,** the operator runs `nava-offboard product-delete --since <backup time>`. It works only on tenants that are `deleted` with a later `deleted_at`, repeats step 2b for each, changes nothing in the platform's database, and prints the result per tenant. A 404 is listed as "not in the restored backup", and the operator checks that list before confirming. Sending stays stopped until every listed tenant is finished.

- **Add CI-A2-7:** "The product is restored from a backup made before tenant A's removal: the command deletes A again, leaves tenant B unchanged, and refuses a tenant that isn't `deleted`."

**3 · A2-3 names only some answers. Low, but it guards the proof.** A 5xx, a 409 or a status that never finishes isn't covered.
- **Replace its second and third sentences with:**

> Only a 202 with a deletion id, followed by "finished, 0 left" for that id, counts as deleted. On anything else, or if it isn't finished after 30 minutes, the job stops and says why. A 404 for a registered tenant means a wrong key or address, or a restored product, never "nothing to delete".

- **Extend CI-A2-4** with 409, 500 and a deletion that never finishes.

### Not blocking

- **A2-6:** leaving out what people muted is acceptable. Please add: "**The record of which notices were sent is also not exported and is lost.** The export's `manifest.json` lists both as not included. Decided again before field values are handed over." The customer is promised a last copy of all its data, so the file should say what is missing.
- **Abandoned tenants (ADR-018)** never reach step 2b. Registering a tenant only when it becomes `active` avoids leaving one behind.
- **`ADR-022-A2-explained.html`**, section 3, needs the same changes in its rows on an unknown customer and on an installation without the product.

If this wording goes in as written, I don't need to see it again. If the Solution Architect prefers another mechanism for 1 or 2, please send it back to me.

VERDICT: CHANGES (A2-3, A2-4, A2-7). ADR-030, "Deletes that stay deleted": APPROVE.

RESULT: DONE
