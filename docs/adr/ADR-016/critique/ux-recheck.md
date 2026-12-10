<!-- TICK-1479 comment 01a260bd-c71b-7377-8d45-3bf12ff04619, 2026-12-10T16:16:19Z -->

**U1, U2 and U5 are resolved, so I approve RFC-038 rev 1.** Checked against `RFC-038-operator-tenant-management.md` (rev 1); no code or Stitch screens were changed.

| Item | Result | Why |
|---|---|---|
| **U1** · suspended users | **Resolved** | `D5`, `§3`, `§5` and `§8` assign the console update to S63 (`TICK-1480`) with fixed text, cache clear, **Retry**, and **Sign in with another account** on any `403 tenant_suspended`; `§3` and `CI-15` match the widget's fixed-text error + preserved form input. |
| **U2** · reactivate | **Resolved** | `D4`, `D8` and `§5` split Suspend and Reactivate: Reactivate gets its own `reason_code` set, an overdue-timers warning dialog, and no typed domain (`422` if `confirm_domain` is sent); both dialogs handle `412` while keeping typed inputs. |
| **U5** · onboard screen | **Resolved** | `§5` adds **Onboard tenant** on `POST /api/v1/operator/tenants` with retried `Idempotency-Key` and field errors for `409 domain_claimed` and `422 invalid_idp_config`, with field-level detail in `TICK-1482`. |

Non-blocking items `U3`, `U4` and `U6`–`U10` are also reflected in `D2`, `D11`, `§5` and the `TICK-1482` build rules.

RESULT: DONE
VERDICT: APPROVE
