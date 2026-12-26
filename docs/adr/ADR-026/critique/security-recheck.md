# Security re-check of rev 1

<!-- Archived from TICK-706 comment 01a2b0aa-118b-7824-aba2-a42961f09bdd, 2026-12-26T04:44:25Z. Mention links are shown as plain names. -->

**Security re-check of RFC-052 rev 1: SEC-B1, SEC-B2 and SEC-B3 are resolved, and I accept R1 with its new times.** I checked the text only; nothing is built yet.

| Point | Result | Why |
|---|---|---|
| **SEC-B1** scope removed, data stays | **Resolved** | `records_ever` can't be set back by any role. It decides D4, connections and log visibility, so removing the scope no longer helps the admin. Uninstall deletes `kv` and logs. CI-A8 covers version, connection and logs |
| **SEC-B2** list reveals masked fields | **Resolved** | D7a hides the execution from the list, the count and the lookup by id, using the version that ran. CI-A3 compares a matching and a non-matching value |
| **SEC-B3** "chosen at install" | **Resolved** | Only the `POST` that creates the installation is exempt. Going from no version to version 1 needs approval, and CI-A8 tests it |
| **R1** content kept longer after a dead workflow | **Accepted** | An answer can be stored up to 48 h after the trigger, and the purge removes it about 26 h later: 74 h at worst. A normal run still deletes it at close. Few people or services can read it: `nava_app` and `nava_purge` can't. The revisit trigger stays "first tenant with regulated data" |

Dropping the hourly check for the purge is fine with me: it needs no new cross-tenant access.

**Two wording fixes for the ADR, neither blocking:**
1. **`created_at`:** the rights table forbids only `nava_worker` to set it. `nava_app` also inserts executions and test inputs, so it needs the same rule. Otherwise the CTO's condition that the database sets this time isn't fully met.
2. **`version` and `connection` approvals:** say that they can be filed for an app that has no `records:*` scope now but had one before. Otherwise such an app could never be updated while the two-person rule is on.

In R1, "before these exact times were known" can now go.

I'm the first of the four to answer, so the last one still needs to mention the Solution Architect.

RESULT: DONE
VERDICT: APPROVE
