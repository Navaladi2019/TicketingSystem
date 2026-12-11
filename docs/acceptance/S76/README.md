# S76 acceptance kit: the No group queue

Story TICK-1530 · task TICK-1532 · [[ADR-013-A2-no-group-queue]] rules A2-1 and A2-3, tests 1, 2, 3 and 8.

**Result: not yet run on a fresh stack.** The scripts and specs are written and the stub-level checks pass (see "What was run"). The Quality, Testing & CI Advisor runs the kit on a fresh stack and replaces this line with the result, the image tag and `fresh-stack-run.txt`.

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
| AC1 | A requester raises an incident in the portal. The admin sees it under **No group**, counted, not under **My groups** | The script raises it as the requester (no group) and reads the API's count of tickets with no group. The browser (`@ac1`) finds the ticket and the same count on the No group tab and the list, and not in My groups. axe on both tabs. |
| AC2 | The admin gives it to a group they aren't in: one save in history; it leaves No group and is in a member's queue | The browser (`@ac2`) picks a group the admin is not in from the picker, counts the `PATCH` requests (one), finds the change in History and the ticket gone from No group. The script then reads the ticket: that group, version 2. |
| AC3 | A service-desk member who isn't an admin sees under No group only what the policy lets them read; their picker lists only their own groups | The script publishes a policy where the service desk reads only tickets it raised, and alice raises one. The API (`GET /groups` is 403 for alice; her No group list is that one ticket) and the browser (`@ac3`: the list, the picker's options, and no `/groups` request). |
| AC4 | A user in no group can open No group. Under a policy that masks the assignment group, there is no tab | The policy grants `s76-nogroup@tenant-a.test` (created by the script: a tenant A member in no group, with one ticket of their own), `read` and `internal` by user id. The browser (`@ac4`) opens No group. Then a policy masks `assignment_group`: the API answers the empty filter with 400 `masked_field`, and the browser (`@masked`) shows no tab and sends no `[empty]` request, with and without `view=none`. |
| AC5 | Through the API: a workflow that sets a removed group fails after one attempt, and the ticket is unchanged | **Not in this kit.** It needs a removed group, which only a Keycloak delete plus a group sync makes, and a way to read the run's attempts. It is covered by the Go tests of TICK-1531 (A2-5). Covered by TICK-1531's Go tests, by decision. |

The canary walk covers the No group view (`workspace: queue, No group view (S76)` in `console/e2e/canary/screens.ts`). The script restores the original incident access policy when it ends.

## What was run (by the author, without a fresh stack)

- Component tests (`console/test/component/workspace-no-group.test.tsx`), SDK unit tests, and the e2e stub specs (`console/e2e/workspace-no-group-stub.spec.ts`: ADR tests 1, 2, 3 and 8) on Chromium, Firefox and WebKit.
- The canary project, including the new No group screen.
- **Not run:** `scripts/acceptance/s76.sh` and `console/e2e/s76-kit.spec.ts` against a real stack. The policy JSON in the script follows S48's and the access grammar of ADR-010 (`member_of.users`, `cmp ... caller: self`); an error there shows up as a die message on the first run.
