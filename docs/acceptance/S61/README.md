# S61 acceptance kit: category fields in the admin console

Story TICK-1471 · task TICK-1472 (P15-09) · ADR-015 · CI-C5, CI-C7.

**Result (2026-12-17): PASS, story steps 1 to 7 and tenant isolation, on a fresh stack built from the clean commit `d95f18dc0`** (the story branch with `main` merged in and every fix from the story review, PR #1342).

| Run | Product code | Result | Log |
| --- | --- | --- | --- |
| `s61.sh`: Chromium journey, step 5, stub canary walk | images `d95f18dc0951` | steps and isolation pass; canary walk 29 of 29 | `fresh-stack-run.txt` |
| The journey in three browsers, and the real-stack canary walk | the story PR's head commit | GitHub Actions, label `ci:full` | [PR checks](https://github.com/Navaladi2019/TicketingSystem/pull/1343/checks) |

Commits after `d95f18dc0` changed only this kit's README and evidence, and the handbook.

The second Publish in step 5 was also tried, in the run before this one, with `nava-core` from before the fix (image `37be13d18f66`): it was refused again with a 422, so the check catches the bug.

## What you can now do

As a tenant admin, open an entity type and choose the **Categories** tab. Pick the drop-down that holds the category, give its values their own fields, make some required, and publish. Later you can add a category, retire one and bring it back, and stop the category being changed on a saved ticket.

## Try it

From the repository root, on the story branch:

```sh
make dev-ca
npm ci
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh
sh scripts/acceptance/s61.sh | tee docs/acceptance/S61/fresh-stack-run.txt
```

You should see `s61: PASS`. Screenshots go to `evidence/`. The image build takes 10 to 20 minutes and `s61.sh` about 10. Keep `NAVA_IMAGE_TAG` exported between the two scripts: the tag changes once the run writes its evidence.

**By hand:** open `http://localhost:18080/admin`, sign in as `admin@tenant-a.test` (password `dev-only-admin-a`), open a type with a drop-down field that has no default, and choose **Categories**.

### Turning categories off and on (step 5)

`NAVA_CATEGORIES_ENABLED` is off by default in `compose.yaml`; `fresh-stack.sh` turns it on. To switch it on a running stack, recreate `nava-core` with the same `NAVA_IMAGE_TAG`:

```sh
NAVA_CATEGORIES_ENABLED=false docker compose up -d --wait --no-build nava-core   # off
NAVA_CATEGORIES_ENABLED=true  docker compose up -d --wait --no-build nava-core   # on again
```

`s61.sh` does both itself: the step 5 browser test turns it on again between its two publishes. If the step fails, the script turns it back on.

## The checks

`s61.sh` creates tenant B's administrator as S49's kit does (`docs/acceptance/S18/tools/kit.mjs admin-b`, then one group sync). CI seeds no such user, so the isolation test is skipped there.

Each test in `console/e2e/category-admin-stack.spec.ts` makes its own ticket type (`s61_...`) through the API, with a category drop-down (hardware, software). The screens under test are operated with the keyboard. In Firefox and WebKit a closed drop-down is chosen with Playwright's `selectOption`, because type-ahead on it is Chromium's.

| Step | Check | Screenshots |
| --- | --- | --- |
| 1 | Choose the selector, give two values their own fields, one required, publish. New ticket asks for it | `step1-*` |
| 2 | A third category is a new drop-down value and its field in one publish | `step2-add-network.png` |
| 3 | Retired and published: New ticket no longer offers it, a ticket already in it can still be edited; brought back, it is offered again | `step3-*` |
| 4 | A shared field's name is refused on the field; a published category offers no delete or type change and says why; leaving with unpublished edits asks first; after another admin's publish the screen says so, keeps what was typed and loads the newer version | `step4-*` |
| 5 | With categories off, publishing says they are not turned on, and nothing is saved. Once they are turned on, **Publish new version** works with no edit and no reload (TICK-1473) | `step5-*` |
| 6 | A requester opening the type gets permission-denied | `step6-forbidden.png` |
| 7 | Lock switch off: a ticket with a category shows it read-only, one without can still be given one; on again, it can be changed | `step7-*` |
| Isolation | Tenant B's administrator opening tenant A's type gets "not found"; a publish to it through the API is refused (404) and tenant A's version is unchanged | `isolation-tenant-b.png` |

Axe runs at the states above. In Firefox it is skipped for the states where a field has been typed into, where axe crashes the page (the same exception as the ticket page, `ticketA11y`).

## Not included

- Editing the portal form layout from the console: S55 (TICK-1427). Until it ships, publishing a required category field that is missing from a layout is refused, and the message says to change the layout through the API.
