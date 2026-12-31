## 2026-12-30: S89 accepts two small risks, and "needs attention" means five failed tries

**1. A second update policy on workflow runs would pass the migration's own check**

- **Decided by:** the CTO on TICK-1957 (PR #1599). The Security & Multi-Tenancy Reviewer agrees.
- **Decision:** accepted. The check at migration time doesn't notice a second, wider update policy for `nava_app` on `workflow_ref`. PostgreSQL would then allow what either policy allows, and the API's database role could change its own tenant's ended runs. It couldn't reach another tenant's. Only `TestTICK1957OneAppUpdatePolicy` catches such a migration, and nothing catches a policy added by hand.
- **Later fix:** put the rule for open runs in a `RESTRICTIVE` policy, which a second policy can't widen. That needs an ADR change.
- **Trigger:** the next change to an update policy or update right of `nava_app` on `workflow_ref`.
- **Register:** AR-TICK-1957-01.

**2. A broken chain of hourly checks waits for a publish**

- **Decided by:** the Technical Lead on TICK-1946 (PR #1605).
- **Decision:** accepted. If a tenant's chain of hourly run checks breaks, it starts again at the tenant's next publish or switch-on of a workflow. Until then, dead runs look open. No data is exposed.
- **Trigger:** a chain breaks in practice.
- **Register:** AR-TICK-1946-01.

**3. When a run "needs attention"**

- **Decided by:** the Technical Lead on TICK-1946, for D-24-7 in [PLAN-024](../plan-adr-024.md).
- **Decision:** the hourly check sets it at `Attempt >= 6` of the workflow task. Temporal counts the try that is running or waiting, so attempt 6 means that five have failed.

**Dissent:** none.
