# S76 acceptance kit: the No group queue

Story TICK-1530 · task TICK-1532 · [[ADR-013-A2-no-group-queue]] rules A2-1 and A2-3, tests 1, 2, 3 and 8.

**Result: PASS on a fresh stack, 2026-12-12** (Quality, Testing & CI Advisor). Images `nava/*:a765478dd1d6` (story head `a765478dd`: every S76 task merged, PR #1284 included, and `main` with S51 merged in), kit from that head. 18 of 18 lines pass, isolation included; AC5 is covered by TICK-1531's Go tests. Log: `fresh-stack-run.txt`. Screenshots: `evidence/`. (The earlier pass on 2026-12-11 used `98d2b1932`, before #1284 and S51.)

## What you can now do

The workspace queue has two tabs: **My groups** (as before) and **No group**, with the number of tickets that have no group. A tenant admin opens a ticket in **No group** and picks any group of the tenant in the ticket's group picker, including a group they are not in. Everyone else keeps "Move to one of my groups".

## Try it

From the repository root, on the story branch. It needs a fresh stack and **no routing workflow**: S48's kit publishes one, so do not run it first on the same stack.

```sh
make dev-ca
npm ci
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh
sh scripts/acceptance/s76.sh | tee docs/acceptance/S76/fresh-stack-run.txt
```

You should see `PASS` on every line and a closing `s76: PASS`.

## The checks

| # | Check (story line) | How the kit tests it |
| --- | --- | --- |
| AC1 | A requester raises an incident in the portal. The admin sees it under **No group**, counted, not under **My groups** | The script raises it as the requester (no group), plus one ticket in the admin's own group, and reads the API's count of tickets with no group after every no-group ticket of the run is raised. The browser (`@ac1`) finds the admin's ticket but not the portal ticket under My groups, then the portal ticket and the same count on the No group tab and the list. axe on both tabs. |
| AC2 | The admin gives it to a group they aren't in: one save in history; it leaves No group and is in a member's queue | The browser (`@ac2`) picks `service-desk`, which the admin is not in, from the picker, counts the `PATCH` requests (one), finds the change in History and the ticket gone from No group. The script reads the ticket (that group, version 2) and as alice, a service-desk member, and the browser (`@member`) finds it in alice's My groups queue. |
| AC3 | A service-desk member who isn't an admin sees under No group only what the policy lets them read; their picker lists only their own groups | The script publishes a policy where the service desk reads tickets it raised and tickets in its own groups, and alice raises one. The API (`GET /groups` is 403 for alice; her No group list is that one ticket) and the browser (`@ac3`: the list, the picker's options, and no `/groups` request). |
| AC4 | A user in no group can open No group. Under a policy that masks the assignment group, there is no tab | The user is `agent-emea@tenant-a.test`, who is only in the org unit `/ou/EMEA`, so `/me` lists no groups and the tenant still resolves. (A user with no group path under the tenant at all gets 401 `tenant_unresolved`.) The policy grants that user `read`, `write` and `internal` on the tickets they raised (create needs `write`), and they raise one ticket. The browser (`@ac4`) opens No group. Then a policy masks `assignment_group`: the API answers the empty filter with 400 `masked_field`, and the browser (`@masked`) shows no tab and sends no `[empty]` request, with and without `view=none`. |
| AC5 | Through the API: a workflow that sets a removed group fails after one attempt, and the ticket is unchanged | **Not in this kit.** It needs a removed group, which only a Keycloak delete plus a group sync makes, and a way to read the run's attempts. It is covered by the Go tests of TICK-1531 (A2-5). |

An isolation check runs too: tenant B's bob gets 404 on the portal ticket, none of tenant A's tickets in his No group list, and none of tenant A's groups from `/groups`.

The canary walk covers the No group view (`workspace: queue, No group view (S76)` in `console/e2e/canary/screens.ts`). The script restores the original incident access policy when it ends.

## What was run

- By the author: component tests (`console/test/component/workspace-no-group.test.tsx`), SDK unit tests, the e2e stub specs (`console/e2e/workspace-no-group-stub.spec.ts`: ADR tests 1, 2, 3 and 8) on Chromium, Firefox and WebKit, and the canary project, including the new No group screen.
- By the Quality, Testing & CI Advisor: `scripts/acceptance/s76.sh` and `console/e2e/s76-kit.spec.ts` on a fresh stack (`docker compose down -v`, `up --wait`, `check-images.sh`), log in `fresh-stack-run.txt`.

| Evidence | Shows |
| --- | --- |
| `evidence/ac1-my-groups.png` | My groups with the admins' ticket and the `No group (3)` tab; no portal ticket |
| `evidence/ac1-no-group.png` | No group: the portal ticket and the same count |
| `evidence/ac2-handed-over.png` | The ticket after the one save, History naming `service-desk` |
| `evidence/ac2-member-queue.png` | alice's My groups queue with the handed-over ticket |
| `evidence/ac3-alice-no-group.png` | alice's No group list: only the ticket she raised |
| `evidence/ac3-alice-picker.png` | alice's picker: her own groups only |
| `evidence/ac4-no-group-user.png` | agent-emea, in no group, on the No group tab |
| `evidence/ac4-masked-no-tab.png` | Masked `assignment_group`: the unavailable panel, no tabs |

## Known limits

- One run per stack: the kit checks "exactly the tickets this user raised", so tickets left by an earlier run on the same stack fail AC3. Start a fresh stack (`fresh-stack.sh`) before each run.
- The 2026-12-11 run used a second stack on ports 28080/28081 (`COMPOSE_PROJECT_NAME`, `NAVA_CORE_PORT`, `KEYCLOAK_PORT`, `KEYCLOAK_PUBLIC_URL` in `.env`) because another stack held the default ports. Keycloak's `nava-web` client lists only `http://localhost:18080` as a web origin, so on any other port the browser sign-in fails with "Sign-in could not be completed" until that origin is added (done by hand in this stack's Keycloak; not a repo change). On the default ports nothing extra is needed: the 2026-12-12 run used them (`COMPOSE_PROJECT_NAME=nava-s76`, default ports).
