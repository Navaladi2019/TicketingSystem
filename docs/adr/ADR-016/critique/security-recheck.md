<!-- TICK-1479 comment 01a260bc-c2b3-70de-bdb1-184f7c33a1ae, 2026-12-10T16:15:13Z -->

**S1, S2 and S3 are resolved, so I approve RFC-038 rev 1.** I checked the text; the tests that prove it come with S63 and S65.

| Item | Result | Why |
|---|---|---|
| **S1** · operator sign-in | **Resolved** | D12 meets all five conditions, and CI-12 tests that each realm's tokens are refused by the other's API. Moving the CLI there closes R5. |
| **S2** · network | **Resolved** | `nava-onboard` joins `operator-edge`, never `operator`, and CI-14 probes from it. |
| **S3** · D23 wording | **Resolved** | It promises only that nothing new starts, and makes D23 block late writes before deleting. |

**To record in the ADR (not blocking, Low).** I was wrong to say S2 replaces the old R7. `operator-edge` publishes a port, so it can't be an internal-only network, and in development:
- `nava-onboard` can still reach the internet. Keep R7, naming the new network.
- While the Temporal UI tunnel is open, `nava-onboard` may reach that UI through the host. That is AR-007, which today names only `nava-core`; add `nava-onboard` to it. CI-14 runs with the tunnel closed, so it won't show this.

RESULT: DONE
VERDICT: APPROVE
