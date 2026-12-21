# S62 acceptance kit: onboard a tenant with `nava-operator`

Story TICK-1476 · task TICK-1477 · builds on S4 (the onboarding API, `docs/acceptance/operator-onboards-tenant.md`). Operator reference: [`docs/operator/onboarding.md`](../../operator/onboarding.md).

**Result: PASS** on a fresh stack in GitHub Actions ([run 48630192235](https://github.com/Navaladi2019/TicketingSystem/actions/runs/48630192235), workflow `acceptance-s62`, PR #1237 at `36f1df48a`): all five steps, transcript ending in `s62: PASS`. Transcript: [`fresh-stack-run.txt`](fresh-stack-run.txt). Changes after that run (TICK-1477 review fixes: no secret in a mistyped-command message, redaction before the cut, no `clientSecret` for SAML) are covered by unit tests; the kit runs again on the final story branch before acceptance; that result is on TICK-1476.

## What you can now do

Run `nava-operator tenant create` and answer a few questions. It signs you in as an operator, calls `POST /api/v1/operator/tenants` and prints the new tenant's id and state. Run it again with the same key and it says nothing new was created. The password and the customer's sign-in secret are never shown, never taken as a flag, and never written to disk.

## Try it

From the repository root, with Docker, Go and Node.js:

```sh
make dev-ca
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh          # build, empty volumes, every service healthy
sh scripts/acceptance/s62.sh | tee docs/acceptance/S62/fresh-stack-run.txt   # ends with "s62: PASS"
```

By hand, after `sh docs/acceptance/guide/tools/seed.sh` and `sh docs/acceptance/guide/tools/tunnels.sh up` (`nava-onboard` publishes its listener on `127.0.0.1:18082` itself, ADR-016 D11):

```sh
go build -o bin/nava-operator ./cmd/nava-operator
export NAVA_OPERATOR_API_URL=http://127.0.0.1:18082 NAVA_OPERATOR_ISSUER_URL=http://localhost:18081/realms/nava-operators
bin/nava-operator tenant create          # asks for the user name (operator@nava.test) and the rest; the password and the one-time code are typed hidden (dev: dev-only-operator; the code from `node scripts/acceptance/operator-totp.mjs`)
```

## The five steps on the story

| # | Step | How the kit checks it |
|---|---|---|
| 1 | Create a tenant: tenant id and state `active`; the password and secrets are not shown | `s62.sh` AC1: exit 0, `created`, `active`, a UUID; no password, token or client secret in stdout or stderr; the key was printed before the call |
| 2 | The invited admin signs in and sees only the new tenant | `s62.sh` AC2 runs `TestS62Acceptance`: it creates a tenant with the command, repoints its IdP at a test realm, signs the admin in and reads `/me` |
| 3 | The same key and request again: nothing new, same tenant id | AC3: exit 0, `already done, nothing new created`, same id, in JSON and in text |
| 4 | An email domain another tenant owns: a clear message, nothing created | AC4: exit 1, `domain_claimed`, still refused on a second try; the same key with another body is `idempotency_key_reuse` |
| 5 | Someone who is not an operator is refused | AC5: a tenant admin's sign-in is refused by Keycloak (exit 1); a tenant token is refused by the API (401 or 403, exit 1) |

## Limits

- **Step 2 repoints the IdP.** The API accepts only public https IdP hosts, so the test moves the command's tenant to a test realm after onboarding, as the S4 harness does (`pointIdPAt`).
- **The command is checked against the real API only on the stack.** Its unit tests (`internal/operatorcli`) use a fake server.
