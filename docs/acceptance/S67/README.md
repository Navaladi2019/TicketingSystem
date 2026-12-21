# S67 acceptance kit: suspend, reactivate and read a tenant's history

Story TICK-1488 · task TICK-1495 · design [ADR-016](../../adr/ADR-016-operator-tenant-management.md) D4, D8, D9, D10. Builds on S62 (the command), S63 (the list) and the operators' realm (TICK-1493). Operator reference: [`docs/operator/onboarding.md`](../../operator/onboarding.md).

**Result: PASS** on a fresh stack in GitHub Actions on the story branch ([run 50813596087](https://github.com/Navaladi2019/TicketingSystem/actions/runs/50813596087), workflow `acceptance-s67`, PR #1403 at `f066d408f`): all six steps, 40 checks, the browser part included, transcript ending in `s67: PASS`. Transcript: [`fresh-stack-run.txt`](fresh-stack-run.txt).

## What you can now do

Suspend a tenant with `nava-operator tenant suspend <id> --reason CODE`, typing one of its email domains. Its users are refused on their next request with 403 `tenant_suspended`. Reactivate it with `tenant reactivate <id> --reason CODE` and they are back on the same session, with all data unchanged. `tenant history <id>` shows who did it, when and why. A suspension raises the Prometheus alert `OperatorTenantSuspended`.

## Try it

From the repository root, with Docker, Go and Node.js (the kit installs Playwright's Chromium):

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
| 2 | Suspend A typing B's domain: refused, nothing changes. Type A's domain: suspended. An open session of A's user is refused on its next click. B notices nothing | AC2: exit 1 with `/confirm_domain`, A still active at the same version, A's session still works; then A's domain: suspended; A's token (taken before) answers 403 `tenant_suspended` with the fixed text; B's token answers 200 and B's data is unchanged. In the browser: Alice (`alice@tenant-a.test`) is on her list of requests when A is suspended; her one click brings the full-screen notice with the server's text, and no data of A is left on the page; **Retry** while A is suspended keeps the notice; Bob opens his own request meanwhile |
| 3 | A workflow of A whose timer runs out while A is suspended does nothing | AC3: before the suspension the kit publishes a workflow in A and in B (a one-minute timer, then one write moving an incident from `new` to `in_progress`) and creates an incident in A. After A is suspended it creates one in B; B's runs to its write while A is suspended. Once A's timer has run out, A's incident is still `new` |
| 4 | Reactivate A: its user is back without signing in again, data unchanged | AC4: the command warns "Timers and deadlines kept running. Overdue steps will all fire now.", reactivates; the same A token answers 200 (signed in again, and said so, if its 300 s have run out); A's held incident moves to `in_progress` within 5 minutes and is written once; a fingerprint of A's data (every record in full, and the ids of its entity types, groups, principals and domains) equals the one taken before; the held incident, which the workflow moves, counts by its id only, and an incident raised before the workflow was published shows that a record's content is unchanged. In the browser: after the reactivation Alice presses **Retry** and gets the request she had clicked, then her list as it was, with no page load in between, so no sign-in page |
| 5 | `tenant history <A>` shows who suspended and reactivated it, when and why. The Prometheus Alerts page showed the suspension | AC5: both changes with their reasons, references and `operator:` actor, exactly two such entries in `platform_audit_log` (the refusal wrote none); `OperatorTenantSuspended` is firing in Prometheus |
| 6 | A tenant's admin who tries any of this is refused | AC6: a tenant token on the state and history routes is 403; a token from realm `nava` with the operator audience and role (made in the kit, removed at its end) is refused on both routes and A is unchanged; a tenant admin's operator sign-in is refused; B stays active |

The browser part ([`console/e2e/s67-kit.spec.ts`](../../../console/e2e/s67-kit.spec.ts), Chromium) runs last, with a suspension and a reactivation of its own (references `S67-UI-1` and `S67-UI-2`), so it does not disturb the workflow check or step 5's count. Its screenshots go to `docs/acceptance/S67/evidence/`: `step2-suspended-notice.png` and `step5-back-after-retry.png`. The notice in Firefox and WebKit is covered against a stub by `console/e2e/suspended-stub.spec.ts`.

## Limits

- **The hold itself is read from the database.** A suspended tenant's API refuses reads, so the kit reads the incident's `state` with SQL; the Bruno folder (S67.4a, S67.4b, S67.15a) checks only that A's workflow goes on within 5 minutes after the reactivation. The same path, with the state changed through the route and the clock simulated, is the integration test `TestHeldWorkflowResumesAfterReactivationThroughTheRoute` (`internal/server`); the hold's own cases are in `internal/workflow/interp` (TICK-1490).
- **The alert is checked in Prometheus, not Alertmanager.** The local stack has none; the alert shows on the Prometheus Alerts page.
- **Timers keep running.** Reactivating makes every overdue step fire at once; the command says so before it asks.
