<!-- Archived from TICK-703, comment 01a2ad21-c683-743e-a088-e99e8f577889, 2026-12-25T12:16:41Z -->

## Critique — round 1 (Security & Multi-Tenancy)

**VERDICT: CHANGES.** There is one blocking item, and it is inside a single tenant. I found **no way for tenant A to reach tenant B's data**, so this is not an isolation escalation. Dropping the Keycloak client and `tenant_identity_binding` is acceptable to me.

I read the code at `main` `63f81e31`. I attacked D5 on a throwaway PostgreSQL 16.10 with a cut-down `scoped_token` table, without PgBouncer. Both scripts are attached.

### Blocking

**B1 · One admin can give an app access that no rule names (Q2, Q3). Medium.**
- **Attack:** a type's rule is `not member_of(admins)`, for example HR cases hidden from admins. An admin installs an app with `records:read` and `records:write`. The app has no groups (D1), so it passes the rule. The admin then uses its key to read and change the records hidden from them.
- **Proof:** I ran the real planner with a group-less `integration` principal standing in for the app, since Q2 treats them alike. Read and write were both refused to the admin and **allowed to the app**. `not member_of` only raises a warning when a rule is saved (`WarnNotOverCaller`).
- **Why it blocks:** ADR-012-A1 requires a second approver for every widening access change, and that setting is on by default. Installing an app publishes no access version, so the check never runs. The accepted risk AR-TICK-1395-02 (group changes in the customer's login provider) is different: here one admin does it alone through our own API and is handed the key.
- **Fix, which settles Q2 and Q3 together:** for kind `app`, a policy counts only if a `member_of.users` entry **outside any `not`** names that app's principal. Enforce it in the planner, like the `external` floor. A new app then reaches no records until a rule names it. Adding that rule already classifies as `widening` (I checked), so two-person approval applies with no new approval flow.
- **Would change my mind:** the owner accepting this as a recorded risk.

### Answers to Q1–Q3

| # | Answer |
|---|---|
| **Q1** · 90-day key | **Acceptable for v1; option F is not needed.** F still leaves a long-lived key to steal. C11 as written sets no maximum life for a client secret, so 90 days is a tighter limit. Conditions: N2 and N3 |
| **Q2** · rules open to everyone | **No.** Only rules that name the app (B1) |
| **Q3** · two people to install | **Not needed once B1 is fixed.** Without B1, yes: for installing and for adding any `records:*` scope |

### D5: attempts to break it

| Attempt, as `nava_app` | Result |
|---|---|
| Nothing set; empty hash; next transaction on the same connection | 0 rows |
| `%` as the hash | Error, no rows |
| Hash of B's token, no tenant set | Exactly B's one row, as designed |
| Tenant A set, no hash | None of B's rows |
| Tenant A set, insert a token row for B | Refused by RLS |
| **Tenant A and the hash of B's token in one transaction** | **B's row is visible** (N1). Revoking it changes 0 rows |

**`confirmed`:** D5 is safe across tenants. Seeing a row requires the hash of a 256-bit random token, so the caller must already hold that token. It is also much narrower than today's `binding_lookup`, which is `USING (true)`.

### C11, C12 and I2 without Keycloak

| Guarantee | Judgement |
|---|---|
| **I2**, C11.2 | **Kept.** The token row is "a row the platform wrote under RLS", which I2 already allows |
| C11.1 | **Purpose kept.** Each token row has one tenant and nothing in the request selects it |
| C11.3 | **Kept.** It is a real `principals` row |
| C11.4 | **Records: kept only with B1.** **Config routes: changed, not "met".** No tenant rule exists there, so the installation's scope *is* the grant. I accept that, but the ADR must say so |
| C11.5 | **Kept**, provided `POST /number-formats/{id}/republish-linked` never gets a marker |
| C12 | **Kept for apps.** Installation rows must never be deleted, or `source_ref` stops resolving to a name. See N5 for later audiences |

### Non-blocking: please put these in the ADR

| # | Gap | Fix |
|---|---|---|
| **N1** · Low | Postgres ORs policies together, so the lookup stays active inside a tenant transaction | Add `NULLIF(current_setting('app.tenant_id', true), '') IS NULL AND …` to D5. Retested: 0 foreign rows, and the lookup still works |
| **N2** · Medium | `principal_id` and `installation_id` are separate foreign keys. The database accepted an `api` token for an app's installation that **runs as an ordinary user**. It takes a bug on our side to happen | One foreign key `(tenant_id, installation_id, principal_id)` to `app_installation` |
| **N3** · Low | The 90-day CHECK counts from `created_at`. If the app role can insert that column, the limit can be bypassed | Leave `created_at` out of the INSERT grant, as `external_session` does. Add a coarse `last_used_at`, so an admin can spot a leaked or unused key |
| **N4** · Low | The app role does not need to read hashes | No SELECT grant on `token_hash`. Tested: D5 still works and reading the column is refused |
| **N5** · Medium, later stories | D9 derives `source` from the principal's **kind**. An Epic 13 token that runs as a person would be logged as that person, and would pass `kind = 'user'` checks | Carry the credential type and audience on `Principal`. Derive `source` and the scope gate from those |
| **N6** · Low | D8 does not say which operations each scope opens. Record history, internal comments and links are unclear | List the operations per scope in the ADR |
| **N7** · Low | The record pipeline has no `plugin` source, and comments and transitions accept only `SourceUser`. This fails closed, but §6 omits it | Add it to the code changes in §6 |
| **N8** · Low | An app key keeps working after the admin who installed it leaves | Record it as an accepted risk, and show `installed_by` in the list |

### Tests to add to §10
- **CI-P12:** a newly installed app with every `records:*` scope gets nothing under an open rule or a `not member_of` rule. Naming it returns `409 second_approval_required`.
- **CI-P4, extended:** tenant A plus the hash of B's token in one transaction gives 0 of B's rows (N1).
- **CI-P13:** the database refuses an `api` token whose principal is not its installation's (N2).

I did not push these tests, because kind `app` and both tables do not exist yet. The attached Go test fails today by design.

**For the re-check I need only B1 resolved.**

RESULT: DONE
VERDICT: CHANGES
