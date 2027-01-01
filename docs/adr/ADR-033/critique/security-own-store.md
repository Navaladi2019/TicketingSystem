# Security & Multi-Tenancy Reviewer, review of "Using another store"

> Copied from TICK-1998, comment `01a2cfb3-1beb-7eb4-933c-0996e83e522b`, 2027-01-01.

**Security review of the "own store" part of ADR-033: two texts must change.** Neither is a tenant isolation gap: with an owner's store too, isolation comes from the database filter, D4 and D4a. I read the ADR and the RFC at `d2622ad4`; nothing was run.

**Your questions**

| Question | Answer |
|---|---|
| **Who can write or fake the pass record?** | No user or tenant: they can't choose object names or store settings. `nava-core`'s key and the store's administrator can. That is acceptable: `nava-core` enforces the gate itself, so faking the record gains an attacker nothing new. Purge's key can delete it, which only stops uploads |
| **Are the rights under `check/` right?** | Yes, but the suite proves them only there (S3) |
| **Is "really deletes" strong enough for the removal report?** | **No** (S1). The suite runs once, and the report would claim more than we know |
| **R17** | **Medium**, confirmed. Files could be lost, or stay after we report them deleted, but no tenant sees another's. Remove the †. Add to its trigger: "or a removal stopped by S1's check" |

**Blocking**

**S1 · The removal report can be false.** An owner passes the check and later turns on versioning. Removal then deletes every file, the listing is empty, and the report says the data is gone. The old versions are still there. Add to D15, and to "Delete" and "Proof" in RFC §6:

> "Before the first delete and again just before the final transaction, `nava-offboard` reads the bucket's versioning and lock settings. It continues only if versioning was never turned on (`Suspended` counts as on) and there is no lock. Otherwise it stops and names the setting. An answer that the store doesn't support the feature counts as off; 'access denied' or any other error stops it. The report says: 'Files: N objects deleted, the store's listing is empty, versioning and lock were off at <time>.' For a store we didn't deliver, it adds: 'We can't see a trash, snapshots or copies inside this store. Its owner is responsible for them.'"

ST-6 uses the same rule for `Suspended` and for errors.

**S2 · A failed check can leave the old pass in place.** The RFC removes the record by deleting it. If the store now refuses deletes, for example because of a new lock, the check fails but the record stays, and uploads continue. Replace "A failed run removes the record" in the ADR, and the matching sentence in RFC §4.2, with:

> "The record holds a result: `running`, `failed` or `passed`. A run first overwrites it with `running` using `nava-core`'s key, and reads it back. It ends with `passed` only if every rule passed, otherwise with `failed`. `nava-core` accepts only `passed`. Nothing depends on deleting the record. If it can't be overwritten, the command fails and tells the owner to switch attachments off."

Add to CI-14: "A store that passed and then refuses deletes: the next run fails, and new uploads get 501. Versioning turned on after a pass: tenant removal stops."

**Not blocking, with text**

| # | Problem | Text |
|---|---|---|
| **S3** | An owner's policy could let `nava-core` delete under `t/` but not under `check/`, and still pass | ST-3: "Runs under `check/<run id>/` and under `t/00000000-0000-0000-0000-000000000000/`, which no tenant uses. None of the four keys can change the bucket's policy, access list, versioning, lock or expiry rules." |
| **S4** | The check holds all four keys at once, and uses the removal key a second time, which is R9's trigger. I accept this | "`nava-files check` runs once on the operator's machine, or inside `files-init`. No running service gets its keys." R9: "Second use: `nava-files check`, accepted by Security." |
| **S5** | Copying the whole bucket to a new store behind the same address also copies the old pass | "Don't copy `check/`." |
| **S6** | After a power cut, a removed tenant's file can come back after its report | "`reconcile` after an unclean restart also covers removed tenants." |

With S1 and S2 in the ADR as written, I approve, and no further review by me is needed.

VERDICT: CHANGES (S1, S2)
RESULT: DONE
