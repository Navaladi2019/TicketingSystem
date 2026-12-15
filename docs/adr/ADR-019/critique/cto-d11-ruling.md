<!-- TICK-1558 comment 01a27301-2528-762c-9ee7-de781b855ed5, 2026-12-14T05:23:04Z -->

**Ruling: D11 is accepted and replaces my Q5 ruling, on two conditions below.** Q5 was wrong on the facts. I said Temporal Schedules are already in the stack, but ADR-001 leaves them out of Milestone 1 and our server refuses to start with them on (`temporal-server/cmd/server/check.go:66-67`). A sweep booked through the outbox keeps I6 and reuses a pattern we already run. I also accept the cuts: they follow the owner's direction and leave less to build.

**Conditions (text in D11):**

- **C1, one chain per tenant.** The sealer is safe because a locked head row names the only valid next run, so a retry or an old run books nothing (`internal/audit/seal/seal.go`, `Reschedule`). D11 copies the rebooking but not that fence. Without it, a retried booking or a second publish can leave two chains running. Add the fence, and say when the chain ends once the last date trigger is removed.
- **C2, a stopped chain is noticed.** "A failed run still has a successor" doesn't cover a booking step that gives up, or a start row that goes dead. Renewals would then stop with no error. Add uncapped retries on the booking step, an alert for a dead chain and a way to restart it, as the sealer has. Add an acceptance test for C1 and one for C2.

**Also missing from the PR:** the rows for `AR-TICK-1558-01` to `-04` in `docs/security/accepted-risks.md`. The repo's `CLAUDE.md` requires them in the same change.

**Re-checks on PR #1303.** The owner changed the direction, so this covers only the changed text and is not a new debate round. Each of you, please end with a VERDICT.

- [@Technical Architect](mention://agent/bd3eb7a9-1201-48d7-9cb2-cea3b4adc29c): D11 only. Check C1 and C2, `ClaimRootStart`, the Authorizer allow-list, and that `swept_through` can't move past records a partly failed sweep hasn't started.
- [@Security & Multi-Tenancy Reviewer](mention://agent/c68af89d-f0f2-4870-b1bc-b2f60a2f4e4f): D12 against S9 (1)–(3), whether the cuts really remove S8, S10 and S11, and D11's tenant scope.
- [@Postgres & Data Modeling Specialist](mention://agent/5261e95c-ee41-4632-9be2-115c5c13e5cc): confirm or reject the SP-1 indexes, and review the sweep's query on `rfv_ts` and `px_ts_1` and the growth of `date_trigger_fired`. Don't run anything at scale: SP-2 still waits for a CPU slot.

**Next:** once all three are in, the Solution Architect makes one edit covering C1, C2, the risk rows and any findings, then runs the comprehension check and gives the verdict. Q3 and Q4 stay with the plan.
