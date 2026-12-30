# S23 acceptance kit: a tenant admin lets a registered host app call the API from its own web origin (TICK-802)

Kit task TICK-819 (PLAN-008 P8-14). Design: ADR-007 D1, D2, D3, D5, D6, D13, amended by ADR-007-A1 (the pair). The test list is RFC-017 §8. Story branch: `TICK-802/embedding-gate`.

**Status (2026-12-04): S23 PASSES on a fresh stack: all 5 criteria.** Fresh stack `nava-s23`, 20:24Z to 20:43Z (19 min, two image builds), from `a41f4fa7`: `TICK-802/embedding-gate` with TICK-1276 (PR #1087) merged, plus this kit. The pre-S23 build was `28edf3f5`. Bruno S23: 38/38 requests, 135/135 tests. `nava audit verify`: exit 0. Every database check in `run-kit.sh` passed. Evidence: `evidence/` (`result.txt`, `build.txt`, `timings.txt`; one JSON file per request, with no credentials). The image tag reads `-dirty`; the only untracked files then were `evidence/`, and `build.txt` lists no modified tracked file.

## What you can now do

- As the operator, register a host app once. As a tenant admin, switch it on for your tenant and list the web addresses it runs on.
- The host app signs your users in with the two names the platform gives it, then calls the API from its own pages with the user's own token.
- The API refuses another tenant, another web address, a host app you switched off, and a host app that has used up its share of your tenant's request rate. Your own users keep working while it is throttled.
- The audit log shows which host app each change came through.

## Try it (about 25 minutes, most of it two image builds)

From the repository root, on the story branch, Docker running, Git Bash or any POSIX shell, Node.js 22 and Go:

```sh
sh docs/acceptance/S23/tools/run-kit.sh     # or: make acceptance-s23
```

`run-kit.sh` deletes the stack's volumes (`docker compose down -v`), then:

1. starts a fresh stack on the build the story branch was cut from (`PRE_REF`, default `28edf3f5`), in the sibling worktree `../s23-pre`. Every audit entry this build writes is envelope v1;
2. runs the kit fixture `scripts/acceptance/embedding-tenants.sh` (TICK-853). It onboards **Kit A** and **Kit B**, each with an upstream login realm (`kit-idp-a`, `kit-idp-b`) holding an admin and an agent. Their onboarding writes the tenants' first audit entries, as v1;
3. upgrades the same stack to this checkout (S23's migrations run), applies S23's realm delta with the shipped `tools/realm-upgrade/realm-upgrade.mjs` (see "Upgrade finding" below), and runs the fixture again with `--check`. The fixture must print the same two lines and sign each agent in with its pair;
4. registers `kit-host` as the operator (`tools/kit.mjs register`, `POST /api/v1/operator/embedding-clients`), then checks there is exactly one `platform_audit_log` row (`create`, `embedding_client_registry`, `kit-host`, `operator:<sub>`), read as `nava_onboard`, and no new row in either kit tenant's `audit_log` (ADR-004-A3 PA-5);
5. runs Bruno folder **S23 embedding gate** (`docs/acceptance/guide/bruno/S23/`);
6. runs the offline verifier `nava audit verify` on Kit A's audit export, which S23.38 saved;
7. reads the database: both tenants' `embedding_client` rows, Kit A's audit rows by envelope version and `via_client_id`, and still one `platform_audit_log` row.

You should see `s23: PASS`. The folder runs once per fresh stack, because the first PUT creates tenant A's row without `If-Match`.

The seeded `tenant-a` and `tenant-b` are not used: their names do not follow the pair, so a host sign-in with them would fail (ADR-007-A1 RR-A1-6).

| Story user | Kit user | What they do here |
|---|---|---|
| operator | `operator@nava.test` (client `nava-operator-cli` in realm `nava-operators`, password and one-time code) | registers `kit-host` |
| tenant A admin | `admin@kit-a.test` (brokered by `kit-idp-a`) | enables, reads, throttles and disables `kit-host` for Kit A; exports the audit log |
| tenant A agent | `agent@kit-a.test` | calls the API through `kit-host` and through the first-party client `nava-web` |
| tenant B admin | `admin@kit-b.test` | tries to change `kit-host` from tenant B |
| tenant B agent | `agent@kit-b.test` | signs in through `kit-host`; tenant B never enabled it |

The passwords are dev-stack values that the fixture prints (`dev-only-kit-a`, `dev-only-kit-b`). Every sign-in is the PKCE authorization-code flow through the tenant's upstream login: the kit users are brokered and have no platform password. The PKCE helper is `docs/acceptance/guide/bruno/lib/s23.js` (source `docs/acceptance/guide/build/kits_s23.py`). For `kit-host` it takes the `GET`/`PUT /api/v1/embedding-clients/kit-host` response object and always sends `scope=openid organization:<organization_alias>` and `kc_idp_hint=<idp_hint>`. Bruno sets the `Origin` header on each call.

## Acceptance criteria

| # | Criterion | Steps | What is asserted | Result |
|---|---|---|---|---|
| 1 | Before A enables `kit-host`, `GET /api/v1/records/incident` answers 403 `client_not_enabled`. After the PUT with `https://host-a.example` it answers 200, and the PUT and a later GET return A's `organization_alias` and `idp_hint`. After `state = disabled` it answers 403 again. | S23.7–S23.13, S23.35–S23.36 | S23.7: before the PUT, A's GET is the one 404 `not_found`. S23.9: 403 `client_not_enabled`. S23.10: 200, version 1, share 0.5, `ETag W/"1"`. S23.10 and S23.11 compare the pair with the fixture line: `t-<tenant>` and `idp-<tenant>`. S23.12 signs in with the GET object. S23.13: 200. S23.35: disabled, version 3. S23.36: 403 `client_not_enabled`, not 429: the gate runs before the limiter. | ✅ S23.7: 404 `not_found`, no `instance`. S23.9: 403 `client_not_enabled`. S23.10: 200, version 1, share 0.5, `W/"1"`, pair `t-feeaad30-…` / `idp-feeaad30-…`, which equals the fixture line. S23.11: the same pair and version. S23.13: 200. S23.35: disabled, version 3, share 0.01. S23.36: 403 `client_not_enabled`. (`evidence/S23-7.json` … `S23-13.json`, `S23-35.json`, `S23-36.json`) |
| 2 | `Origin: https://evil.example` answers 403 `origin_not_allowed`. No `Origin` answers 200. Every response, 401, 403 and 429 included, carries `Access-Control-Allow-Origin` and `Vary: Origin`. A preflight answers with the ADR's methods and headers and `Max-Age: 7200`. | S23.14–S23.17, and the CORS checks on S23.9, S23.13, S23.18, S23.26, S23.33, S23.36 | S23.14: 403 `origin_not_allowed`, the origin echoed. S23.15: 200 with no CORS headers. S23.16: 204, `GET, POST, PUT, PATCH, DELETE`, `Authorization, Content-Type, Idempotency-Key, If-Match, Nava-SDK`, `7200`. S23.17: 401 with the headers. Never `Allow-Credentials`. | ✅ S23.14: 403 `origin_not_allowed` with `Access-Control-Allow-Origin: https://evil.example` and `Vary: Origin`. S23.15: 200 with no CORS headers. S23.16: 204 with the ADR's methods, headers and `Max-Age: 7200`. S23.17: 401 with the CORS headers. Every 403 and the 429 also carry them. (`evidence/S23-14.json` … `S23-17.json`) |
| 3 | Tenant B's agent signs in through `kit-host` with B's pair and gets a token, and every call with it answers 403 `client_not_enabled`. With A's alias and B's IdP hint, the token has no `organization` claim and every call answers 401 `tenant_unresolved`. B's PUT cannot change A's row. | S23.20–S23.31 | S23.20: the token names B's organization. S23.21–S23.24: list, `/me`, create and a call with no `Origin` all answer 403. S23.25: this is the one request built by hand, with A's alias and B's hint; the token has no `organization` claim. S23.26–S23.27: 401 `tenant_unresolved`. S23.28: B's PUT (disabled, evil origin) creates B's own row, with B's pair. S23.29: A's row keeps version 1, enabled, the same origin, and A's host call still answers 200. S23.30 and S23.31: B's update without `If-Match` gets 428, and with a stale one gets 412 with the current `ETag`. | ✅ S23.20: the token names B's organization. S23.21–S23.24: 403 `client_not_enabled` on all four calls, and the bodies do not name tenant A. S23.25: the token has no `organization` claim. S23.26–S23.27: 401 `tenant_unresolved`. S23.28: B's row (disabled, `https://evil.example`, version 1, B's pair). S23.29: A's row is still version 1, enabled, `https://host-a.example`, and A's host call answers 200. S23.30: 428. S23.31: 412 with `W/"1"`. `db-after.txt` shows each tenant with exactly its own row. |
| 4 | A record created through `kit-host` shows in the audit log with `actor_principal_id` = the agent and `via_client_id = kit-host`. One created with the first-party client has `via_client_id` null. The offline verifier accepts the exported chain mixing v1 and v2 entries. | S23.18–S23.19, S23.37–S23.38; run-kit steps 6–7 | S23.37 waits until both create entries are sealed (up to 360 s). S23.38 checks the export: v1 envelopes have no `envelope_version` or `via_client_id`, and v2 envelopes are present. The `kit-host` record has `via_client_id: "kit-host"`, the `nava-web` record has `null`, and both have the agent's principal id (`/me` `user_id`, S23.5). Step 6: `nava audit verify` exits 0. Step 7: Kit A has rows via `kit-host`, and Kit B has none. The read API does not return `via_client_id` yet; decision 2026-12-04 (TICK-817) says to check it in the export. | ✅ S23.37: both entries sealed after 131 s, with the agent as actor. S23.38: the export has 4 v1 and 8 v2 entries. INC0000001 (through kit-host) has `via_client_id: "kit-host"`; INC0000002 (through `nava-web`) has `null`; both name the agent's principal. `verify.txt`: `ok: seq 1..11 from genesis … 11 entries, 0 stubs, 1 unsealed`, exit 0. `db-after.txt`: Kit A has 1 record row via kit-host, Kit B has 0. (`evidence/kit-a-audit-export.jsonl`) |
| 5 | Exhausting `kit-host`'s share answers 429 to `kit-host` only. The first-party client in the same tenant still gets its full burst. | S23.32–S23.34 | S23.32: share 0.01, so the sub-bucket holds one token. S23.33: 150 `kit-host` calls on one connection; at most a few pass and the rest answer 429 `rate_limited` with `Retry-After` and the CORS headers. S23.34: right after, `nava-web` sends the tenant's burst (100) less what `kit-host` spent, all at once, and every request answers 200. If the refused calls had spent tenant tokens, about 150 would be missing. | ✅ S23.32: share 0.01, version 2. S23.33: 150 kit-host calls: 2 got 200 and 148 got 429 `rate_limited` with `Retry-After` and the CORS headers. S23.34: 98 `nava-web` requests at once (100 less the 2 kit-host spent), all 200. (`evidence/S23-32.json` … `S23-34.json`) |

**Isolation check.** Tenant B's `kit-host` token is refused on every call, even though tenant A enabled the same host app (S23.21–S23.24). The answers never name tenant A. A token that names A's organization but comes from B's IdP resolves to no tenant (S23.26). B's PUT writes only B's row, and A's row and A's host app are unchanged (S23.28–S23.29). Kit B has no audit row via `kit-host` (step 7). The export names only tenant A (S23.38). The adversarial suite (forged headers, other origins, other tenants' rows) is TICK-818's, in CI; the kit does not repeat it.

**Registration (D-A3-6, PA-5).** `platform-audit.txt` shows exactly one `platform_audit_log` row: `create`, `embedding_client_registry`, `kit-host`, `operator:00000000-0000-4000-8000-00000000f001`, read as `nava_onboard`. Kit A's and Kit B's `audit_log` stayed at 4 → 4 rows around the registration. It is still one row after the S23.2 replay.

## Upgrade finding: the realm change has no upgrade path

**Severity: Breaks under upgrade.** S23 changes `deploy/compose/keycloak/import/realm-nava.json`. It gives `service-account-nava-onboarding` the `create-client` and `view-clients` roles, and it pins the realm's client-registration policies; the authenticated "Allowed Client Scopes" policy becomes `basic, nava-idp, nava-api-audience, organization` with no default scopes. Keycloak imports that file only into a realm that does not exist yet (`deploy/compose/README.md`). So a stack upgraded from before S23 keeps the old realm. There, `POST /api/v1/operator/embedding-clients` answers 500: Keycloak refuses nava-onboard's client registration with `403 insufficient_scope`. The first kit run found this (request `9fe7a94103e5a4facb13e07c6ed83496`).

A fresh stack is not affected. The kit upgrades a stack on purpose, to get real v1 audit entries for AC4, so it runs the shipped realm upgrade step, `tools/realm-upgrade/realm-upgrade.mjs`. The step reads the delta from this checkout's `realm-nava.json`, not from a hand-written copy, as S14's kit did for its realm change. An existing deployment needs the same step; TICK-1277 ships it (idempotent, tested against a realm imported from the pre-S23 file) with a line in `docs/operator/onboarding.md`. It does not fail an acceptance criterion: the criteria are about the API on a stack that has S23's realm.

## Not included

- **Browser readability (CI-E3).** S4's spike evidence and the P8-07 handler tests cover it. The kit checks the response headers only.
- **The widget and the SDK sign-in docs.** They belong to S26 (TICK-803) and TICK-838.
- **Integration (server-side) host apps.** `kind: integration` was S24 (TICK-804). ADR-007-A3 withdrew it: the registration is refused since TICK-1898, and S91 replaces it.
- **Rate-limit numbers as a budget.** AC5 checks who gets throttled, not latency.

## Known limits

- **Runs once per fresh stack.** A second run on the same stack fails at S23.10, because the row exists and the PUT needs `If-Match`.
- **The pre-S23 build is pinned.** `PRE_REF` is the `main` commit the story branch was cut from. If `main` is merged into the story branch again, the default still works, because only S23's migrations run at the upgrade.
- **Rate limits are per replica** (AR-S23-01). The stack runs one `nava-core`.
- **Docker on Windows:** run from Git Bash. The scripts set `MSYS_NO_PATHCONV` (TICK-623).
