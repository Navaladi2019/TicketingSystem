# S26 acceptance kit: another company's page shows our records through `<nava-records>` (TICK-803)

Kit task TICK-838 (PLAN-008 P8-33). Design: ADR-007 D7, D8, D9, and D1 as amended by ADR-007-A1 (the pair). The test list is RFC-017 §8, CI-E9. Story branch: `TICK-803/records-widget`.

**Status (2026-12-05): S26 does NOT pass yet. Criterion 2 fails in all three engines; criteria 1, 3, 4 and 5 pass.** On a fresh stack, nava-core returns record field errors with pointers under `/data` (`/data/amount`). The widget matches `/amount`, so it never shows a field error next to its field (**Bug**). Fix task: **TICK-1282**, assigned to the widget's engineer. This kit runs criterion 2 again once that fix merges. The story is not handed over until then.

Fresh stack `nava-s26`, 10:18Z to 10:34Z, commit `9bd079ce`. Images were built from `e2e7a0c6` (this branch's base: same nava-core, same embedded widget bundle) and the volumes were deleted (`S26_SKIP_BUILD=1`). Playwright 1.65.2. Evidence is in `evidence/`: one screenshot per step and engine, `kit-log.txt` (what each engine saw), `playwright.txt`, `setup.json` (every API request and answer, no token), `host-config.json`, `kit-tenants.jsonl` (passwords removed), `build.txt` and `timings.txt`.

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

You should see `s26: PASS`. Today you see `s26: FAILED` with criterion 2 red in three engines.

The seeded `tenant-a` and `tenant-b` are not used: a host sign-in with them would fail (ADR-007-A1 RR-A1-6).

| Story user | Kit user | Role here |
|---|---|---|
| operator | `operator@nava.test` | registers `kit-host` |
| tenant A admin | `admin@kit-a.test` (via `kit-idp-a`) | publishes the types and the mask, enables `kit-host` |
| tenant A agent | `agent@kit-a.test` | every browser step of criteria 1 to 4 |
| tenant B admin | `admin@kit-b.test` | writes B's `kit-host` row as disabled |
| tenant B agent | `agent@kit-b.test` | criterion 5 |

Every browser sign-in is real: the host button, then Keycloak, then the tenant's own login page, then back to the host. The authorization request is checked each time: `client_id=kit-host`, `scope=openid organization:<alias>`, `kc_idp_hint=<hint>`, S256. The passwords are dev-stack values printed by the fixture.

## Host page and CSP

Every host document is served with `Content-Security-Policy: script-src 'self' http://localhost:18080; style-src 'self'`, and the shared fixture fails a test unless the header is exactly that. **Spec drift, flagged to the story owner:** criterion 3 says `script-src 'self'`, but criterion 5 loads the bundle from the platform URL, which that policy blocks. The host adds only the platform origin. There is still no `'unsafe-inline'`, `'unsafe-eval'` or nonce, so any inline script or style from the widget is still a violation. A host that self-hosts the bundle can use the literal policy. The widget's CI tests prove that policy same-origin.

## Acceptance criteria

| # | Criterion | What is asserted | Chromium | Firefox | WebKit |
|---|---|---|---|---|---|
| 1 | `view="list"`: A's incidents, filter inputs only for `x-nava-filterable` fields. `view="record"`: masked fields as the API returns them, arrays as read-only JSON. | Rows = A's 2 incidents. The filter legends equal the schema's flagged fields (`Priority`). The masked plaintext never shows. The record view equals the API's answer to the same token (the API omits `description` for the agent). `tags` (an array) shows as a JSON block with no input. | ✅ | ✅ | ✅ |
| 2 | `view="create"` renders `loan_application` (one SHOW/HIDE rule, one single-select), shows the server's field errors, and a double-click creates one record. | Purpose is a `<select>`. Company is hidden for `home` and shown for `business`. Invalid input gets nava-core's 422 and one shown field error per `errors[]` entry. A double-click on valid input creates 1 record (checked by filtering on a unique applicant), and `nava-created` fires once. | ❌ field errors | ❌ field errors | ❌ field errors |
| 3 | Zero CSP violations in three engines; the host's `--nava-*` and `::part()` change the look. | Fixture: exact CSP header, zero `securitypolicyviolation`, no CSP console line. `::part(header)` is the host's teal and `::part(button)` its orange; the font is the host's Georgia. | ✅ 0 | ✅ 0 | ✅ 0 (see note) |
| 4 | When the token expires the widget calls `getToken()` again and continues; it never redirects to a login page. | 65 s after sign-in (tokens live 60 s): create, then list again. `getToken` went 2 → 5, the host refreshed once, no navigation off the host, no error. | ✅ | ✅ | ✅ |
| 5 | B's agent, signed in with B's pair, sees `client_not_enabled` and no data. A run without `kc_idp_hint` shows the username form once, then continues. The bundle's SRI matches. | Every `nava-error` is `403 client_not_enabled`, zero rows, and A's tenant id is never shown. The widget `<script>` has the manifest's `src`, `integrity` (`sha384-yIji…iceC`) and `crossorigin="anonymous"`, and the element is defined. | ✅ | ✅ | ✅ |
| 5 | FAIL-UX, expected (D1-A1.5), one recording | The hint is stripped from the authorization request. Keycloak shows "Sign in to your account" with only a username field. After the username it offers "Sign in with Kit A"; the user takes it, signs in at `kit-idp-a`, and the list loads. | ✅ recorded | skipped (one recording) | skipped |

Criterion 6 (`describeTotal`) is not in this kit's five. The widget's Playwright and unit tests cover it (TICK-834).

### Criterion 2: what each engine saw (Bug, TICK-1282)

```
422 errors [{"pointer":"/data/amount","rule":"minimum"},{"pointer":"/data/applicant","rule":"minLength"}];
shown against fields: []; page alert: "The record is not accepted. See errors for the failing fields."
```

The same in all three engines (`kit-log.txt`, `*-c2-field-errors.png`). The rest of criterion 2 passes everywhere: the rule, the single-select, and one record per double-click (`LOAN0000002`, `LOAN0000003`, `LOAN0000004`, one per engine).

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
- **The FAIL-UX recording was rerun once.** On the final run the recording failed in the kit's own `shot()`, which read a CSP log Keycloak's page does not have. After the kit fix it passed on the same stack: `playwright-failux-rerun.txt`.
- **Docker on Windows:** run from Git Bash.
