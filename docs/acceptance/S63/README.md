# S63 acceptance kit: list and look up tenants with `nava-operator`

Story TICK-1480 · task TICK-1491 · design [ADR-016](../../adr/ADR-016-operator-tenant-management.md) D1 and D2. Builds on S62 (the command and its sign-in, `docs/acceptance/S62/`). Operator reference: [`docs/operator/onboarding.md`](../../operator/onboarding.md).

**Result: PASS** on a fresh stack in GitHub Actions on the final story branch ([run 50624045819](https://github.com/Navaladi2019/TicketingSystem/actions/runs/50624045819), workflow `acceptance-s63`, PR #1394 at `4fe21bb23`): all four steps, 19 checks, transcript ending in `s63: PASS`. Transcript: [`fresh-stack-run.txt`](fresh-stack-run.txt).

## What you can now do

Run `nava-operator tenant list` to see every tenant: id, name, state, email domains and creation date, newest first. A tenant whose setup is not finished says `provisioning` and how old it is. Run `nava-operator tenant show <id>` to see one. Both are reads: they change nothing.

The list is served by `GET /api/v1/operator/tenants` and `GET /api/v1/operator/tenants/{tenant}` on `nava-onboard`, through its own read-only database role, `nava_tenant_list`.

## Try it

From the repository root, with Docker, Go and Node.js:

```sh
make dev-ca
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh          # build, empty volumes, every service healthy
sh scripts/acceptance/s63.sh | tee docs/acceptance/S63/fresh-stack-run.txt   # ends with "s63: PASS"
```

By hand, after `sh docs/acceptance/guide/tools/seed.sh` and `sh docs/acceptance/guide/tools/tunnels.sh up`:

```sh
go build -o bin/nava-operator ./cmd/nava-operator
export NAVA_OPERATOR_API_URL=http://127.0.0.1:18082 NAVA_OPERATOR_ISSUER_URL=http://localhost:18081/realms/nava-operators
bin/nava-operator tenant list                      # --state provisioning, --domain acme.example, --limit 20, --all
bin/nava-operator tenant show <tenant-id>
```

`tenant list` and `tenant show` ask for the user name, the password and a one-time code. `node scripts/acceptance/operator-totp.mjs` prints the code.

The Bruno folder `S63` (`docs/acceptance/guide/bruno/S63/`) calls the two routes directly, with every refusal.

## The four steps on the story

The kit starts from a fresh stack, onboards two tenants with `nava-operator tenant create`, and adds a third left half set up (a `provisioning` row with its domain, written in SQL as an onboarding that stopped part way leaves it).

| # | Step | How the kit checks it |
|---|---|---|
| 1 | `tenant list` shows all three, newest first: id, name, state, domains, creation date; the half-finished one says `provisioning` and its age | `s63.sh` AC1: exit 0, the header, each id, a row with name, state and domain, `provisioning (` on the half-finished row, the order half, two, one; no password, token or secret in the output; `--output json` lists them too |
| 2 | `--state provisioning` shows only that one; `--domain` shows only its owner | AC2: only the half-finished tenant for the state; only tenant two for its domain; a domain nobody owns gives `No tenants.` |
| 3 | `tenant show <id>` prints one tenant; an unknown id is refused | AC3: the id and state in JSON, the age in text; an unknown id exits 1 with `HTTP 404` |
| 4 | A tenant's admin who calls the list is refused, and sees nothing | AC4: the admin's sign-in is refused (exit 1); the admin's token is refused by the API (HTTP 403, exit 1), with no tenant in the output |

## Limits

- **The half-finished tenant is written in SQL.** Onboarding in this stack always finishes, so the kit writes the row (with the audit entry the database requires) as `nava_onboard`, as the test fixtures do.
- **The seeded tenants are in the list too.** The checks look for the kit's own three by id and by their position relative to each other.
- **The command is checked against the real API only on the stack.** Its unit tests (`internal/operatorcli`) use a fake server; the API's tests (`internal/server`, `//go:build integration`) run against PostgreSQL.
