# S70 acceptance kit: outside users sign in and follow their tickets

Story TICK-1505 · design [ADR-017](../../adr/ADR-017-outside-users.md) · plan [PLAN-017](../../delivery/plan-adr-017.md).

**Result: PASS**, 24 December 2026, on a fresh stack in GitHub Actions ([run 51684161099](https://github.com/Navaladi2019/TicketingSystem/actions/runs/51684161099), workflow `acceptance-s70`, PR #1437 at `41617db8c`, merged as `c396ede9b`). All 33 API requests and both browser tests pass. Transcript: [`fresh-stack-run.txt`](fresh-stack-run.txt), ending in `s70: PASS`.

> From this story on, an outside user can exist. Once one does, the previous version cannot be restored. If something goes wrong, switch outside access off and fix forward.

## What you can now do

A tenant's customer opens the tenant's support page (`https://<slug>.<portal domain>/portal/`), signs in with a code sent by email, raises a ticket and follows it.

## Try it

From the repository root, with Docker, Go and Node.js (on Windows, Git Bash), and Playwright's Chromium (`npm ci && (cd portal && npx playwright install chromium)`). **Use a stack you throw away.**

```sh
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
export COMPOSE_PATH_SEPARATOR=: COMPOSE_FILE=compose.yaml:deploy/compose/compose.portal.yaml
sh scripts/acceptance/fresh-stack.sh     # deletes the stack's data and starts it empty
sh scripts/acceptance/s70.sh             # ends with "s70: PASS"
```

By hand: after the kit's first folder, open `http://tenant-a.portal.localhost:18083/portal/` in a browser; the mails are at `http://localhost:18084`.

## The five steps

| Story step | API requests (`bruno/`) | Browser (`portal/e2e/stack.spec.ts`) |
|---|---|---|
| 1. Addresses, A on, Pat invited; B not available | `1-switch-on` | B shows "This page isn't available" |
| 2. Pat signs in, raises a ticket, gets a reply; only that ticket, no internal note or staff name | `2-pat` | the same, through the page |
| 3. A stranger gets the same message and no mail | `3-stranger` | the same screen, no mail |
| 4. Disabling Pat refuses the next click; switching off refuses every session | `4-shut-out` | "Your session has ended", then not available |
| 5. Pat's session from A does not work on B | `5-other-tenant` (runs before 4, while the session lives) | A's cookie replayed on B shows Sign in |

The browser run also checks that two tenants in two tabs keep separate sessions, that no answer names a member of staff and that no screen breaks the content policy.
