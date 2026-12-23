# S75 acceptance kit: cancel a failed setup

Story TICK-1521 · task TICK-1525 · design [ADR-018](../../adr/ADR-018-abandon-failed-onboarding.md). Builds on S62 (the command), S63 (the list) and S67 (reasons and history). Operator reference: [Cancel a failed setup](../../operator/onboarding.md#cancel-a-failed-setup).

**Result: PASS**, 23 December 2026, on a fresh stack in GitHub Actions ([run 51399391044](https://github.com/Navaladi2019/TicketingSystem/actions/runs/51399391044), workflow `acceptance-s75`, PR #1429 at `76e9e4884`). All six criteria pass. Transcript: [`fresh-stack-run.txt`](fresh-stack-run.txt), ending in `s75: PASS`.

## What you can now do

When a customer's setup stops halfway, its email domain used to stay taken, so the customer could not be set up again. Now an operator runs `nava-operator tenant abandon <id> --reason CODE` and types one of the customer's email domains. The failed setup is removed and the domain is free: set the customer up again with the right settings and a new key. A live customer cannot be cancelled.

## Try it

From the repository root, with Docker, Go and Node.js:

```sh
make dev-ca
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh          # build, empty volumes, every service healthy
sh scripts/acceptance/s75.sh | tee docs/acceptance/S75/fresh-stack-run.txt   # ends with "s75: PASS"
```

The Bruno folder `S75` (`docs/acceptance/guide/bruno/S75/`) calls the route directly, with every refusal.

## The story's steps

Tenant A is the seeded live tenant (`tenant-a.test`, user `admin@tenant-a.test`). Tenant B is new on each run. Its first setup switches PKCE on and names no PKCE method: the platform's own checks let that through, and Keycloak refuses it, after the tenant row and the domain are saved.

| # | Step | How the kit checks it |
|---|---|---|
| 1 | Set B up again with the right settings and a new key: refused, the domain is taken | AC1: exit 1, `domain_claimed` |
| 2 | `tenant list` finds B. Cancel it typing A's domain: refused, nothing changes. Type B's: cancelled, and the list shows `abandoned` | AC2: found by domain and by `--state provisioning`; A's domain: exit 1, `/confirm_domain`, and the state, version, binding, domains and audit entries of A and of B are as before; B's domain: exit 0 after the warning; the list shows `abandoned` with no clean-up pending; no binding, no domain, and no organization or identity provider in Keycloak is left; the history shows who, when and why |
| 3 | The same cancel again succeeds and changes nothing | AC3: exit 0 without a domain; same version, no new audit entry |
| 4 | Set B up with the same domain and a new key: it works and its admin signs in. The old key is refused | AC4: `active` with a new tenant id; the old key is `onboarding_abandoned`, with the old settings and with the right ones; repeating the old cancel leaves the new tenant as it was; `TestS75Acceptance` signs the admin in through the tenant's identity provider and `/me` names the new tenant |
| 5 | Cancel A: refused, and A's user still signs in | AC5: the command exits 1; the API, asked directly, answers 409 `tenant_not_abandonable`; A is unchanged; A's user signs in and reads `/me` |
| – | Someone who is not an operator | AC6: a tenant admin's token is 403 |

## Limits

- The kit stops one setup, at the identity provider. Stopping it after each other step, people who had signed in, a cancel that fails at each Keycloak call, and a second cancel after the domain has moved on are tests in `internal/identitystack` (`TestCancel*`), which run in the `ci` workflow.
- The API accepts only identity providers at public addresses, so for step 4 the test points the new tenant's provider at a test realm first, as the S62 kit does.
