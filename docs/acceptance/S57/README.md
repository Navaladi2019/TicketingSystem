# S57 acceptance kit: five draft screens on mock data

Story TICK-1443, PR #1209.

**Result: PASS** on a fresh, seeded stack, 2026-12-10, at `6e66c61bf`: 30 of 30 browser checks, with no workaround. Transcript: [`fresh-stack-run.txt`](fresh-stack-run.txt). Screenshots: [`evidence/`](evidence/).

## What you can now do

Run the console in drafts mode and click through five future screens: the team queue, an AI suggestion on a record, the service catalog, an AI-drafted access policy, and the form layout designer. Each has a visible `Draft` tag and runs on made-up data, so nothing you do is saved. Customers never get them: a release build contains none of it.

## Try it (under ten minutes, plus the first image build)

From the repository root, with Docker, Go, make and Node.js (on Windows, in Git Bash):

```sh
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh        # deletes the stack's data and starts it empty
sh docs/acceptance/guide/tools/seed.sh      # creates tenants A and B; without it, sign-in is refused
npm ci
cd console && npm run dev:drafts
```

1. Open `http://localhost:5173` and sign in as `alice@tenant-a.test` (password in `docs/acceptance/guide/bruno/environments/local.bru`). The side menu has a **Drafts** section with five screens.
2. **Queue search and bulk select:** press Ctrl K, type `INC-0405`, press Enter. Select two rows, choose **Assign to…**, then **Undo**.
3. **AI workflow suggestion:** choose **Accept & apply changes**. Risk tier and Routing group fill in on the right.
4. **Service catalog:** type `wifi is down`, choose **Suggest a form**, and change a suggested value.
5. **Access policy:** type `Underwriters may approve loans over 50000` and generate. You are offered **Request 2nd admin approval**, not Publish.
6. **Form layout designer:** remove a field from the pinned bar. Publish is disabled, and the page says why.
7. Open `http://localhost:18080`, the release build, and sign in. There is no Drafts section.

To rerun the checks, with the stack and `dev:drafts` running: `cd console && npx playwright install chromium && npx playwright test --project s57-kit`.

## Acceptance criteria

| # | Criterion | Result | Evidence |
|---|---|---|---|
| 1 | All five screens open from the Drafts section, with every state in spec section 8 | ✅ with the exception under "States you can't click to" | `console/e2e/s57-kit.spec.ts`; `signin-drafts-menu.png`, `8.1-*.png` to `8.5-*.png` |
| 2 | A release build contains no draft code, and CI proves it | ✅ | CI `console` job (`make console-drafts-check`); on the stack, as tenants A and B, no menu, no route and no marker in any script loaded: `release-tenant-*-not-found.png` |
| 3 | axe is clean, and the keyboard paths work on all five screens | ✅ no serious or critical finding in any state checked | the same run; the keyboard-only checks, plus `console/test/component/drafts-*.test.tsx` |

Sign-in from `npm run dev:drafts`, which failed in the first run (TICK-1453), passes for both tenants.

## States you can't click to

The Technical Lead accepted on TICK-1443 that these show only in tests. The browser checks reach them by passing the mock its own option.

| State | Screen | Evidence | Reachable when |
|---|---|---|---|
| Confidence below threshold | AI workflow suggestion | `8.1-below-threshold.png` | that screen's own story |
| AI run failed | AI workflow suggestion | `8.1-run-failed.png` | that screen's own story |
| Submit failed | Service catalog | `8.4-submit-failed.png` | that screen's own story |
| Needs backfill | Form layout designer | `8.3-needs-backfill.png` | S55 |
| AI off for the tenant | Access policy, layout designer | `8.2-ai-off.png`; the layout designer by component test | S55, S56 |

The capped queue count (`1,000+`) is the same: the mock has too few rows to show it.

## Isolation check

The drafts call no tenant data: the checks fail on any API request beyond the shell's own reads (`/me`, tenant settings). Tenant A accepted a suggestion; tenant B, signed in at the same time, still saw it pending (`tenant-b-untouched.png`).

## Not included

Real AI calls, real publishing of access policies or layouts, server-side drafts and real counts. They come with the stories that connect each screen.

## Known limits

- The kit runs in Chromium only.
- axe reports three moderate findings on every screen: the page has a `main` region inside another. It comes from the console shell (S46), not from the drafts.
