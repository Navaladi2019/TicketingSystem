# S52 acceptance kit: a branded portal, with Reopen and Cancel for requesters

Story TICK-1401 · tasks TICK-1411 (P8A2-10) and TICK-1412 (P8A2-11) · ADR-007-A2 (A2-5, A2-6, A2-8, SEC-S3) · CI-C5, CI-C7.

**Result (2026-12-18): PASS, story lines 1 to 4 and tenant isolation, on a fresh stack** with images built from `85b18e4cc` (the later commits of TICK-1412 change only tests and this kit). The run predates the hover colour pair of ADR-007-E2 (PR #1349) on the story branch; the run on the finished story branch covers it.

| Run | Result | Log |
| --- | --- | --- |
| `s52.sh`: Chromium journey of the four lines, stub canary walk | lines pass; canary walk 29 of 29 | `fresh-stack-run.txt` |

## What you can now do

As the `acme` administrator, set the portal's colours, corner radius and font. As a person who raises requests, reopen a resolved request or cancel a new or in-progress one from the portal.

## Try it

From the repository root, on the story branch:

```sh
make dev-ca
npm ci
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh
sh scripts/acceptance/s52.sh | tee docs/acceptance/S52/fresh-stack-run.txt
```

You should see `s52: PASS`. Screenshots go to `evidence/`. Keep `NAVA_IMAGE_TAG` exported between the two scripts. The image build takes 10 to 20 minutes and `s52.sh` about 15.

## By hand

The script creates two tenants, `acme` (tenant A) and `globex` (tenant B), and ends by printing the links of two fresh sample requests of Alice's for line 4: one **resolved** (to reopen) and one **new** (to cancel). It leaves the theme unset.

| Who | User | Password | Where |
| --- | --- | --- | --- |
| Administrator of `acme` | `admin@tenant-a.test` | `dev-only-admin-a` | `http://localhost:18080/admin/theme` |
| Raises requests in `acme` | `alice@tenant-a.test` | `dev-only-alice` | `http://localhost:18080/portal` |
| Raises requests in `globex` | `bob@tenant-b.test` | `dev-only-bob` | `http://localhost:18080/portal` |

1. As the administrator, change `color-accent` on the Light tab (for example `#0f766e`), watch the preview, and save. The Dark tab holds separate colours (for example `#2dd4bf`).
2. Set `color-accent` to `#ffd400`: the screen names `on-accent/accent` at `1.43:1`, and Save is disabled.
3. As Alice, sign in: the portal uses the saved brand. Switch the operating system to dark mode. The sign-in page keeps the standard look. As Bob, sign in: standard look.
4. As Alice, open the resolved sample and press **Reopen**: it becomes `in_progress`. Open the new sample and press **Cancel request**: it becomes `cancelled`. To see the "changed since you opened it" message, open the cancel dialog, move the request to in progress as the administrator, then confirm.

## The checks

| Line | Check | Screenshots |
| --- | --- | --- |
| 1 | The accent is saved for light and dark | `line1-*` |
| 2 | `#ffd400` names the pair and its ratio; Save disabled | `line2-contrast.png` |
| 3 | Alice gets the light and dark brand; the sign-in page and Bob's portal do not | `line3-*` |
| 4 | A resolved request offers only Reopen, a new or in-progress one only Cancel request, a cancelled one nothing; "Keep request" sends nothing; a request changed in the meantime is reloaded with a message | `line4-*` |
| Isolation | Bob opening Alice's request gets "not found", with no actions | `line4-bob-not-found.png` |

Axe runs at these states. In the contrast-failure state it skips the live preview, which shows the unreadable colours on purpose and is hidden from screen readers.
