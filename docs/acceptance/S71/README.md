# S71 acceptance kit: customers sign in through their company

Story TICK-1506 · design [ADR-017](../../adr/ADR-017-outside-users.md) and [erratum E3](../../adr/ADR-017-E3-company-sign-in-steps.md) · plan [PLAN-017](../../delivery/plan-adr-017.md).

**Result: PASS**, 26 December 2026, on a fresh stack in GitHub Actions ([run 51915721226](https://github.com/Navaladi2019/TicketingSystem/actions/runs/51915721226), workflow `acceptance-s71`, PR #1472 at `b6d9deb09`). The API and browser tests pass, and S70's kit passes in the same run. Transcript: [`fresh-stack-run.txt`](fresh-stack-run.txt), ending in `s71: PASS`.

## What you can now do

The operator connects a customer company's sign-in system to a tenant. That company's people sign in to the tenant's support page with their work account.

## Try it

From the repository root, with Docker, Go and Node.js (on Windows, Git Bash), and Playwright's browsers (`npm ci && (cd portal && npx playwright install chromium firefox webkit)`). **Use a stack you throw away.**

```sh
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
export COMPOSE_PATH_SEPARATOR=: COMPOSE_FILE=compose.yaml:deploy/compose/compose.portal.yaml
sh scripts/acceptance/fresh-stack.sh     # deletes the stack's data and starts it empty
sh scripts/acceptance/s71.sh             # ends with "s71: PASS"
```

The company is the stand-in realm of the local stack (`http://localhost:18081/realms/standin-company`). The kit adds a client of its own for each connection and leaves `nava-broker` alone. Its people register themselves.

## The story's three points

| Point | Through the API and in a browser (`portal/e2e/company.spec.ts`) |
|---|---|
| 1. The operator connects a company to tenant A; one of its people signs in and raises a ticket | the company's address leads to its page, then My tickets |
| 2. An address outside the accepted domains is refused, with no reason; nothing of theirs is in the database | "We couldn't sign you in"; the counts of people, identities, sessions and consents don't change |
| 3. `sso_only` signs out emailed-code sessions at the next click and stops new codes; tenant B is unchanged | "Your session has ended", then the company's page instead of a code; a code still works on B |

The same file runs the whole path (button, typed address, direct link; with and without a consent text) in Chromium and Firefox, and the browser parts of CI-X20, X24, X26 and X27.

## Screens for the design review

`portal/e2e/company-screens.spec.ts` (project `s71-screens`) saves the 15 states of company sign-in at desktop and 320 px, from the built page against a fake API. They are not in the repository: they are in the `s71-acceptance` artifact of the CI run, kept for 30 days. Run the kit again to recreate them; a local run writes them to `docs/acceptance/S71/evidence/screens/`.

## WebKit

WebKit drops a `__Host-` `Secure` cookie over plain `http` (Linux, Playwright 1.65.2: Chromium and Firefox send it back, WebKit sends none), so it can't sign in on the local stack. Its whole path runs on the built page, under `nava-portal`'s content policy, against a fake company: `portal/e2e/company-path.spec.ts`, project `built-webkit`. The cookie is unchanged.
