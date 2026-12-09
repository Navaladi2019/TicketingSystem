# S46 acceptance kit: console foundation (sign in, see who you are, sign out)

Story TICK-1369 · kit task TICK-1378 (PLAN-014 P14-06) · ADR-013 D2, D3, D4, D6, D7 · ADR-013-E1 (tenant display name).

**Result: PASS** on a fresh stack at the story PR head (#1198): images on tag `97b5d7f25aaf` (branch `TICK-1369/s46-console-foundation` at `97b5d7f25`, after #1182, #1194 and #1195), project `nava-t1369`, 13 `nava/*` containers, 2026-12-09. The first PASS was at `d984fe2` (TICK-1378). Transcript: [`fresh-stack-run.txt`](fresh-stack-run.txt). Screenshots: [`evidence/`](evidence/). The reviewer re-runs it for the story's acceptance.

## What you can now do

Open the console at the address `nava-core` serves. The browser goes to Keycloak and comes back signed in. The header shows your name, and the side menu shows the tenant's display name and your role. Never an email. A tenant with no display name shows no tenant label at all. Reload, or open a second tab, and you stay signed in with no prompt. Sign out in one tab and every other tab signs out too. No token is kept in any browser storage.

## Try it (about 15 minutes, most of it image builds)

From the repository root, on the story branch, with Docker, Go and Node.js (`widget/.nvmrc`):

```sh
make dev-ca                                            # once per checkout: Temporal's dev certificates
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh                   # build, empty volumes, every service healthy
sh scripts/acceptance/s46.sh | tee docs/acceptance/S46/fresh-stack-run.txt
```

You should see `PASS` on every line and a closing `s46: PASS`. The exit status is 0 only then. Screenshots land in `docs/acceptance/S46/evidence/`. The HAR of every browser run is in `console/test-results/` and the Playwright report in `console/playwright-report/`. If another stack holds the default ports, set `COMPOSE_PROJECT_NAME`, `NAVA_CORE_PORT` and `KEYCLOAK_PORT` in the same shell first (`compose.yaml`, header).

`s46.sh` does this, in order:

1. Seeds tenants A and B (`docs/acceptance/guide/tools/seed.sh`).
2. As `admin@tenant-a.test`, reads `GET /api/v1/tenant/settings/display-name`, then sends `PUT` with `{"display_name":"Acme Corp"}` and that response's `ETag` in `If-Match` (ADR-013-E1). Then checks, with bob's `GET /api/v1/me`, that tenant B has no name. A fresh stack never sets one, and the realm has no tenant B admin who could. A stack where it is set stops here with exit 2.
3. Creates one tenant A incident as `admin@tenant-a.test`. Its id is "the old tenant's record id" in AC3.
4. Runs the API checks (AC3 API part, AC4) with `curl`. Tokens come from the `nava-test` client (password grant, dev-only users).
5. Runs `console/e2e/s46-kit.spec.ts` in Chromium against `CONSOLE_URL`, with the HAR contract, storage and axe guards on. It saves the screenshots.

## Acceptance criteria

The users are the realm's dev-only users (`docs/acceptance/guide/bruno/environments/local.bru`): tenant A's fulfiller `alice@tenant-a.test`, requester `requester-emea@tenant-a.test`, tenant admin `admin@tenant-a.test`, and tenant B's `bob@tenant-b.test`. The story text says `acme`. In the stack that is tenant A, whose display name the kit sets to `Acme Corp`.

| # | Criterion | How the kit checks it | Evidence |
|---|---|---|---|
| AC1 | Open `/`: the browser goes to Keycloak. After sign-in the console shows your display name and the tenant's display name, never an email. A tenant with no name shows no tenant label (E1-10). | For each of the three tenant A users: `/` shows Keycloak's form. After sign-in the side menu reads `Acme Corp · <role>`, and the account menu shows a non-empty name with no `@`. Then tenant B: no `tenant-name` element, and the page text holds no tenant B alias, domain or id. | `evidence/ac1-fulfiller.png`, `ac1-requester.png`, `ac1-tenant-admin.png`, `ac1-tenant-b-no-label.png` |
| AC2 | Reload, and open a second tab: no sign-in prompt while the Keycloak session lives. | After a reload the shell is back and there is no `#username` field. A second tab opens signed in. | `evidence/ac2-second-tab-no-prompt.png` |
| AC3 | Sign out in one tab: the other tab drops its session and shows the signed-out state. The old tenant's record id gives the reference 404 after signing in as another tenant. | Browser: tab 2 shows `state-signed-out` and no shell. As bob (tenant B), `/workspace/records/incident/<A's id>` shows the reference 404. API: bob's `GET /api/v1/records/incident/<A's id>` is the same `404` and `code` as an id that does not exist. | `evidence/ac3-second-tab-signed-out.png`, `ac3-tenant-b-reference-404.png`, transcript line `AC3 api` |
| AC4 | `GET /api/v1/principals?id=…` with your own and another tenant's ids returns only yours. `GET /api/v1/entity-types/incident/capabilities` matches what the API lets you do. | Alice asks for her id and bob's and gets back exactly her own. For alice and tenant A's admin: `ops` holds `create` only if `POST /api/v1/records/incident` answers `201` (else `403`), and `read` only if the caller can read a record it can see: the incident it just created answers `200` (with no create, listing incidents answers `200`). Without `read`, admin-a's incident answers `403` or `404`. `ops` lists what the caller has on at least one record; it is a hint, and each record is still authorized on its own, so a `404` on someone else's record does not contradict `read`. | transcript lines `AC4 principals`, `AC4 capabilities` |
| AC5 | The console CI job is green: CSP headers, no token in storage, no call outside `openapi.yaml`, axe clean, canary harness red on both negative fixtures and green otherwise. | Not run by the kit. Read the `console` job of the story PR's `ci` run (`gh pr checks <story PR>`). It runs `make console-test`, `make console-e2e` (the guard suite and its negative tests in Chromium, Firefox and WebKit), `make console-airgap`, `make console-hashed` and `make console-embed`. The canary harness is TICK-1379's (P14-07). | the PR's `console` job and its `console-playwright-report` artifact (HARs) |

## How each check can fail

The kit compares values; it does not only print them. AC1 fails if the tenant label is missing or wrong, if the name has an `@` or is empty, if tenant B shows any label, or if any guard reports a breach. AC2 fails if Keycloak's form appears after the reload or in the second tab. AC3 fails if the second tab keeps its shell for 5 s after the sign-out, if bob does not get the reference 404 page, or if the API answer for tenant A's record differs in status or `code` from a missing id. AC4 fails if tenant B's id comes back, or if `ops` and the API disagree in either direction. A broken setup step (`/health/ready`, seed, a token, the display-name `PUT`, the incident create) stops the run with exit 2 and the step named.

Every browser test runs through `console/e2e/guards/fixture.ts`. On the real stack too, it fails on any request outside `api/openapi.bundled.yaml` (CI-C1), on `Acme Corp` in a URL or a console log line (ADR-013-E1), on a token or an unlisted key in storage (CI-C3), on a serious or critical axe finding (CI-C7), and on a CSP violation or a page error.

## Not included

- **Switching between tenants with one user.** The seeded users each belong to one organization, so the stack cannot show a tenant switch without a new realm fixture. The switch is covered in CI by `console/e2e/guards.spec.ts` against the stub provider in three engines: fresh calls with only the new tenant's token, the new tenant's name, nothing in storage.
- **A record screen.** There is none yet. The reference 404 in the browser is the console's not-found state at the record URL. The API 404 is checked with `curl`. When a record screen lands, its task adds the in-console API check to the guard suite.
- **The screen-reader pass (NVDA, VoiceOver).** It is manual, once per release (`docs/quality/release-checklist.md`).

## Known limits

- **Firefox and WebKit on the stack.** `s46.sh` runs Chromium only. The `console_e2e` stack case runs `session.spec.ts` in all three engines, on the full tier.
