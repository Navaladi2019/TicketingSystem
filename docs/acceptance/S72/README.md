# S72 acceptance kit: guests raise one ticket without an email address

Story TICK-1507 · design [ADR-017](../../adr/ADR-017-outside-users.md), [erratum E1](../../adr/ADR-017-E1-product-review-fixes.md) and [erratum E4](../../adr/ADR-017-E4-which-ticket-a-guest-code-opens.md) · plan [PLAN-017](../../delivery/plan-adr-017.md).

**Result: PASS**, 1 January 2027, on a fresh stack in GitHub Actions ([run 53167643331](https://github.com/Navaladi2019/TicketingSystem/actions/runs/53167643331), workflow `acceptance-s72`, PR #1691 at `a3871ac23`). The API step passes 38 of 38 checks, the browser tests pass in Chromium and Firefox, and S70's and S71's kits pass in the same run. Transcript: [`fresh-stack-run.txt`](fresh-stack-run.txt), ending in `s72: PASS`. The workflow runs again on every pull request into `TICK-1507/s72-guest-tickets`.

## What you can now do

A person without an email address raises one ticket and gets a 12-character ticket code to come back with. Staff replace a lost code from the ticket. A signed-in customer moves the ticket into their account.

## Try it

From the repository root, with Docker, Go and Node.js (on Windows, Git Bash), and Playwright's browsers (`npm ci && (cd portal && npx playwright install chromium firefox)`). **Use a stack you throw away.**

```sh
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
export COMPOSE_PATH_SEPARATOR=: COMPOSE_FILE=compose.yaml:deploy/compose/compose.portal.yaml
sh scripts/acceptance/fresh-stack.sh     # deletes the stack's data and starts it empty
sh scripts/acceptance/s72.sh             # ends with "s72: PASS"
```

The script restarts `nava-portal` before each browser run: one network may look up 10 codes an hour, and the count is in memory.

## The story's four points

`portal/e2e/guest-kit.spec.ts`, in Chromium and Firefox, with tenants A and B.

| Point | What the kit does |
|---|---|
| 1. A guest raises a ticket and gets a code. The code opens that ticket and no other; a wrong code is refused | Opens with the code; a wrong code and the same code at tenant B are refused; a second ticket that names the guest answers 404 to them |
| 2. A guest whose ticket failed to save is never shown a code that opens nothing | The create is cut before it reaches the server, then after the server has saved it. No code shows either time, and one ticket exists |
| 3. Staff replace a lost code: the old one stops working | In the console. The guest's open session ends, the guest's first code and the one the API gave are refused, the new one opens the ticket, and it is gone from the console after "Done". On the second ticket the console says there is no code |
| 4. A signed-in person claims the guest ticket. It moves once; the code then stops working | A customer claims it; a second claim finds nothing; the code is refused |

The script also runs the API's refusals (Bruno folder `S72` of the [acceptance guide](../guide/README.md)). The folder holds only refusals, cancelling a code included; a successful cancel is tested in `internal/server/external_guest_codes_integration_test.go`. Last, it runs the guest path (`portal/e2e/guest.spec.ts`).

## A screen reader

The automatic checks see the events the browser sends, not what is read aloud.

**NVDA was run on the guest path, and it speaks every message below**, in Chromium and Firefox, with the keyboard only ([run 53183005366](https://github.com/Navaladi2019/TicketingSystem/actions/runs/53183005366), 2 January 2027; [what it said](nvda-speech.txt)). Read that result with three limits:

- It ran the built support page with a fake server, not this kit's stack. The page's code is the same.
- It checks the text NVDA sends to its voice. Nobody listened to it.
- It moves with Tab. Tab goes from the heading "Keep your ticket code" to "Copy code", so the code itself is not read out on the way. Reading it with the arrow keys was not tried.

**To try it by ear,** with the stack still up, turn on NVDA or Narrator (Windows) and go through the guest path once, with the keyboard only:

1. Open `http://tenant-a.portal.localhost:18083/portal/` in Chrome or Firefox. Choose "Continue without email".
2. Fill the form and submit. You should hear **"Saving…"**.
3. On "Keep your ticket code", choose "Copy code". You should hear **"Code copied"**.
4. Choose "I've kept it, open my ticket", then "Sign out", then "I have a ticket code".
5. Paste the code and choose "Open ticket". You should hear **"Checking…"**, and the ticket opens.

Guests must be on for tenant A: run the script first, which leaves them on. Lookups are limited to 10 an hour; `docker compose restart nava-portal` starts the count again.
