# S26 acceptance kit: another company's page shows our records through `<nava-records>` (TICK-803)

Kit task TICK-838 (PLAN-008 P8-33). Design: ADR-007 D7, D8, D9, and D1 as amended by ADR-007-A1 (the pair). The test list is RFC-017 §8, CI-E9. Story branch: `TICK-803/records-widget`.

**Status (2026-12-05): S26 PASSES on a fresh stack: all five criteria in Chromium, Firefox and WebKit, plus the recorded run without the hint (FAIL-UX, expected).** Playwright: 16 passed, 2 skipped (the FAIL-UX recording runs in Chromium only), 0 failed.

Fresh stack `nava-s26`, 11:19Z to 11:26Z, commit `3d341aa0` (this branch with the story branch `TICK-803/records-widget` merged in, including TICK-1282). The images were built in this run (`S26_SKIP_BUILD=0`) from `3d341aa0`. Their tag says `-dirty` only because the runner deletes the previous evidence files before the build (`build.txt` lists them); no source file differed. Bundle `nava-records.1.0.0-alpha.1.js`, `sha384-V6MJGIrmFU25qL1lo8sjFtG1gubDWv68XRNwhdAvW9OFnGikRumWg9rx3s1PBzPT`. Playwright 1.65.2. The volumes were deleted before the run. Evidence is in `evidence/`: one screenshot per step and engine, `kit-log.txt` (what each engine saw), `playwright.txt`, `setup.json` (every API request and answer, with no token), `host-config.json`, `kit-tenants.jsonl` (passwords removed), `build.txt`, `timings.txt` and `result.txt`.

**History.** The first kit run (images from `e2e7a0c6`) failed criterion 2 in all three engines. nava-core puts field-error pointers under `/data` (`/data/amount`) and the widget matched `/amount`, so no field showed its error (**Bug**). TICK-1282 (PR #1105) fixed the widget. On the fix's first fresh-stack run, criterion 2 failed again, this time because of the kit itself: it still required the page-level alert, which the widget correctly leaves out once every error lands on its field. The kit now checks the field errors strictly and only records the alert. The run after it (`6084fb21`) passed. The run above adds the exact CSP header check, the real-422 comparison and the `NAVA_ENV=dev` audit (below).

## What you can now do

- Put `<nava-records>` on a page served from your own web address, loaded from the platform with its integrity hash, under a strict Content Security Policy.
- Sign your users in once with the tenant's pair. The widget lists records with filters, opens one, and creates one, in your colours.
- Tokens are renewed behind the scenes. The widget never sends the user to a login page.
- A tenant that has not switched your app on sees the server's refusal and no data.

## Try it (about 16 minutes on a warm Docker cache, 25 cold)

From the repository root, Docker running, Git Bash or any POSIX shell, Node.js 22 and Go, port 5174 free:

```sh
sh docs/acceptance/S26/tools/run-kit.sh
```

`run-kit.sh` deletes the stack's volumes, then:

1. **Fresh stack.** Builds and starts the project `nava-s26` with `tools/compose.dev-origins.yaml` on top. That file sets `NAVA_ENV=dev` on nava-core: without it a tenant cannot list `http://localhost:5174` as an allowed origin (ADR-007 D13). The script checks that nava-core really runs with it.
2. **Kit tenants.** Runs `scripts/acceptance/embedding-tenants.sh --check` (TICK-853), which creates **Kit A** and **Kit B**, each with an upstream login realm, an admin and an agent. Each agent signs in with its pair.
3. **Setup.** Runs `tools/kit.mjs setup`:
   - The operator registers `kit-host` (redirect `http://localhost:5174/`, web origin `http://localhost:5174`).
   - Kit A's admin publishes `loan_application`, masks `incident.description` from everyone but A's admins, creates two incidents and one loan application, and enables `kit-host` for `http://localhost:5174`.
   - Kit B's admin writes B's row as **disabled**. B has not enabled the app; the `PUT` answer is B's pair.
   - `kit-host` access tokens are set to live 60 s in Keycloak.
   - It writes `host-config.json`. Each tenant's pair is its D13 `PUT` answer, unchanged.
4. **Browsers.** Runs `widget/e2e/kit/s26.spec.ts` (`WIDGET_E2E=kit`) in Chromium, Firefox and WebKit through the sample host `examples/host-app/` on `http://localhost:5174`.

You should see `s26: PASS`.

The seeded `tenant-a` and `tenant-b` are not used: a host sign-in with them would fail (ADR-007-A1 RR-A1-6).

| Story user | Kit user | Role here |
|---|---|---|
| operator | `operator@nava.test` (realm `nava-operators`, password and one-time code) | registers `kit-host` |
| tenant A admin | `admin@kit-a.test` (via `kit-idp-a`) | publishes the types and the mask, enables `kit-host` |
| tenant A agent | `agent@kit-a.test` | every browser step of criteria 1 to 4 |
| tenant B admin | `admin@kit-b.test` | writes B's `kit-host` row as disabled |
| tenant B agent | `agent@kit-b.test` | criterion 5 |

Every browser sign-in is real: the host button, then Keycloak, then the tenant's own login page, then back to the host. The authorization request is checked each time: `client_id=kit-host`, `scope=openid organization:<alias>`, `kc_idp_hint=<hint>`, S256. The passwords are dev-stack values printed by the fixture.

## The `NAVA_ENV=dev` override: why, and everything it changes

**Why:** the sample host runs on `http://localhost:5174`, and nava-core accepts an `http://` origin in a tenant's `allowed_origins` only with `NAVA_ENV=dev` (ADR-007 D13). Without it, Kit A's admin cannot enable `kit-host` for the host's origin. The override sets it on nava-core only. No other service reads it.

**Everything it changes** (audit of `NAVA_ENV` on the story branch, 2026-12-05). The flag is read once, `internal/platform/config/config.go:183` (`cfg.Dev = NAVA_ENV == "dev"`). It reaches exactly one place: `cmd/nava-core/main.go:111` → `server.WithDevOrigins` → `handlers.devOrigins` → `parseEmbeddingClient` → `embeddingclients.ValidOrigin(o, dev)` (`internal/embeddingclients/embeddingclients.go:314`). That validator has one caller, `PUT /api/v1/embedding-clients/{client_id}`. It changes one rule:

- On that write, an `allowed_origins` entry may be `http://localhost[:port]`, not only `https://…`. Every other origin rule still applies (lowercase, no path, query, fragment, userinfo or wildcard, no default port, at most 20), and it is still a tenant-admin write with `If-Match`, audit and `Idempotency-Key`.

It changes nothing else. Authentication and token validation, the client gate (`client_not_enabled`), CORS enforcement at request time (the `Origin` header is compared with the stored list and the code does not read the flag), tenant resolution and isolation, rate limits, and operator registration (whose loopback rule is unconditional) all behave the same with and without it. `http://127.0.0.1` is still refused even with the flag. So the kit runs under it.

## Real 422 fixture

`widget/test/fixtures/nava-core-422-record-invalid.json` is a 422 body exactly as nava-core sent it, captured from this kit (`POST /api/v1/records/loan_application`, applicant `X`, amount `5`). The widget test "a real nava-core 422 body" replays it through the SDK and the create view. Criterion 2 compares every live 422 with it (`status`, `code`, `type`, pointers and rules) and saves the live body as `evidence/<engine>-nava-core-422-record-invalid.json`. If nava-core changes its pointer form, the kit fails. If the widget stops matching it, the widget test fails. To refresh after an intended API change: copy one of the evidence bodies over the fixture, then rerun `npm test` in `widget/`.

## Host page and CSP

Every host document is served with `Content-Security-Policy: script-src 'self' http://localhost:18080; style-src 'self'`. Criterion 3 on TICK-803 was reworded to this policy, per the CTO's decision. It used to say `script-src 'self'`, which would block the bundle that criterion 5 loads from the platform URL. Criterion 3 asserts the header the host serves: it must equal exactly that, and any `'unsafe-*'`, `'nonce-…'`, hash source, `'strict-dynamic'` or wildcard fails it. The shared fixture also checks the same exact header, and that none of those sources appear, on every host document of every test, in the kit and in CI. So any inline script or style the widget added would be a violation.

## Acceptance criteria

| # | Criterion | What is asserted | Chromium | Firefox | WebKit |
|---|---|---|---|---|---|
| 1 | `view="list"`: A's incidents, filter inputs only for `x-nava-filterable` fields. `view="record"`: masked fields as the API returns them, arrays as read-only JSON. | Rows = A's 2 incidents. The filter legends equal the schema's flagged fields (`Priority`). The masked plaintext never shows. The record view equals the API's answer to the same token (the API omits `description` for the agent). `tags` (an array) shows as a JSON block with no input. | ✅ | ✅ | ✅ |
| 2 | `view="create"` renders `loan_application` (one SHOW/HIDE rule, one single-select), shows the server's field errors, and a double-click creates one record. | Purpose is a `<select>`. Company is hidden for `home` and shown for `business`. Invalid input gets nava-core's 422, which must equal the real-body fixture (`/data/amount` minimum, `/data/applicant` minLength), and one shown field error per `errors[]` entry. A double-click on valid input creates 1 record (checked by filtering on a unique applicant), and `nava-created` fires once. | ✅ | ✅ | ✅ |
| 3 | Zero CSP violations in three engines; the host's `--nava-*` and `::part()` change the look. | The header the host serves is exactly `script-src 'self' http://localhost:18080; style-src 'self'`, with no `'unsafe-*'`, nonce, hash or wildcard (also checked by the fixture on every host document). Zero `securitypolicyviolation`, no CSP console line. `::part(header)` is the host's teal and `::part(button)` its orange; the font is the host's Georgia. | ✅ 0 | ✅ 0 | ✅ 0 (see note) |
| 4 | When the token expires the widget calls `getToken()` again and continues; it never redirects to a login page. | 65 s after sign-in (tokens live 60 s): create, then list again. `getToken` went 2 → 5, the host refreshed once, no navigation off the host, no error. | ✅ | ✅ | ✅ |
| 5 | B's agent, signed in with B's pair, sees `client_not_enabled` and no data. A run without `kc_idp_hint` shows the username form once, then continues. The bundle's SRI matches. | Every `nava-error` is `403 client_not_enabled`, zero rows, and A's tenant id is never shown. The widget `<script>` has the manifest's `src`, `integrity` (`sha384-V6MJ…PBzPT`) and `crossorigin="anonymous"`, and the element is defined. | ✅ | ✅ | ✅ |
| 5 | FAIL-UX, expected (D1-A1.5), one recording | The hint is stripped from the authorization request. Keycloak shows "Sign in to your account" with only a username field. After the username it offers "Sign in with Kit A"; the user takes it, signs in at `kit-idp-a`, and the list loads. | ✅ recorded | skipped (one recording) | skipped |

Criterion 6 (`describeTotal`) is not in this kit's five. The widget's Playwright and unit tests cover it (TICK-834).

### Criterion 2: what each engine saw

```
422 errors [{"pointer":"/data/amount","rule":"minimum"},{"pointer":"/data/applicant","rule":"minLength"}];
shown against fields: ["minLength","minimum"]; page alert: ""
```

All three engines saw the same (`kit-log.txt`, `*-c2-field-errors.png`). A double-click created one record per engine: `LOAN0000002`, `LOAN0000003`, `LOAN0000004`.

### Note on WebKit and screenshots

Each Playwright screenshot in WebKit adds a `<style>` element to the page, and the host CSP blocks it. That report comes from the screenshot, not the widget. The kit's `shot()` takes out exactly the reports raised during its own screenshot call (inline `style-src-elem` with no source, plus the matching console lines) and logs each removal in `kit-log.txt`. Any other report still fails the test. The same WebKit tests without screenshots report zero, as does the CI cross-origin run, which takes no screenshots.

## CI-E9 cross-origin (the `widget` job)

`make widget-e2e` also runs `widget/e2e/cross-origin/host-app.spec.ts` in Chromium, Firefox and WebKit. It uses this sample host on `http://localhost:5174` against a stub platform on `http://127.0.0.1:4180`. The stub has nava-core's CORS answers, `/embed/v1/` with the SRI manifest, and an OIDC stub that refuses an authorization request without the pair. Green on PR #1103: 15/15 cross-origin tests, zero `securitypolicyviolation`, and the canary confirms the detector fires. The real CORS gate, client gate and Keycloak are this kit's job; CI has no stack in that job (`docs/quality/widget-browser-tests.md`).

## Isolation check

Kit B's agent, with B's own pair, gets `403 client_not_enabled` on every widget call and sees no rows. The page never shows A's tenant id. A's row enables `kit-host` and B's row is disabled (`setup.json`). The adversarial suite (other origins, forged headers, other tenants' rows) is TICK-818's, in CI. The kit does not repeat it.

## Not included

- **Criterion 6** (`describeTotal`): the widget's tests, above.
- **Production CSP with a CDN:** the kit serves the bundle from nava-core's `/embed/v1/`.
- **Visual diffs:** screenshots are evidence, not baselines.

## Known limits

- **Runs once per fresh stack.** `kit.mjs setup` writes the `kit-host` rows without `If-Match`.
- **Dev origins only.** `http://localhost` needs `NAVA_ENV=dev` (the override file). Production origins are https.
- **Docker on Windows:** run from Git Bash.
