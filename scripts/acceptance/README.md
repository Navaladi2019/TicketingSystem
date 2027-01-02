# Acceptance scripts

Helpers for the story acceptance kits in `docs/acceptance/`. Run them from the repository root, against a fresh stack (`fresh-stack.sh`). They are acceptance tools, not CI steps.

| Script | What it does |
|---|---|
| `fresh-stack.sh` | Builds this checkout's images, recreates the stack from empty volumes and waits until every service is healthy. |
| `image-tag.sh` | Prints this checkout's image tag (`NAVA_IMAGE_TAG`). |
| `check-images.sh` | Checks that the running stack uses this checkout's images. |
| `s13.sh` | S13 kit: runs `nava audit verify` on each sample and compares the output with the expected file. |
| `embedding-tenants.sh` | Embedding kits (S23, S26): prepares two onboarded tenants and prints their sign-in values. See below. |
| `platform-audit.sh` | S33 kit: onboards tenant Kit P and checks its `platform_audit_log` entries, the tenant roles' `42501`, the auditor's read and export, and a group-sync pointer deletion. One PASS or FAIL per criterion. See `docs/acceptance/S33/README.md`. |
| `s37.sh` | S37 kit: checks the AI configuration and the fake model on the stack, runs the Bruno folder `S37` as the administrators of two tenants, then reads the database. One PASS or FAIL per check; it runs once per stack. `s37-tests.sh` runs the tests behind the checks, by name. See `docs/acceptance/S37/README.md`. |
| `s38.sh` | S38 kit: an AI agent's step in a workflow with a scripted model: accept, reject, four kills of `nava-worker`, the texts in Temporal's histories, the refused publish, a stop and tenant B. It needs the kit's own `nava-worker` (`make acceptance-s38`). One PASS or FAIL per check; it can run twice on one stack. See `docs/acceptance/S38/README.md`. |
| `s78.sh` | S78 kit: publishes workflows that start on a date, with a 1-minute sweep, and checks the story's five steps, `when` on updates and tenant B. One PASS or FAIL per check; it can run twice on one stack. See `docs/acceptance/S78/README.md`. |
| `s80.sh` | S80 kit: the operator's command for ready-made actions, then the story's five steps, the handbook's contract example with its requests and answers, and tenant B. One PASS or FAIL per check; it can run twice on one stack. See `docs/acceptance/S80/README.md`. |
| `s85.sh` | S85 kit: switches a connector on, rotates both master key pairs with the commands of `docs/operator/secret-keys.md` while secrets are read and replaced, looks for a marker value in a dump, the logs and the audit export, and restores deleted wraps. It also has single commands for a rotation by hand. See `docs/acceptance/S85/README.md`. |
| `s88.sh` | S88 kit: reads a workflow's board, retries failed runs through the API (Bruno folder `S88-kit`) and in Chromium (`console/e2e/s88-kit.spec.ts`), sends two retries at once, and makes a run fail right after its change was saved. One PASS or FAIL per check; it can run twice on one stack. See `docs/acceptance/S88/README.md`. |
| `s89.sh` | S89 kit: walks the story's checks on the runs of a ticket through the API (Bruno folder `S89-kit`) and in Chromium (`console/e2e/s89-kit.spec.ts`), then ends a run in Temporal and waits for the run check, every minute here. One PASS or FAIL per check; it can run twice on one stack. See `docs/acceptance/S89/README.md`. |
| `s90.sh` | S90 kit: saves, checks, publishes and switches off workflows through the API (Bruno folder `S90-kit`), then reads the runs from the database. One PASS or FAIL per check; it can run twice on one stack. See `docs/acceptance/S90/README.md`. |
| `s103.sh` | S103 kit: stops Temporal, then the relay, then blocks its claims, and checks the emails to both people, the rule tests and tenant B. One PASS or FAIL per check; it can run twice on one stack. See `docs/acceptance/S103/README.md`. |

## embedding-tenants.sh

The embedding kits sign in with the ADR-007-A1 D1-A1.3 pair. `organization_alias` is `t-<tenant_id>` and `idp_hint` is `idp-<tenant_id>`. The seed tenants (`tenant-a`, `idp-tenant-a`) do not follow these names, and they are not renamed (RR-A1-6). So the kits use two tenants created through onboarding.

```sh
sh scripts/acceptance/embedding-tenants.sh > kit-tenants.jsonl
sh scripts/acceptance/embedding-tenants.sh --check > kit-tenants.jsonl   # also proves the sign-in works
```

Run it in the shell that started the stack, so `COMPOSE_PROJECT_NAME` and the ports are the same. It needs Docker and Go. For each of "Kit A" and "Kit B" it:

1. Onboards the tenant as `operator@nava.test` (realm `nava-operators`, one-time code from `scripts/acceptance/operator-totp.mjs`) through `nava-onboard`, with a fixed idempotency key. The domain is `kit-a.test` or `kit-b.test`.
2. Creates the upstream IdP realm `kit-idp-a` or `kit-idp-b`, with an admin and an agent user, and points the tenant's `idp-<uuid>` at that realm.
3. Creates both users in the `nava` realm as users of that IdP: a federated link, membership of the organization, and no local password. The admin goes in `/t/<id>` and `/t/<id>/admins`, the agent in `/t/<id>`. Then it runs `nava-groupsync --once` until both users are principals of the tenant.

stdout has one JSON line per tenant, Kit A first:

```json
{"tenant_id":"<uuid>","admin_user":"admin@kit-a.test","agent_user":"agent@kit-a.test","password":"dev-only-kit-a","organization_alias":"t-<uuid>","idp_hint":"idp-<uuid>"}
```

Progress goes to stderr. The script is idempotent: a second run on the same stack creates nothing and prints the same lines. The tenant ids depend only on the seeded operator and the fixed keys, so they are the same on every fresh stack. `--check` signs in each tenant's agent through `nava-web` with PKCE, `scope=openid organization:<alias>` and `kc_idp_hint=<idp_hint>`. It fails unless the token's `organization` claim is exactly the alias and `GET /api/v1/me` answers 200 for that tenant.

The script does not call `GET /api/v1/embedding-clients/kit-host`. The kits check the pair against that route (TICK-815). The passwords are dev-stack values only. The code is in `tools/acceptance/kittenants`.
