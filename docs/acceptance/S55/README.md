# S55 acceptance kit: approve access changes, see their impact, arrange the form

Story TICK-1427 · tasks TICK-1429 (P13A1-11, the Access tab and this kit) and TICK-1428 (the Layout tab) · design [ADR-012-A1](../../adr/ADR-012-A1-ai-drafted-access-two-person.md) A1-7 to A1-9, A1-12, and [ADR-014](../../adr/ADR-014-entity-layout.md) L4, L6.

**Result: passed, 11 of 11 browser checks, on 19 December 2026.** [Run 50539195112](https://github.com/Navaladi2019/TicketingSystem/actions/runs/50539195112) of the `acceptance-s55` workflow, on a fresh stack with two tenants, at commit `1ebde3453`. Its `s55-acceptance` artifact holds the transcript (`s55-kit-run.txt`) and the screenshots. The two category checks (the category row below) were added later, so that run does not cover them; the run that does is linked on TICK-1427.

Tenant `acme` is tenant A of `docs/acceptance/guide/tools/seed.sh`.

| Who | Signs in as | Is |
|---|---|---|
| Alice | `admin@tenant-a.test` / `dev-only-admin-a` | admin |
| Bob | `admin2@tenant-a.test` / `dev-only-admin2` | second admin |
| Carl | `contractor@tenant-a.test` / `dev-only-contractor` | in `/Contractors` |
| Hanna | `hr@tenant-a.test` / `dev-only-hr` | in `/HR` |
| Rita | `requester-emea@tenant-a.test` / `dev-only-requester-emea` | the seeded requester, who plays the story's Rita |
| Admin B | `admin@tenant-b.test` / `dev-only-admin-b` | admin of tenant B, for the two-tenant checks |

These are dev-only credentials for a throwaway local stack. Alice and Bob are the story's two admins; Hanna, Carl, Bob and the admin of tenant B come from the S53 setup.

## Seed (once per fresh stack)

From the repository root, on the story branch, in one shell (on Windows, Git Bash), with Docker, Go, make and Node.js:

```sh
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh        # deletes the stack's data and starts it empty
sh docs/acceptance/S55/run-seed.sh          # tenants, Bob, HR, Contractors, the device fields, the two-person rule on, then the canary below
```

The seed adds three optional fields to Incident: Device name, Device type and Salary. It lets a requester fill in the two device fields on a new ticket; without that the portal could not ask for them, because the default rule lets a requester write only Short description and Description.

It also creates the type **Equipment request** (`equipment_request`), with the categories Hardware and Software and no layout. Device model belongs to Hardware and App name to Software; each is required in its category.

It then files three tickets whose salary is the canary number **424242** (one of Alice's, one for Rita, one for Hanna) and masks `salary` from everyone but HR. That number must never appear in the browser for anyone else: not in the text of any page, and not in the body of any `/api/` response, also written `424,242`. The guard reads every response body and page text itself (the HAR omits bodies), and `console/e2e/guards-body-canary.spec.ts` proves it turns red when the number is served. Hanna, who is in HR, does see it on her own request: that shows the number is stored and the mask is what hides it.

## Try it by hand

Open `http://localhost:18080/console/` (the stack's console) in two browsers, one signed in as Alice and one as Bob.

| # | Step (TICK-1427) | Expected |
|---|---|---|
| 1 | As Alice, open **Entity types → Incident → Access**. Add a rule that lets members of `/Contractors` read (type `Contr` in the group box, arrow down, Enter). | The impact panel names the change **Widening**, gives the reason in words, and shows "before → after" counts for read, write, work notes and transition, and for Salary: counts only, never a value. **Publish access** says a second approval is needed; **Request approval** files it and shows **Request filed**. |
| 2 | As Bob, open **Access change requests**, then the request. As Alice, open the same request. | Bob sees who asked, how old it is, when it expires, the full before and after of every rule, condition and mask that differs (the operations, the groups, the conditions), and a fresh impact, with **Approve** and **Reject**. Alice sees **Withdraw request** only. After Bob approves, the page says **Applied as access version N** and **Published by (approver): Bob**. (The API refusal of Alice approving her own request is S53 step 3, request 31.) |
| 3 | As Alice, open **Entity types → Incident → Layout**, with the keyboard only. Pin `priority` and switch it off for the portal, with `salary`. Add a section "Device" and move `device_type` and `device_name` to it. Add a section "Pay" and move `salary` to it. **Publish layout**. | The preview follows each change. **Portal** shows two steps, Details and Device, with two fields each. **Workspace** shows Priority pinned and the Device section, and neither Pay nor Salary, which is masked from Alice. Then **Layout published as version N**. |
| 4 | As Rita, raise an Incident on the portal, then open "S55 canary ticket (Rita)". As Alice, open that ticket in the workspace. | Rita is asked for Short description and Description, then Device type and Device name, and nothing else. Neither page shows Salary. The ticket page has Priority pinned and the Device section, and no Pay section. |
| 5 | With AI off for the tenant, look at both tabs. | Nothing on the Access tab, the Layout tab, the request screens or the setting screen mentions drafting. The browser checks look for "draft with AI", "describe what" and the word "AI"; S56 adds the drafting controls. |
| category | As Alice, open **Entity types → Equipment request → Layout**. Add a section "Device", move `device_model` to it and **Publish layout**. As Rita, raise an Equipment request on the portal: choose **Software**, then **Hardware**. | `device_model` is tagged **Category field**. The preview shows the Device step for Hardware and not for Software. With Software, Rita is asked for App name on a single step, and Device model is nowhere. With Hardware, a second step, Device, asks for Device model, and the filed request shows it. |
| two tenants | As the admin of tenant B, open **Access change requests**, then the address of acme's pending request. Open **Entity types → Incident → Layout**. | The list is empty and the request does not exist. Through the API, reading, approving, rejecting and withdrawing it each answer 404, as for an unknown id, and it stays pending. Tenant B's Incident still has no layout. |
| setting | As Alice, open **Two-person approval** and turn the switch off. | The switch stays **On** and is disabled; a banner says a request waits, with **View change request**. Bob approves it; reload: **Off**. Turning it on again is immediate. |

## Run the browser checks

With the stack up and seeded, from `console/`:

```sh
npm ci
npx playwright install chromium
npx playwright test --project s55-kit
```

`console/e2e/s55-kit.spec.ts` runs the five steps, the category field, the setting and the two-tenant checks, with the keyboard for the buttons that file, publish and approve, and for all of step 3. The workflow `acceptance-s55` runs it on a fresh stack for every pull request into the story branch. Every test (the canary check excepted for Hanna) fails on: an axe violation (serious or critical) in any state, the canary in any response body or page text, a token or a secret in storage, and an API call the console contract does not allow. Screenshots go to `docs/acceptance/S55/evidence/`.

| Criterion (TICK-1429) | Where it is checked |
|---|---|
| 1. Journeys for steps 1, 2 and the setting as two admins, axe clean, keyboard reachable | `s55-kit.spec.ts`; the same flows with a fake API in `console/test/component/admin-approval.test.tsx` |
| 2. The impact panel shows keys and counts only | The canary in `s55-kit.spec.ts`, checked in every response body and page text by the shared guard (`guard.forbidValue`), with red-path checks in `guards-body-canary.spec.ts` and `guards-body-canary-gaps.spec.ts` and, for what the console sends, `guards-body-canary-sent.spec.ts`; `ImpactPanel.tsx` renders only keys and numbers |
| 3. The kit runs on a fresh stack | [Run 50539195112](https://github.com/Navaladi2019/TicketingSystem/actions/runs/50539195112): fresh stack, seed and the 11 checks of that date green. The workflow runs again on every pull request into the story branch |

The browser checks change tenant A's access, setting and layouts, and leave tenant B's two-person rule on: run them once per fresh stack.
