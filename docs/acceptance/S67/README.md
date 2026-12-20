# S67 acceptance kit: suspend, reactivate and read a tenant's history

Story TICK-1488 · task TICK-1495 · design [ADR-016](../../adr/ADR-016-operator-tenant-management.md) D4, D8, D9, D10. Builds on S62 (the command), S63 (the list) and the operators' realm (TICK-1493). Operator reference: [`docs/operator/onboarding.md`](../../operator/onboarding.md).

**Result:** not yet run on a fresh stack. The workflow `acceptance-s67` runs `scripts/acceptance/s67.sh` on the story branch; its transcript goes to `fresh-stack-run.txt` and the result is entered here when it passes.

## What you can now do

Suspend a tenant with `nava-operator tenant suspend <id> --reason CODE`, typing one of its email domains. Its users are refused on their next request with 403 `tenant_suspended`. Reactivate it with `tenant reactivate <id> --reason CODE` and they are back on the same session, with all data unchanged. `tenant history <id>` shows who did it, when and why. A suspension raises the Prometheus alert `OperatorTenantSuspended`.

## Try it

From the repository root, with Docker, Go and Node.js:

```sh
make dev-ca
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh          # build, empty volumes, every service healthy
sh scripts/acceptance/s67.sh | tee docs/acceptance/S67/fresh-stack-run.txt   # ends with "s67: PASS"
```

The Bruno folder `S67` (`docs/acceptance/guide/bruno/S67/`) calls the two routes directly, with every refusal.

## The story's steps

The kit uses the seeded tenants A (`tenant-a.test`, user `admin@tenant-a.test`) and B (user `bob@tenant-b.test`).

| # | Step | How the kit checks it |
|---|---|---|
| 1 | Sign in to `nava-operator` with the password alone, or a wrong code: refused. With the right code: accepted | AC1: the token endpoint of the operators' realm refuses the password alone and a wrong code; the command exits 1 with a wrong code and 0 with the right one |
| 2 | Suspend A typing B's domain: refused, nothing changes. Type A's domain: suspended. An open session of A's user is refused on its next click. B notices nothing | AC2: exit 1 with `/confirm_domain`, A still active at the same version, A's session still works; then A's domain: suspended; A's token (taken before) answers 403 `tenant_suspended` with the fixed text; B's token answers 200 and B's data is unchanged |
| 3 | A workflow of A whose timer runs out while A is suspended does nothing | **Not scripted**, see Limits |
| 4 | Reactivate A: its user is back without signing in again, data unchanged | AC4: the command warns "Timers and deadlines kept running. Overdue steps will all fire now.", reactivates; the same A token answers 200; a fingerprint of A's data (entity types, records, groups, principals, domains) equals the one taken before |
| 5 | `tenant history <A>` shows who suspended and reactivated it, when and why. The Prometheus Alerts page showed the suspension | AC5: both changes with their reasons, references and `operator:` actor, exactly two such entries in `platform_audit_log` (the refusal wrote none); `OperatorTenantSuspended` is firing in Prometheus |
| 6 | A tenant's admin who tries any of this is refused | AC6: a tenant token on the state and history routes is 403; a tenant admin's operator sign-in is refused; B stays active |

The console's full-screen notice and the **Retry** button are TICK-1496's; this kit checks the API side (403 then 200 on the same session).

## Limits

- **Step 3 and the workflow half of step 4 are not scripted.** A held workflow needs a Temporal run of a tenant's workflow with a timer; the hold itself (`await_tenant_active`, ADR-016 D6) is tested in `internal/workflow/interp` (TICK-1490). To see it by hand: start a workflow of tenant A with a delay, suspend A, wait for the delay to pass, check that it did not move, reactivate A and check that it goes on within 5 minutes.
- **The alert is checked in Prometheus, not Alertmanager.** The local stack has none; the alert shows on the Prometheus Alerts page.
- **Timers keep running.** Reactivating makes every overdue step fire at once; the command says so before it asks.
