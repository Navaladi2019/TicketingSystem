# Security & Multi-Tenancy Reviewer, round 1

> Copied from TICK-478, comment `01a2b18b-aab2-7d7d-9745-4126d944c6d2`, 2026-12-26. The RFC was numbered RFC-053 then; it is RFC-055 now, and ADR-027 became ADR-030.

## Critique, round 1: Security & Multi-Tenancy

**The two-level design is right, and one wide key is acceptable for R1. Four things must change first.** Nothing is built, so nothing is exploitable today. All four are cheap now, and expensive once a buyer has data.

I checked B2 and B3 on PostgreSQL 16.16 (functional only, no timing; SQL attached). Platform claims were checked against `main`.

### Blocking

**B1 · The sending key can read every inbox. High.**
- **Attack:** section 7 gives `nava-worker` a key "for sending" and `nava-core` one "for tokens". In section 8, creating a browser token needs only `send`. Whoever steals the worker's key calls `POST /v1/tenants/{any}/subscribers/{any}/tokens`, then `GET /v1/inbox`, for any person in any tenant.
- **Fix:** a separate `token` scope that can do nothing else. Add a table of which process holds which scope. The RFC names two keys, but suspending, erasing and offboarding also need `manage` and `erase`. For offboarding, keep that key on the operator host, like the `nava_offboard` credential (ADR-022 D14).
- **Test:** CI-N4, plus every scope against every operation.

**B2 · The database wall stops at the tenant. Medium.** Two ordinary coding mistakes get through it:

| Mistake | As written | With the fix |
|---|---|---|
| An inbox query forgets the person | Alice marks Bob's entry as read and gets its text back | 0 rows |
| Code sets the tenant without looking it up under the application first | Application 1 reads application 2's row | 0 rows |

- **Why it matters:** people in one tenant may see different fields, so the first mistake undoes D7. In a hosted service, the second shows one buyer's data to another.
- **Fix:** put `app_id` in every tenant row, key and foreign key, and test both ids in the policy. Serve browser routes with their own database role, with a restrictive policy on the person.
- **Test:** CI-N3 and CI-N4 also run the queries *without* their `WHERE`.

**B3 · Sign-in lookups and roles aren't designed. Medium.**
- **Gap:** a key or browser token must be found before any application or tenant is known. Under forced RLS that lookup returns 0 rows. The usual shortcut is a `SECURITY DEFINER` function or a role that bypasses RLS, and P1 to P6 forbid neither. Topics and keys belong to an application, not a tenant, so P1 doesn't cover them.
- **Fix:**
  - A SELECT-only policy that matches the hash of the presented key or token. This worked in my check without a definer function.
  - A new **P7**, copying ADR-001 I3: no superuser, `BYPASSRLS`, ownership, role membership or `SECURITY DEFINER` for runtime roles.
  - P1 extended to application-level tables.
  - A list of the five roles with their columns and policies, especially the scheduler and purge roles that see across tenants.

**B4 · An erased person or recalled subject can come back. High.**
- **Scenario:** a handover is waiting to be retried. The person is erased, and the product reports 0 rows left. Then the retry runs `PUT …/subscribers/{s}` and `POST …/events`. The address and text are stored again, and a mail goes out. The version check can't help, because its row was deleted. The same happens with a recalled ticket. Only tenants have protection (410).
- **Second gap:** a worker may already hold the address in memory when the delete commits, so "0 rows left" can be reported before the mail leaves.
- **Fix:**
  - Keep a marker with no address or text: a hash of the host's id, plus the last version. For a person, keep it until the tenant is deleted. For a subject, keep it longer than the 30-day event limit.
  - Late calls get a definite refusal for that person only.
  - A delete isn't finished while a delivery is `claimed` or `committing`.
- **Test:** CI-N11 with a late handover for a person and for a subject, and a delete during a send.

### Your questions

**Q4 / NR1: one key or one per tenant?** One application key per scope for R1, once B1 is fixed.
- **Why not one per tenant now:** `nava-worker` would hold all of them, so stealing its secrets still gives every tenant.
- **Do now:** give the key row an optional `tenant_id`, enforced in the database. A host that runs one process per tenant can then use narrow keys without a migration.
- **What remains (NR1):** a stolen `send` key can send false notices and change a person's address, so later mails go to the attacker. Limit it with a send cap per application, a log entry for each address change and token (ids only), and immediate revocation.

**Is a link and a number the right limit?** Yes, with two conditions. "What happened" comes from a fixed list, and each item is allowed only for people who may see that event: a customer must never read "internal note added". The link carries no token and opens a page that checks rights again.

| | Installed | Hosted |
|---|---|---|
| **D4 wall** | Sound after B2 and B3 | Same, but `app_id` in every row is then the wall between buyers |
| **One key per application** | Accept | Accept; a key never spans applications |
| **Mail account** | One per installation is fine | Needs an account and allowed sender per application, or one buyer can send as another |
| **Fair turns** | Per tenant is enough | Also per application, or a buyer with 10,000 tenants takes most turns |

### Non-blocking: record in the ADR

| # | Severity | Point |
|---|---|---|
| N1 | Medium | **Restoring a backup** brings erased people back and can resend mail that already went out. Start `work` paused after a restore, expire what was waiting, and repeat later erasures and tenant deletes. ADR-022's restore runbook must include the product |
| N2 | Medium | **Links in the inbox component:** allow only `https` and relative links, checked by the API and the component. Otherwise a `javascript:` link could run in a host's page. Show all text as text, never HTML |
| N3 | Medium | **The platform's proxy** forwards only the `/v1/inbox` routes and drops cookies. Better: serve browser and server routes on separate ports |
| N4 | Low | `nava-core` takes tenant and person for a token only from the validated sign-in, never from the request. Add this to CI-N13 |
| N5 | Low | On a shared PostgreSQL server, revoke `CONNECT` from `PUBLIC` on both databases |
| N6 | Low | Store browser tokens as hashes; never put one in a URL. Test line breaks in addresses and subjects |
| N7 | Low | NR4 and NR5 accepted for number and link only. Field values need a new review |

**Question for the revision:** ADR-022 D12 lets a legal hold win over erasure, but the product deletes inbox text after 30 days regardless. Does a hold cover the product? If the platform's own copy is enough, say so.

### Confirmed

- **D5:** 256 random bits stored as a hash is sound.
- **D6:** a token stored as a row ends at once when the person is disabled. The host's own sign-in tokens are rightly rejected.
- **D7:** no place for shared data is the right contract.
- **D11, D14:** templates without code, and mail passwords only from a file.
- **Offboarding:** after ADR-022 D9 step 2 is the right place, because the outbox rows and runs are gone by then.

**No CPU slot needed from me.** The policy changes in B2 affect the claim and inbox queries, so the digest speed test should use the final policies.

VERDICT: CHANGES (B1 to B4)

RESULT: DONE
