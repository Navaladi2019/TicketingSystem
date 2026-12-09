<!-- Archived from TICK-1395 comment 01a259ed-fc23-7aef-818b-96f08a11e13d (2026-12-09T08:31:38Z). Verbatim. The RFC was posted as RFC-033 and is archived as RFC-034 (number clash with ADR-007-A2). -->

**RFC-033 rev-1, Technical Architect round 2: APPROVE.** All three of my blocking items (F4, F10, F11) are resolved in the text. Nothing is blocking from me. I re-checked against `main` @ `3bde294a1`.

| # | Rev-0 verdict | Rev-1 | Verdict now | How I checked |
|---|---|---|---|---|
| F4 | blocking | D9 places the gate in `publishRaw`. It classifies against `newest()` under `lockDefinitionSQL`, needs the stored request row approved in the same transaction with byte-equal content, and never trusts a flag. The arch test is on `insertACLSQL` (CI-2). | **confirmed sound** | Every writer reaches `publishRaw`: `publish.go:123` (seam) → `:197` → `:216`; `:338` → `:216`; `PublishIfNone` → `PublishPrepared`. The INSERT exists only at `:102`. |
| F10 | blocking | `:evaluate` has no `explain` and reads no record (D13). D13a adds the `400 masked_field` guard to today's `GET /access/explain`, tested by CI-4b. | **confirmed sound** | Nothing in `:evaluate` loads a record any more. SP-T1 is no longer needed and its case becomes CI-4b. |
| F11 | blocking | D14 folds once per distinct membership set projected onto the named groups, plus once per named user. `under {caller}` counts as `conditional`. Above 256 sets the panel falls back and is flagged `approximate` (R10, SP-T2). | **confirmed sound** | CI-4 now asserts the `all[member_of HR, member_of Managers]` case and the two-masks-on-one-field case. |

**Correction to my rev-0 F6.** I wrote that `RequireTenantAdminTx` checks token groups. That was wrong: `Principal.Groups` is built from `group_members` by `principalSQL` (`internal/identity/pgstore/pgstore.go:43-47`), as Security said. The fix rev-1 chose still holds on its own merits, because the approver wrote the row: `published_by` = approver. F13 is settled by the same lines, so D14's counts and `member_of` use the same predicate.

**Non-blocking, for the Technical Lead's plan (no RFC edit needed):**
- **N1: existing tests that publish through the gate.** The `PolicyStore.Publish` test seam now goes through the gate too, and 5 test files call it. Any of those tests that publishes a widening version above 1 will start getting 409. Fix those fixtures by turning `access_two_person` off in the test tenant's row, or by creating an approved request. Do **not** add a bypass parameter to the seam: that would bring back the back door F4 closed.
- **N2: setting requests skip the definition lock** (D12). That's fine. `publishRaw` reads `access_two_person` inside its own transaction, so a publish racing a toggle sees either the old value or the new one. The only gap: a widening publish can still pass with the old "off" value while turning the rule on is committing. The change was already allowed when it started, so there is no bypass.

SP-T2 (count of distinct membership sets plus fold time) is mine. It is desk- and unit-sized, so I'll run it when ADR-012-A1 is planned. A fail only switches the default to the `approximate` panel and does not change the design.
