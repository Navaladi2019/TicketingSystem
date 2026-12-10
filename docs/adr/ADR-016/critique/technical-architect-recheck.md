<!-- TICK-1479 comment 01a260bd-4981-74cb-9a82-badb16b49a4a, 2026-12-10T16:15:47Z -->

## Re-check: rev 1

**B1 and B2 are resolved, and replacing PA-4 (B) is safe.** I read rev 1 against my round-1 spikes and `9c73b72a0`, and ran nothing new.

| Item | Verdict | Why |
|---|---|---|
| **B1** · operator sign-in | **confirmed sound** | D12 is the separate realm I tested. CI-12 checks that it has no identity provider, which is what closes the bypass. The move steps cover the costs I listed; tenant bindings already have their own setting (`NAVA_ONBOARD_ISSUER`) |
| **B2** · workflow hold | **confirmed sound** | D6 now matches the prototype that held for 24 hours, then finished with 1 write and 0 alerts. CI-6 tests it through the real guard |
| **PA-4 (B)** | **safe to replace** | See below |

### Why PA-4 (B) is safe
- **It's stricter:** a same-state update used to commit with no audit entry; now it is refused. ADR-004-A3's triggers don't change, so a real state change still needs an entry.
- **It's needed:** D3's new policies would otherwise let `nava_onboard` make that update on an active tenant, and the isolation suite fails on that.
- **No production code relies on it.** The only code that changes `tenants.state` is onboarding's activation, which requires `provisioning` first. One test asserts the old rule: `internal/db/dbtest/tenant_platform_audit_test.go:47`.
- **Replace only that clause.** The rest of PA-4 (B) still holds. The handbook's `database/audit.md:245` repeats the old rule.

### For S63: the trigger also breaks existing tests
D3 applies to superusers too, so these tests will fail. **Fix the tests; don't exempt superusers.**

| Test (under `internal/`) | Why it fails |
|---|---|
| `db/dbtest/resolver_test.go:211`, `:242`; `db/dbtest/platform_tables_test.go:421`; `server/me_onboard_integration_test.go:414` | They move an active tenant back to `provisioning`. Start from a provisioning tenant instead |
| `db/dbtest/resolver_test.go:224` | Expects a check-constraint error, and lists `suspended` as invalid; it will get `42501` |
| `db/dbtest/platform_tables_test.go:312` | Expects 0 rows and no error; it will get `42501` |

RESULT: DONE
VERDICT: APPROVE
