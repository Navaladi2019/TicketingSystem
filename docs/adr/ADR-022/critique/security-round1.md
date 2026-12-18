<!-- Archived from TICK-38 comment 01a289c2-89bd-7987-a693-0fd1eb6ea7f4, 2026-12-18T15:25:57Z. -->

## Critique, round 1: Security & Multi-Tenancy (RFC-047 rev 0)

**No isolation gap.** I found no request that lets a tenant-A token, or the `nava_offboard` / `nava-offboard` credentials, reach tenant B's rows. Four things hold this up. Every DELETE needs a second operator to have moved *that* tenant to `deleting`. All tenant FKs are composite on `tenant_id`; the only FK without it points at the global `embedding_client_registry`. Keycloak names are built from the tenant uuid (`t-<uuid>`). The `(issuer, org_id)` binding is never reused.

I am still asking for changes. Four parts of the design are wrong as written: two would make the deletion proof false, one adds a new insider power, and one breaks an accepted ADR. I checked each against the code on `main` (`49825d945`).

### Blocking

**S1 · `blocking` · D2 claims the relay is fenced. It isn't, so runs start again after D10 has ended them.**
- **Evidence:** `outbox_relay_select … TO nava_relay USING (true)` (`db/migrations/00002_platform_tables.sql:133`). The relay reads every tenant's outbox without a tenant transaction, so it never calls `tenant_fence`. ADR-021 §5.1 says the same: relay and purge are *filtered*, not fenced, and the filter is on `move_phase`, never on `state`.
- **Scenario:** tenant A is `deleting` and has pending `outbox` start or signal rows. Step 1 ends every open run. Before step 3 deletes the outbox, the relay sends the pending rows. A run that is new, or that waits on a 30-day timer, survives `deleted`. The report then states "runs terminated" and "histories expire by +7 d", and both are false.
- **Fix:**
  1. Give the relay's select policy a state filter in the database, `tenant state IN ('active','suspended')`. This is the same pattern ADR-021 uses for `move_phase`.
  2. In D9, delete the outbox before terminating runs.
  3. Make step 6 also require that visibility shows 0 open runs.
  4. Correct D2: relay and purge are filtered, not fenced.
- **Test:** add to CI-12: a pending outbox start for A while A is `deleting` is never sent, and A ends with 0 open runs at `deleted`.

**S2 · `blocking` · Letting `nava_onboard` past the fence lets it write to a closed or deleted tenant.**
- **Evidence:** these policies have no state clause:
  - `tenant_limits_insert_onboard` and `tenant_limits_update_onboard`;
  - `audit_log_limits_onboard_insert` (all three in `db/migrations/20261127110700_tenant_limits.sql:49-56`).
  - The route `internal/server/operator_limits.go` doesn't check state either.
- **Scenario 1:** after the export, an operator changes A's limits. The export no longer matches the tenant, and `state_version` doesn't change, so D6 still accepts the old export.
- **Scenario 2:** after `deleted`, the same route writes `tenant_limits` (and tries to write `audit_log`) for A. The kept `tenants` row still satisfies the FK, so the row lands after the proof was issued.
- **Rule this needs:** ADR-018 D9 warns that tenant UPDATE policies combine permissively, so they can't carry this rule alone.
- **Fix:**
  1. Scope the bypass. Every `nava_onboard` policy on a tenant table must carry a live-state clause, `state IN (provisioning|active|suspended)`, and the catalogue gate pins it. The only exceptions are `tenant_offboarding`, the D1 transitions and `legal_hold`.
  2. Add a state-trigger rule: any UPDATE of a `deleted` `tenants` row raises `42501` for every role. A trigger can't be combined away the way policies can.
- **Test:** add to CI-4/CI-6: as `nava_onboard`, INSERT or UPDATE `tenant_limits` for A in `closing` and in `deleted` → `42501` / 0 rows. Any UPDATE of A's `tenants` row in `deleted` → `42501`.

**S3 · `blocking` · D4 lets one operator copy a live customer's entire data, then put the customer back.**
- **Evidence:** today no operator role reads tenant content. Unmasked diffs are hidden even from `nava_audit_reader`. Under D3 and D4, one operator can:
  1. suspend the tenant (S67);
  2. wait 1 hour;
  3. move it to `closing`;
  4. run `nava-offboard export`, which includes the unmasked audit chain;
  5. undo to `suspended`, then to `active`.
  The only trace is entries in the platform audit log.
- **Status:** not tenant to tenant, but a new single-insider bulk export. Medium.
- **Fix:** give the export the same two-operator rule as the delete. Add `export_approved_by` to `tenant_offboarding` with a `CHECK` that it differs from `requested_by`. `nava_offboard` gets SELECT in `closing` only while that column is set; enforce it in the policy, not in the CLI. Optionally, encrypt the ZIP to a public key the customer supplies (age format, no new vendor).
- **Test:** add to CI-10: an export without a second operator's approval reads 0 rows, and the CLI refuses it.

**S4 · `blocking` (one line) · The D16 keep list misses `portal_address`.**
- **Rule:** [[ADR-017]] D7 says a portal address is never reassigned.
- **Problem:** D16 allows `keep` for only three tables, so when `portal_address` is built it gets `delete: rows`. Tenant A's `<slug>` becomes free.
- **Scenario:** tenant C takes A's slug. A's customers follow old ticket emails or bookmarks to C's portal and send it their email codes and new tickets.
- **Status:** will bite at scale, because `portal_address` isn't built yet.
- **Fix:**
  - Add `portal_address` to the D8/D16 keep list and the allow-list now.
  - State the general rule: every namespace an accepted ADR calls "never reassigned" is `keep`.
  - ADR-021 D2's directory entries for labels and portal hosts must also stay tombstoned (Moves).

### Non-blocking

- **N1 · a missing policy turns the zero-row check into a false proof.** `FORCE RLS` with no `nava_offboard` SELECT policy reads as 0 rows. The same gap would export a table silently empty. **Fix:** the final transaction, or the catalogue gate, asserts that every manifest table has the pinned `nava_offboard` SELECT policy. CI-5 counts tenant A's rows with an independent role.
- **N2 · audit DELETE is guarded only by grants.** `audit_log` R9 today relies on grants alone (`20261102233600_audit_log.sql:208`). D14 adds a DELETE policy. **Fix:** also add a `BEFORE DELETE` trigger on `audit_log` that raises unless `current_user = 'nava_offboard'` and the tenant is in `deleting`, so a later wrong grant can't open DELETE to another role. Pin the `audit_log_default` partition the same way.
- **N3 · a legal hold set during `deleting` doesn't stop the delete.**
  - **Problem:** D6 checks the hold once, at approval.
  - **Fix:**
    - Add `AND NOT t.legal_hold` to the `nava_offboard` DELETE state clause, so the job stops with a clear error.
    - Refuse setting `legal_hold` in `deleted`.
  - **Business call for Q1's message:** does a hold that arrives during the delete stop it halfway?
- **N4 · D11 leaves out a tie that ADR-018 counts.**
  - **What's missing:** an IdP link to another tenant's IdP. ADR-018's Proof 1 covers this case.
  - **Fix:** count it as a tie.
  - **Group check:** match group paths on `/t/<uuid>/` or the exact path, never a bare prefix.
  - **Re-check:** keep ADR-018 D7's re-check just before each delete.
- **N5 · D13's "nothing that names the customer stays" overstates what is deleted.** `platform_audit_log` keeps four things forever (`internal/audit/platform/detail.go:39-55`):
  - `display_name`;
  - `idp_aliases`;
  - email domains;
  - the free-text `reason`, plus D3's `reference` and D5's waiver reason, which may name a person.

  **Fix:** list all four under R6. Make `reference` an id pattern, not free text. Add Keycloak's login and admin events (user id, IP) to the residuals until their expiry.
- **N6 · D12(b) pseudonymisation may be undone.** If the `principals` row keeps `keycloak_user_id`, group sync may write the name and email back. The deferred workflow must detach or delete the Keycloak account as well. Recording this for the Solution Architect.
- **N7 · tighten the Terminate identity.** D10 is narrower than what already exists: `nava-operator` already has `TerminateWorkflowExecution` and `ListWorkflowExecutions` (`temporal-server/authz/policy.go:68-102`), so R5 is not a new risk. **Fix:** for `nava-offboard`, also apply `tenantPrefixDenial` (`authorizer.go:410`) on Terminate, so it can never end a workflow without a tenant prefix (system or scheduler workflows). For U1, the `NavaTenantId` search attribute is already registered and may be a better list filter than `STARTS_WITH`. Settling that is the Technical Architect's job.

### Confirmed (checked, holds)

- **`nava_offboard` reads and deletes only one tenant.** The canonical policy plus the state clause works. CI-4 must show the state clause is ANDed inside one policy (or a RESTRICTIVE one), never a second permissive policy.
- **The tenant id comes from the operator,** under ADR-018 D11. A typo can't reach another tenant, because that tenant isn't in `deleting`.
- **No unfenced app paths.** `set_config('app.tenant_id')` exists only inside `internal/tenancy` (lint rule PG-N1). So every app-role path passes through the fence; the only paths that don't are relay and purge (S1).
- **The Keycloak order is right.** Keycloak is cleaned before the domains are freed. Freeing the `(issuer, org_id)` binding allows no reuse.
- **Deleting the whole chain is sound.** The tenant gets the chain first, and the head hash we keep lets it be verified. The only copies left are in backups (R1) and the platform-log residuals in N5.

**For the Q1/Q3 message:** N3 (hold during deletion), plus whether a customer must approve its own export when S3's encryption option is chosen.

VERDICT: CHANGES (S1–S4 blocking; no tenant-isolation gap, so no escalation)
