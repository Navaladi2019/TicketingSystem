# S55 acceptance kit: approve access changes, see their impact, arrange the form

Story TICK-1427 · task TICK-1429 (P13A1-11, the Access tab) · design [ADR-012-A1](../../adr/ADR-012-A1-ai-drafted-access-two-person.md) A1-7 to A1-9, A1-12. The Layout tab (steps 3 and 4) is TICK-1428.

**Result: not run yet.** The fresh-stack run is arranged after review (`story-acceptance`); this page gets its result and transcript then.

Tenant `acme` is tenant A of `docs/acceptance/guide/tools/seed.sh`.

| Who | Signs in as | Is |
|---|---|---|
| Alice | `admin@tenant-a.test` / `dev-only-admin-a` | admin |
| Bob | `admin2@tenant-a.test` / `dev-only-admin2` | second admin |
| Carl | `contractor@tenant-a.test` / `dev-only-contractor` | in `/Contractors` |
| Hanna | `hr@tenant-a.test` / `dev-only-hr` | in `/HR` |

These are dev-only credentials for a throwaway local stack. Alice and Bob are the story's two admins; Hanna, Carl and Bob come from the S53 setup.

## Seed (once per fresh stack)

From the repository root, on the story branch, in one shell (on Windows, Git Bash), with Docker, Go, make and Node.js:

```sh
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh        # deletes the stack's data and starts it empty
sh docs/acceptance/S55/run-seed.sh          # tenants, Bob, HR, Contractors, the two-person rule on, then the canary below
```

The seed adds a `salary` property to Incident, masks it from everyone but HR, and files one ticket whose salary is the canary number **424242**. That number must never appear in the browser: not in the text of any page, and not in the body of any `/api/` response the Access tab, the request screens or the setting screen load, also written `424,242`. The guard reads every response body and page text itself (the HAR omits bodies), and `console/e2e/guards-body-canary.spec.ts` proves it turns red when the number is served.

## Try it by hand

Open `http://localhost:18080/console/` (the stack's console) in two browsers, one signed in as Alice and one as Bob.

| # | Step (TICK-1427) | Expected |
|---|---|---|
| 1 | As Alice, open **Entity types → Incident → Access**. Add a rule that lets members of `/Contractors` read (type `Contr` in the group box, arrow down, Enter). | The impact panel names the change **Widening**, gives the reason in words, and shows "before → after" counts for read, write, work notes and transition, and for Salary: counts only, never a value. **Publish access** says a second approval is needed; **Request approval** files it and shows **Request filed**. |
| 2 | As Bob, open **Access change requests**, then the request. As Alice, open the same request. | Bob sees who asked, how old it is, when it expires, the full before and after of every rule, condition and mask that differs (the operations, the groups, the conditions), and a fresh impact, with **Approve** and **Reject**. Alice sees **Withdraw request** only. After Bob approves, the page says **Applied as access version N** and **Published by (approver): Bob**. (The API refusal of Alice approving her own request is S53 step 3, request 31.) |
| 3 | Layout tab: pin Priority, make a "Device" section, mark four fields for the portal in two steps, with the keyboard buttons only. | TICK-1428; its checks are in its PR. |
| 4 | As Rita, raise an Incident on the portal. | TICK-1428. |
| 5 | With AI off for the tenant, look at both tabs. | Nothing on the Access tab, the request screens or the setting screen mentions drafting (the browser checks look for the word "draft with AI"; S56 adds it). |
| setting | As Alice, open **Two-person approval** and turn the switch off. | The switch stays **On** and is disabled; a banner says a request waits, with **View change request**. Bob approves it; reload: **Off**. Turning it on again is immediate. |

## Run the browser checks

With the stack up and seeded, from `console/`:

```sh
npm ci
npx playwright install chromium
npx playwright test --project s55-kit
```

`console/e2e/s55-kit.spec.ts` runs steps 1 and 2 and the setting as Alice and Bob, with the keyboard for the buttons that file, publish and approve. Every test fails on: an axe violation (serious or critical) in any state, the canary in any response body or page text, a token or a secret in storage, and an API call the console contract does not allow. Screenshots go to `docs/acceptance/S55/evidence/`.

| Criterion (TICK-1429) | Where it is checked |
|---|---|
| 1. Journeys for steps 1, 2 and the setting as two admins, axe clean, keyboard reachable | `s55-kit.spec.ts`; the same flows with a fake API in `console/test/component/admin-approval.test.tsx` |
| 2. The impact panel shows keys and counts only | The canary in `s55-kit.spec.ts`, checked in every response body and page text by the shared guard (`guard.forbidValue`), with a red-path check in `guards-body-canary.spec.ts`; `ImpactPanel.tsx` renders only keys and numbers |
| 3. The kit runs on a fresh stack | Pending: arranged after review |

The browser checks change tenant A's access and setting: run them once per fresh stack.
